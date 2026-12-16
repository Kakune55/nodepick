package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/charmbracelet/x/term"
	"github.com/metacubex/mihomo/component/dialer"
	"github.com/metacubex/mihomo/component/resolver"
	"github.com/metacubex/mihomo/dns"
	L "github.com/metacubex/mihomo/log"
	"net"
	"os"
	"regexp"
	"strings"
	"time"
)

// Change both settings together, before creating any node connections. The
// system resolver may be reachable only through TUN, or return fake IPs.
func setOutboundInterface(name string) {
	dialer.DefaultInterface.Store(name)
	if name == "" {
		resolver.ProxyServerHostResolver = nil
		return
	}
	// An IP literal avoids bootstrapping DoH through the same broken DNS path.
	resolver.ProxyServerHostResolver = dns.NewResolver(dns.Config{
		Main: []dns.NameServer{{Net: "https", Addr: "https://223.5.5.5/dns-query"}},
	}).Resolver
}

const version = "0.1.1"

func main() { os.Exit(cli()) }
func cli() int {
	L.SetLevel(L.SILENT)
	var o options
	flag.IntVar(&o.deep, "deep", 6, "综合模式单路深测名额，0 关闭")
	flag.IntVar(&o.budgetMiB, "budget", 0, "正文预算 MiB，自动缩减候选数，0 使用模式默认值")
	flag.BoolVar(&o.noHistory, "no-history", false, "不读写综合模式的本地历史成绩")
	verifyOnly := flag.Bool("verify", false, "单节点四连接复测，需用 -filter 选中一个节点")
	dual := flag.Bool("dual", false, "综合模式，默认 500 个网页样本、24 个下载样本、6 个单路深测")
	iface := flag.String("interface", "", "节点出站网卡，指定后用阿里 DoH 解析节点域名")
	plain := flag.Bool("cli", false, "纯文本输出")
	ui := flag.Bool("tui", false, "启动交互界面（可不传订阅）")
	flag.IntVar(&o.reserve, "reserve", 2, "低倍率保留名额，最多 2，0 关闭")
	flag.IntVar(&o.workers, "j", 12, "首轮并发数 (1–16)")
	flag.IntVar(&o.shortlist, "top", 12, "第二轮候选上限")
	flag.IntVar(&o.finalists, "final", 4, "第三轮候选上限")
	flag.IntVar(&o.small, "small", 64, "第二轮每节点 KiB")
	flag.IntVar(&o.large, "large", 768, "第三轮每节点 KiB")
	flag.DurationVar(&o.timeout, "timeout", 0, "统一覆盖各阶段请求超时，如 5s")
	flag.StringVar(&o.ping, "ping", "https://cp.cloudflare.com/generate_204", "首轮 HTTPS 地址，必须返回 204")
	flag.StringVar(&o.download, "download", defaultDownload, "下载地址，{bytes} 替换成目标字节数")
	filter := flag.String("filter", ".*", "按名称筛选，Go 正则")
	dry := flag.Bool("dry-run", false, "只解析并估算，不连接节点")
	js := flag.Bool("json", false, "标准输出改为 JSON（含失败、淘汰记录）")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "NodePick "+version+"  •  单路节点优选\n用法  nodepick [选项] <订阅链接 | 文件 | ->\n也可通过 NODEPICK_SUB 环境变量提供链接。选项放在订阅前。")
		flag.PrintDefaults()
	}
	flag.Parse()
	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
	o.customTimeout = set["timeout"]
	if !set["ping"] {
		o.pingFallback = "https://www.gstatic.com/generate_204"
	}
	if *dual {
		plan := dualPlan(o)
		if set["small"] {
			plan.small = o.small
		}
		if set["large"] {
			plan.large = o.large
		}
		if set["top"] {
			plan.finalists = min(plan.finalists, o.shortlist)
			plan.shortlist = o.shortlist
		}
		if set["final"] {
			plan.finalists = o.finalists
		}
		o = plan
	}
	src := os.Getenv("NODEPICK_SUB")
	if flag.NArg() == 1 {
		src = flag.Arg(0)
	}
	interactive := !*verifyOnly && !*plain && !*js && !*dry && src != "-" && (*ui || (term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())))
	if (src == "" && !interactive) || flag.NArg() > 1 {
		flag.Usage()
		return 2
	}
	re, e := regexp.Compile(*filter)
	if e != nil || o.deep < 0 || o.reserve < 0 || o.reserve > 2 || o.workers < 1 || o.workers > 16 || o.finalists < 1 || o.shortlist < o.finalists || o.shortlist > 500 || o.small < 1 || o.large < o.small || o.large > 16384 || (o.customTimeout && o.timeout <= 0) || !validURL(o.ping) || !validURL(o.download) {
		fmt.Fprintln(os.Stderr, "参数无效，请检查正则、HTTPS 网址、并发和候选/下载上限")
		return 2
	}
	if *iface != "" {
		nic, err := net.InterfaceByName(*iface)
		if err != nil || nic.Flags&net.FlagUp == 0 {
			fmt.Fprintln(os.Stderr, "网卡不存在或未连接")
			return 2
		}
		setOutboundInterface(nic.Name)
	}
	if o.budgetMiB < 0 || o.budgetMiB > 1<<20 || o.fit(1).finalists == 0 {
		fmt.Fprintln(os.Stderr, "正文预算须能容纳至少一组网页和下载样本")
		return 2
	}
	if interactive {
		// Respect explicitly supplied shortlist and size flags even at their default values.
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "top", "final", "small", "large":
				o.custom = true
			}
		})
		return launch(src, *filter, o)
	}
	if strings.HasPrefix(src, "http://") {
		fmt.Fprintln(os.Stderr, "注意 HTTP 订阅为明文传输，建议使用 HTTPS")
	}
	b, e := input(src)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		return 2
	}
	all, e := loadNodes(b, re)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		return 2
	}
	defer func() {
		for _, n := range all {
			n.proxy.Close()
		}
	}()
	if *verifyOnly {
		if len(all) != 1 {
			fmt.Fprintln(os.Stderr, "请用 -filter 精确选中一个节点")
			return 2
		}
		if *dry {
			fmt.Println("四连接复测，正文上限 32 MiB")
			return 0
		}
		result := verify(context.Background(), all[0], o)
		if *js {
			json.NewEncoder(os.Stdout).Encode(result)
		} else {
			fmt.Println(all[0].Name, result.String())
		}
		if result.Streams == 0 {
			return 1
		}
		return 0
	}
	ceiling := o.budget(len(all))
	fmt.Fprintf(os.Stderr, "下载正文读取上限 %.2f MiB（不含订阅、握手、预读与协议开销）\n", float64(ceiling)/(1<<20))
	start := time.Now()
	var out []*node
	if !*dry {
		o.historyPath = o.cachePath(b)
		out = tournament(all, o, (*node).run)
	}
	var sum int64
	var weighted float64
	for _, n := range all {
		sum += n.Bytes
		weighted += float64(n.Bytes) * n.Rate
	}
	web, video := boards(all)
	var fast, value string
	if len(out) > 0 {
		fast = out[0].Name
		value = choose(out).Name
	}
	if *js {
		e = json.NewEncoder(os.Stdout).Encode(map[string]any{"web": firstName(web), "download": firstName(video), "web_ranking": web, "download_ranking": video, "dry_run": *dry, "nodes": all, "ranking": out, "fastest": fast, "value": value, "read_bytes": sum, "weighted_body_bytes": weighted, "max_body_bytes": ceiling, "elapsed_seconds": time.Since(start).Seconds()})
		if e != nil {
			return 2
		}
	} else if *dry {
		counts := map[string]int{}
		cheap := 0
		for _, n := range all {
			counts[n.Kind]++
			if n.Rate < 1 {
				cheap++
			}
		}
		fmt.Printf("协议 %v，标注低倍率 %d 个。未发起测速。\n", counts, cheap)
	} else {
		if len(out) > 0 {
			fmt.Println("\n排名   得分    冷 ms    热 ms  TTFB ms   MiB/s    波动   倍率  节点")
			for i, n := range out {
				rate := "1*"
				if n.Known {
					rate = fmt.Sprintf("%g", n.Rate)
				}
				fmt.Printf("%3d   %5.1f  %7.0f  %7s  %7s  %6s  %6s  %6s  %s\n", i+1, n.Score, n.MS[0], ms(n.WarmMS), ms(downloadTTFB(*n)), speedText(*n), variationText(*n), rate, n.Name)
			}
			fmt.Printf("\n综合优先  %s\n省流优先  %s\n", fast, value)
		}
		if len(web) > 0 {
			fmt.Printf("网页 / AI 响应  %s（%.1f）\n", web[0].Name, web[0].WebScore)
		}
		if len(video) > 0 {
			fmt.Printf("下载 / 视频    %s（%s %s MiB/s）\n", video[0].Name, video[0].steadyLabel(), speedText(*video[0]))
		}
		fmt.Fprintf(os.Stderr, "耗时 %.1fs，读取正文 %.3f MiB，倍率折算 %.3f MiB（未标注按 1* 算，非账单）\n", time.Since(start).Seconds(), float64(sum)/(1<<20), weighted/(1<<20))
	}
	if !*dry && len(out) == 0 {
		fmt.Fprintln(os.Stderr, "没有节点完成三轮。请检查网络、测试目标和超时设置。")
		return 1
	}
	return 0
}

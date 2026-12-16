package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/common/convert"
	C "github.com/metacubex/mihomo/constant"
	"gopkg.in/yaml.v3"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func input(src string) ([]byte, error) {
	return inputCtx(context.Background(), src)
}
func inputCtx(ctx context.Context, src string) ([]byte, error) {
	const limit = 16 << 20
	var r io.Reader
	switch {
	case src == "-":
		r = os.Stdin
	case strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://"):
		req, e := http.NewRequestWithContext(ctx, "GET", src, nil)
		if e != nil {
			return nil, errors.New("订阅地址格式错误")
		}
		req.Header.Set("User-Agent", "clash.meta/1.19.34")
		cl := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(q *http.Request, via []*http.Request) error {
			if len(via) > 4 || q.URL.Scheme != "https" {
				return errors.New("拒绝重定向")
			}
			return nil
		}}
		resp, e := cl.Do(req)
		if e != nil {
			return nil, errors.New("下载订阅失败，请检查链接和网络")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("订阅返回 HTTP %d", resp.StatusCode)
		}
		r = resp.Body
	default:
		f, e := os.Open(src)
		if e != nil {
			return nil, errors.New("无法打开订阅文件")
		}
		defer f.Close()
		r = f
	}
	b, e := io.ReadAll(io.LimitReader(r, limit+1))
	if e != nil || len(b) > limit {
		return nil, errors.New("读取失败或订阅超过 16 MiB")
	}
	return bytes.TrimSpace(bytes.TrimPrefix(b, []byte{239, 187, 191})), nil
}

var ratePrefixRE = regexp.MustCompile(`(?i)(?:^|[^a-z0-9.])[xｘ×✕]\s*([0-9]+(?:\.[0-9]+)?)(?:$|[^a-z0-9.])`)
var rateRE = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*(?:倍|[×✕ｘ]|x\b)`)
var metaRE = regexp.MustCompile("(?i)剩余流量|套餐到期|重置时间|距离下次|订阅到期|流量重置|官网地址|过期时间")

func multiplier(s string) (float64, bool) {
	// Prefer the explicit prefix in names like "Y05 | x0.01" or "05 × 0.8".
	m := ratePrefixRE.FindStringSubmatch(s)
	if m == nil {
		m = rateRE.FindStringSubmatch(s)
	}
	if len(m) > 1 {
		v, e := strconv.ParseFloat(m[1], 64)
		if e == nil && v >= 0 && v <= 1000 {
			return v, true
		}
	}
	return 1, false
}
func label(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, s)
}
func decode(b []byte) (out []map[string]any, err error) {
	defer func() {
		if recover() != nil {
			out = nil
			err = errors.New("订阅内容无效")
		}
	}()
	var c struct{ Proxies []map[string]any }
	if yaml.Unmarshal(b, &c) == nil && len(c.Proxies) > 0 {
		return c.Proxies, nil
	}
	if yaml.Unmarshal(b, &out) == nil && len(out) > 0 {
		return out, nil
	}
	out, err = convert.ConvertsV2Ray(b)
	if err != nil || len(out) == 0 {
		return nil, errors.New("未找到节点，支持 Clash proxies、节点列表、URI 和 Base64 订阅，不展开远程 provider")
	}
	return out, nil
}
func parse(m map[string]any) (p C.Proxy) {
	defer func() {
		if recover() != nil {
			p = nil
		}
	}()
	typ, _ := m["type"].(string)
	switch typ {
	case "vless", "vmess", "ss", "ssr", "trojan", "hysteria2", "hysteria", "tuic", "http", "socks5", "anytls", "snell":
	default:
		return nil
	}
	if m["dialer-proxy"] != nil {
		return nil
	}
	delete(m, "interface-name")
	delete(m, "routing-mark")
	p, e := adapter.ParseProxy(m)
	if e != nil {
		return nil
	}
	return p
}
func loadNodes(b []byte, re *regexp.Regexp) ([]*node, error) {
	return parseList(b, re, os.Stderr)
}
func parseList(b []byte, re *regexp.Regexp, w io.Writer) ([]*node, error) {
	list, e := decode(b)
	if e != nil {
		return nil, e
	}
	var a []*node
	for _, m := range list {
		name, _ := m["name"].(string)
		name = label(name)
		if name == "" || metaRE.MatchString(name) || !re.MatchString(name) {
			continue
		}
		p := parse(m)
		if p == nil {
			continue
		}
		n := &node{Name: name, Kind: p.Type().String(), proxy: p}
		n.Rate, n.Known = multiplier(name)
		a = append(a, n)
	}
	fmt.Fprintf(w, "读入 %d 项，匹配并成功解析 %d 个节点，跳过 %d 项\n", len(list), len(a), len(list)-len(a))
	if len(a) == 0 {
		return nil, errors.New("没有可测节点，请检查筛选条件和协议")
	}
	return a, nil
}

func transport(p C.Proxy) *http.Transport {
	return &http.Transport{DisableCompression: true, MaxIdleConns: 2, MaxIdleConnsPerHost: 1, IdleConnTimeout: 90 * time.Second, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		m := &C.Metadata{NetWork: C.TCP, Type: C.HTTP}
		if e := m.SetRemoteAddress(addr); e != nil {
			return nil, e
		}
		return p.DialContext(ctx, m)
	}}
}
func validURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

package main

import (
	"fmt"
	tea "github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"path/filepath"
	"strings"
)

var (
	mint     = tea.NewStyle().Foreground(tea.Color("43")).Bold(true)
	dim      = tea.NewStyle().Foreground(tea.Color("245"))
	gold     = tea.NewStyle().Foreground(tea.Color("215"))
	bad      = tea.NewStyle().Foreground(tea.Color("203"))
	selected = tea.NewStyle().Background(tea.Color("24")).Foreground(tea.Color("231")).Bold(true)
	title    = tea.NewStyle().Background(tea.Color("43")).Foreground(tea.Color("16")).Bold(true)
)

func cut(s string, w int) string { return ansi.Truncate(s, max(1, w), "…") }
func pad(s string, w int) string {
	s = cut(s, w)
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}
func (m *model) page() int { return max(1, m.h-12) }
func (m *model) plan() string {
	o := m.opts
	name := []string{"原始参数", "均衡", "省流", "双榜"}[m.mode]
	if o.dual {
		name = "综合"
	} else if m.mode == 0 && o.shortlist == 12 && o.finalists == 4 && o.small == 64 && o.large == 768 {
		name = "大样本"
	}
	lim := len(m.rows)
	if m.state == home || m.state == loading {
		lim = o.shortlist
		if o.dual {
			return fmt.Sprintf("综合   每节点 %d KiB   大样 %d×2   四路前 %d 名", o.small, o.finalists, o.deepCount(lim))
		}
	}
	size := o.budget(lim) / 1024
	if o.dual {
		return fmt.Sprintf("综合 小样 %d 大样 %d×2 四路 %d 正文 ≤ %.2f MiB", min(lim, o.shortlist), min(lim, o.finalists), o.deepCount(lim), float64(size)/1024)
	}
	return fmt.Sprintf("%s   %d × %d KiB  →  %d × %d KiB   正文 ≤ %.2f MiB", name, min(lim, o.shortlist), o.small, min(lim, o.finalists), o.large, float64(size)/1024)
}
func ms(x float64) string {
	if x <= 0 {
		return "–"
	}
	if x < 1 {
		return "<1"
	}
	return fmt.Sprintf("%.0f", x)
}
func rate(n node) string {
	if !n.Known {
		return "1*"
	}
	return fmt.Sprintf("%g", n.Rate)
}
func (m *model) status(n node) string {
	switch {
	case m.state == ready:
		return "待测"
	case m.state == running && m.round == 3 && m.active[n.id]:
		return "四路中"
	case n.Multi != nil && n.Multi.Mbps <= 0:
		return "四路失败"
	case n.Multi != nil:
		return fmt.Sprintf("%.1fMbps", n.Multi.Mbps)
	case n.Failure == "HTTP 429":
		return "429 限流"
	case n.Failure != "":
		return fmt.Sprintf("%d·%s", n.Pass+1, n.Failure)
	case n.RepeatError != "":
		return "仅1次成功"
	case n.Pass == 3:
		return "完成"
	case m.stopped && m.state == done:
		return "已中止"
	case m.state == running && m.active[n.id]:
		return "待返回"
	case m.state == running && n.Pass > m.round:
		return "通过"
	case n.Pass == 0:
		return "等待"
	}
	return fmt.Sprintf("%d 轮止步", n.Pass)
}
func (m *model) View() string {
	if m.w < 54 || m.h < 15 {
		return "NodePick  ·  请放大终端至 54 × 15 以上   Ctrl+C 退出"
	}
	w := min(m.w-4, 118)
	lines := []string{}
	line := func(s string) { lines = append(lines, "  "+cut(s, w)) }
	rule := func() { line(dim.Render(strings.Repeat("─", w))) }
	step := []string{"选择订阅", "正在读取", "确认测速", "测速中", "测试结果"}[m.state]
	if m.stopping {
		step = "正在取消"
	} else if m.state == done && m.stopped {
		step = "已取消"
	}
	line(title.Render(" NODEPICK ") + "  " + mint.Render(step) + "   " + dim.Render("2.7"))
	rule()
	if m.state == home || m.state == loading {
		src := strings.Trim(m.src.Value(), " \"'")
		summary := label(filepath.Base(src))
		if strings.Contains(src, "://") || strings.Contains(src, "?") {
			summary = "订阅链接（已隐藏）"
			if strings.HasPrefix(src, "http://") {
				summary += "  ·  HTTP 明文"
			}
		}
		if src == "" {
			summary = "未填写"
		}
		if m.focus == 1 {
			summary = m.src.View()
		}
		f := m.pattern.View()
		if m.focus != 2 && m.pattern.Value() == "" {
			f = "全部节点"
		}
		line("")
		line(mint.Render("订阅  ") + summary)
		line("")
		line(mint.Render("过滤  ") + f)
		line("")
		line(gold.Render(m.plan()))
		line("")
		if m.opts.endpoint(1) == webObject {
			line(dim.Render("综合模式先测所有候选的短资源，再复测大样。"))
		} else {
			line(dim.Render("先预览，确认后测速。预算不含订阅和协议开销。"))
		}
		rule()
		if m.msg != "" {
			line(bad.Render(m.msg))
		}
		if m.state == loading {
			line("正在读取订阅…   Esc 取消")
		} else if m.focus > 0 {
			line("Enter 预览   Tab 换栏   Ctrl+U 清空   Esc 返回")
		} else {
			line("Enter 预览   s 换订阅   / 过滤   Tab 模式   q 退出")
		}
		return strings.Join(lines, "\n")
	}
	a := m.visible()
	var b int64
	var cost float64
	var win []*node
	var candidates []*node
	cheap := 0
	for i := range m.rows {
		n := &m.rows[i]
		candidates = append(candidates, n)
		b += n.Bytes
		cost += float64(n.Bytes) * n.Rate
		if n.Rate < 1 {
			cheap++
		}
		if n.Pass == 3 {
			win = append(win, n)
		}
	}
	if m.state == ready {
		line(gold.Render(m.plan()))
		line(fmt.Sprintf("将测试 %d 个节点   %d 个低倍率   请求限时 %s / 大样 %s", len(m.rows), cheap, m.opts.timeout, m.opts.limit(2)))
	} else {
		if m.state == running {
			width := min(24, w-32)
			v := width * m.count / max(1, m.total)
			line(fmt.Sprintf("%d/%d  %s%s  %d/%d  通过 %d", m.round+1, m.opts.rounds(), mint.Render(strings.Repeat("━", v)), dim.Render(strings.Repeat("─", width-v)), m.count, m.total, m.passed))
		} else if m.stopped {
			line(gold.Render("已取消，保留已完成的测量"))
		} else {
			web, video := boards(candidates)
			pick := func(a []*node) string {
				if len(a) == 0 {
					return "无有效样本"
				}
				return strings.TrimSpace(strings.Split(a[0].Name, "|")[0])
			}
			head := mint.Render("网页 ") + cut(pick(web), (w-13)/2) + gold.Render("   下载 ") + cut(pick(video), (w-13)/2)
			if m.tab == 3 && len(win) > 0 {
				head = gold.Render("省流 ") + choose(ranked(win, 2)).Name
			}
			if m.tab == 0 && len(win) > 0 {
				head = mint.Render("综合推荐  ") + ranked(win, 2)[0].Name
			}
			line(head)
		}
		line(fmt.Sprintf("%.1fs   正文 %.3f MiB   倍率折算 %.3f MiB", m.elapsed.Seconds(), float64(b)/(1<<20), cost/(1<<20)))
	}
	if m.focus == 3 {
		line(m.search.View())
	} else {
		tab := "全部"
		if m.state == done {
			tab = []string{"全部", "网页 / AI", "下载 / 视频", "入围", "失败"}[m.tab]
		}
		line(dim.Render(fmt.Sprintf("%s  %d / %d   %s", tab, min(m.pos+1, len(a)), len(a), m.search.Value())))
	}
	wide := w >= 70
	nw := w - 32
	if wide {
		nw = w - 54
	}
	row := func(name, rt, p, q, r, sc, speed, state string) string {
		right := func(s string, w int) string { return strings.Repeat(" ", max(0, w-ansi.StringWidth(s))) + s }
		if wide {
			return strings.Join([]string{pad(name, nw), right(rt, 4), right(p, 5), right(q, 5), right(r, 5), right(sc, 5), right(speed, 6), state}, " ")
		}
		return strings.Join([]string{pad(name, nw), right(q, 5), right(sc, 5), right(speed, 6), state}, " ")
	}
	titleScore := "得分"
	if m.tab == 1 {
		titleScore = "网页"
	} else if m.tab == 2 {
		titleScore = "下载"
	}
	line(dim.Render("  " + row("节点", "倍率", "冷", "热", "TTFB", titleScore, "MiB/s", "状态")))
	pos := max(0, min(m.pos, len(a)-1))
	start := max(0, pos-m.page()+1)
	for i := start; i < start+m.page(); i++ {
		if i >= len(a) {
			if len(a) == 0 && i == 0 {
				line("没有匹配的节点")
			} else {
				line("")
			}
			continue
		}
		n := a[i]
		sc, speed := "–", "–"
		if m.state == ready {
			n.MS = [3]float64{}
			n.FirstMS = [3]float64{}
			n.WarmMS = 0
			n.Pass = 0
		}
		if n.Pass == 3 {
			sc = fmt.Sprintf("%.1f", n.Score)
			speed = speedText(n)
		}
		ttfb := downloadTTFB(n)
		status := m.status(n)
		if m.tab == 1 {
			sc = fmt.Sprintf("%.1f", n.WebScore)
			ttfb = n.FirstMS[1]
			speed = "–"
			if n.BodyMiBs[1] > 0 {
				speed = fmt.Sprintf("%.2f", n.BodyMiBs[1])
			}
			status = "已测"
		}
		if m.tab == 2 {
			sc = fmt.Sprintf("%.1f", n.VideoScore)
			status = n.steadyLabel()
		}
		s := row(n.Name, rate(n), ms(n.MS[0]), ms(n.WarmMS), ms(ttfb), sc, speed, status)
		if i == pos {
			s = selected.Render(pad("› "+s, w))
		} else if m.state != ready && m.tab != 1 && n.Failure != "" {
			s = "  " + bad.Render(s)
		} else if n.Pass == 3 {
			s = "  " + mint.Render(s)
		} else {
			s = "  " + s
		}
		line(s)
	}
	rule()
	if len(a) > 0 {
		n := a[pos]
		detail := n.Name + "  ·  " + n.Kind
		if m.state != ready && n.Pass > 0 {
			detail = fmt.Sprintf("冷 %s  热 %s  小样 %s  大样 %s ms  ·  ", ms(n.MS[0]), ms(n.WarmMS), ms(n.MS[1]), ms(n.MS[2])) + detail
		}
		line(detail)
		info := fmt.Sprintf("倍率 %s   %s", rate(n), m.status(n))
		if m.state == done && m.tab == 1 {
			info = "网页响应  " + rate(n) + "×"
		}
		if m.state != ready {
			if n.WarmFailure != "" {
				info += "  热测" + n.WarmFailure
			}
			if n.Retried {
				info += "  已重试"
			}
			if n.Pass >= 2 {
				idx := n.Pass - 1
				if m.tab == 1 {
					idx = 1
				}
				reuse := "重连"
				if n.Reused[idx] {
					reuse = "复用"
				}
				info += fmt.Sprintf("  TTFB %s ms · %s", ms(n.FirstMS[idx]), reuse)
			}
			if n.Pass == 3 && m.tab != 1 {
				if n.SteadyMiBs > 0 {
					info += fmt.Sprintf("  全段 %.2f · 后段 %.2f MiB/s", n.BodyMiBs[2], n.SteadyMiBs)
				}
				info += "  波动 " + variationText(n)
			}
		}
		if n.Multi != nil && m.state != ready && m.tab != 1 {
			info = "四路 " + n.Multi.String()
		}
		if m.checking {
			info = "四路测速中  ·  上限 32 MiB  ·  Esc 取消"
		} else if m.state != running && m.checks[n.id] != "" {
			info = m.checks[n.id]
		}
		line(dim.Render(info))
	} else {
		line("")
		line("")
	}
	if m.msg != "" {
		line(bad.Render(m.msg))
	}
	if m.focus == 3 {
		line("Enter 保留查找   Esc 清空   仅影响显示")
	} else {
		switch m.state {
		case ready:
			line(mint.Render("Enter 开测") + "   d 四路 32MiB   Tab 模式   Esc 返回   q 退出")
		case running:
			line("Esc 停止   ↑↓ 浏览   / 查找   q 退出")
		case done:
			line("d 四路 32MiB   Tab 切榜   / 查找   r 重测   Esc 返回   q 退出")
		}
	}
	return strings.Join(lines, "\n")
}

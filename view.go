package main

import (
	"fmt"
	tea "github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/metacubex/mihomo/component/dialer"
	"nodepick/internal/motion"
	"path/filepath"
	"strings"
)

var (
	mint        = tea.NewStyle().Foreground(tea.Color("43")).Bold(true)
	dim         = tea.NewStyle().Foreground(tea.Color("245"))
	gold        = tea.NewStyle().Foreground(tea.Color("215"))
	bad         = tea.NewStyle().Foreground(tea.Color("203"))
	roundColors = [...]tea.Style{bad, gold, tea.NewStyle().Foreground(tea.Color("111")), tea.NewStyle().Foreground(tea.Color("177"))}
	selected    = tea.NewStyle().Background(tea.Color("24")).Foreground(tea.Color("231")).Bold(true)
	title       = tea.NewStyle().Background(tea.Color("43")).Foreground(tea.Color("16")).Bold(true)
)

func cut(s string, w int) string { return ansi.Truncate(s, max(1, w), "…") }
func pad(s string, w int) string {
	s = cut(s, w)
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}
func (m *model) showBreakdown() bool {
	return m.state == done && !m.stopped && len(m.rows) > 0
}

func (m *model) page() int {
	if m.showBreakdown() {
		return max(1, m.h-14)
	}
	return max(1, m.h-12)
}

// Each node contributes once, using the same terminal round as its row color.
func (m *model) breakdown(width int) (string, string) {
	var counts [5]int
	for _, n := range m.rows {
		r := m.exitRound(n)
		if r == 0 && n.Pass < 3 {
			continue
		}
		if r == 0 {
			counts[4]++
		} else {
			counts[r-1]++
		}
	}
	total, segments := 0, 0
	for _, count := range counts {
		total += count
		if count > 0 {
			segments++
		}
	}
	labels := [...]string{"响应止步", "网页止步", "下载失败", "深测失败", "完成"}
	short := [...]string{"响应", "网页", "下载", "深测", "完成"}
	var bar strings.Builder
	var full, compact []string
	seen, used := 0, 0
	for i, count := range counts {
		if count == 0 {
			continue
		}
		color := mint
		if i < len(roundColors) {
			color = roundColors[i]
		}
		// Round cumulative boundaries, reserving one cell per nonempty group.
		seen += count
		segments--
		end := min(width-segments, max(used+1, (seen*width+total/2)/total))
		bar.WriteString(color.Render(strings.Repeat("━", end-used)))
		used = end
		pct := 100 * float64(count) / float64(total)
		full = append(full, color.Render(fmt.Sprintf("%s %d (%.1f%%)", labels[i], count, pct)))
		compact = append(compact, color.Render(fmt.Sprintf("%s %.0f%%", short[i], pct)))
	}
	legend := strings.Join(full, "   ")
	if ansi.StringWidth(legend) > width {
		legend = strings.Join(compact, " ")
	}
	return bar.String(), legend
}

func (m *model) plan() string {
	o := m.opts
	i := m.tier()
	bar := mint.Render(strings.Repeat("━━ ", i+1)) + dim.Render(strings.Repeat("── ", len(tiers)-i-1))
	name := tiers[i].name
	if m.mode == 0 && o.custom {
		name = "Custom"
	}
	lim := len(m.rows)
	if o.budgetMiB > 0 {
		name += fmt.Sprintf(" %dM", o.budgetMiB)
	}
	if m.state == home || m.state == loading {
		if o.allWeb {
			plan := bar + gold.Render(name) + fmt.Sprintf("  全员网页 · 下载 %d×%gM", o.finalists, float64(o.large)/1024)
			if o.deepCount(o.finalists) > 0 {
				plan += fmt.Sprintf(" · 深测 %d×%gM", o.deepCount(o.finalists), float64(o.size(3))/(1<<20))
			}
			return plan
		}
		lim = o.shortlist
	}
	size := float64(o.budget(lim)) / (1 << 20)
	o = o.fit(lim)
	plan := bar + gold.Render(name) + fmt.Sprintf("  ≤ %.2f MiB", size)
	var detail string
	if o.dual {
		detail = fmt.Sprintf("网页 %d · 下载 %d · 深测 %d", o.shortlist, o.finalists, o.deep)
	} else if o.allWeb {
		detail = fmt.Sprintf("网页 %d · 下载 %d", o.shortlist, o.finalists)
	} else {
		detail = fmt.Sprintf("%d × %d KiB → %d × %d KiB", o.shortlist, o.small, o.finalists, o.large)
	}
	if ansi.StringWidth(plan)+3+ansi.StringWidth(detail) <= m.w-4 {
		plan += "   " + dim.Render(detail)
	}
	return plan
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

func jitterText(n node) string {
	if n.JitterMS == nil {
		return "–"
	}
	if *n.JitterMS >= 100 {
		return ms(*n.JitterMS)
	}
	return fmt.Sprintf("%.1f", *n.JitterMS)
}

func scoreText(x float64) string {
	if x <= 0 {
		return "–"
	}
	return fmt.Sprintf("%.1f", x)
}
func (m *model) exitRound(n node) int {
	if m.state == ready || (m.state == running && m.active[n.id]) {
		return 0
	}
	if n.failedRound != 0 {
		return n.failedRound
	}
	if n.Pass < 3 && !m.stopped && (m.state == done || n.Pass <= m.round) {
		return n.Pass
	}
	return 0
}

func (m *model) status(n node) string {
	switch {
	case m.state == ready:
		return "待测"
	case m.state == running && m.round == 3 && m.active[n.id]:
		return "深测中"
	case m.state == running && m.active[n.id]:
		return "待返回"
	case n.Failure == "HTTP 429":
		return fmt.Sprintf("%d·429 限流", n.failedRound)
	case n.Failure != "":
		return fmt.Sprintf("%d·%s", n.failedRound, n.Failure)
	case n.RepeatError != "":
		return "4·深测失败"
	case n.Accelerating:
		return "未跑满"
	case n.DeepTested:
		return "已深测"
	case n.Pass == 3:
		return "完成"
	case m.stopped && m.state == done:
		return "已中止"
	case m.state == running && n.Pass > m.round:
		return "通过"
	case n.Pass == 0:
		return "等待"
	}
	if n.Pass == 1 {
		return fmt.Sprintf("响应 %.1f", n.Score)
	}
	return "未入围"
}
func quotaLine(name string, q trafficQuota, width int, highlight bool) string {
	if q.Total == 0 {
		return cut(name, width)
	}
	used, total := float64(q.Upload)+float64(q.Download), float64(q.Total)
	ratio := used / total
	gb := func(bytes float64) string { return strings.TrimSuffix(fmt.Sprintf("%.1f", bytes/(1<<30)), ".0") }
	text := fmt.Sprintf(" %3.0f%%  %s/%s GB", ratio*100, gb(used), gb(total))
	size := min(18, max(5, width-24-len(text)))
	filled := int(min(1.0, ratio)*float64(size) + .5)
	bar, rest := strings.Repeat("━", filled), strings.Repeat("─", size-filled)
	if !highlight {
		bar = mint.Render(bar)
		rest = dim.Render(rest)
	}
	return pad(name, width-size-len(text)-2) + "  " + bar + rest + text
}

func nicName(name string) string {
	if name == "" {
		return "系统默认"
	}
	return label(name)
}

func (m *model) View() string {
	if m.w < 54 || m.h < 15 {
		return "NodePick  ·  请放大终端至 54 × 15 以上   Ctrl+C 退出"
	}
	w := min(m.w-4, 148)
	lines := []string{}
	line := func(s string) { lines = append(lines, "  "+cut(s, w)) }
	rule := func() { line(dim.Render(strings.Repeat("─", w))) }
	step := []string{"选择订阅", "正在读取", "确认测速", "测速中", "测试结果"}[m.state]
	if m.stopping {
		step = "正在取消"
	} else if m.state == done && m.stopped {
		step = "已取消"
	}
	if m.detail {
		step = "节点详情"
	}
	if m.nics != nil {
		step = "出站网卡 · ICMP " + nicTarget
	} else if m.choosingProfile {
		step = "本地配置"
	}
	if m.clash.menu != nil {
		c := m.clash
		line(title.Render(" Clash 策略组 "))
		if c.pending != "" {
			line("切换到 " + c.pending)
		} else {
			line("选择要控制的组，不切换节点")
		}
		rule()
		start := max(0, c.cursor-m.h+6)
		for i := start; i < min(len(c.menu), start+m.h-5); i++ {
			k := c.menu[i]
			text := label(k) + " → " + label(c.groups[k].Now)
			if i == c.cursor {
				line(selected.Render("> " + text))
			} else {
				line("  " + text)
			}
		}
		rule()
		line("↑↓ 选择   Enter 确认   Esc 取消")
		return strings.Join(lines, "\n")
	}
	if m.state == ready || m.state == done {
		step += "  " + m.clash.status()
	}
	line(title.Render(" NODEPICK ") + "  " + mint.Render(step) + "   " + dim.Render(version))
	rule()
	if m.state == home || m.state == loading {
		if m.nics != nil || m.choosingProfile {
			pos, count := m.nicPos, len(m.nics)
			if m.choosingProfile {
				pos, count = m.profilePos, len(m.profiles)
			}
			limit := m.h - 5
			start := max(0, pos-limit+1)
			for i := start; i < min(start+limit, count); i++ {
				var name string
				if m.choosingProfile {
					name = m.profiles[i].name
					if m.profiles[i].current {
						name = "[当前] " + name
					}
					name = quotaLine(name, m.profiles[i].quota, w-2, i == pos)
				} else {
					r, ok := m.nicResults[m.nics[i]]
					if !ok {
						r.ip = "–"
						r.status = "检测中"
					}
					name = pad(nicName(m.nics[i]), w-30) + "  " + pad(r.ip, 15) + "   " + r.status
				}
				if i == pos {
					line(selected.Render(pad("› "+name, w)))
				} else {
					line("  " + name)
				}
			}
			rule()
			hint := "↑↓ 选择   Enter 确认   Esc 返回"
			if !m.choosingProfile {
				hint = "↑↓ 选择  Enter 确认  r 重测  Esc 返回"
			}
			if !m.choosingProfile && m.nicPos > 0 {
				hint += "   · 阿里 DoH"
			}
			line(hint)
			return strings.Join(lines, "\n")
		}
		src := strings.Trim(m.src.Value(), " \"'")
		summary := label(filepath.Base(src))
		var quota trafficQuota
		for _, p := range m.profiles {
			if p.path == src {
				summary = p.name
				quota = p.quota
				break
			}
		}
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
			quota = trafficQuota{}
		}
		f := m.pattern.View()
		if m.focus != 2 && m.pattern.Value() == "" {
			f = "全部节点"
		}
		line("")
		profileHint := "  p"
		if m.focus != 0 {
			profileHint = ""
		}
		line(mint.Render("订阅  ") + quotaLine(summary+dim.Render(profileHint), quota, w-6, false))
		line("")
		line(mint.Render("过滤  ") + f)
		line("")
		line(mint.Render("网卡  ") + nicName(dialer.DefaultInterface.Load()) + dim.Render("  F2"))
		line("")
		line(m.plan())
		line("")
		rule()
		if m.msg != "" {
			line(bad.Render(m.msg))
		}
		if m.state == loading {
			line("正在读取订阅…   Esc 取消")
		} else if m.focus > 0 {
			line("Enter 预览   Tab 换栏   Ctrl+U 清空   Esc 返回")
		} else {
			line("Enter 预览  ←→ 档位  b 预算  s 订阅  / 过滤  q 退出")
		}
		return strings.Join(lines, "\n")
	}
	a := m.visible()
	if m.detail && len(a) > 0 {
		n := a[min(m.pos, len(a)-1)]
		line(mint.Render(m.clash.display(n.Name)))
		line(fmt.Sprintf("%s  ·  %s×  ·  %.2f MiB  ·  %s", n.Kind, rate(n), float64(n.Bytes)/(1<<20), m.status(n)))
		rule()
		total := "–"
		if n.Pass == 3 {
			total = scoreText(n.Score)
		}
		line(fmt.Sprintf("综合 %s    网页 %s    下载 %s", total, scoreText(n.WebScore), scoreText(n.VideoScore)))
		line(fmt.Sprintf("冷 %s ms    热 %s ms    抖动 %s ms", ms(n.MS[0]), ms(n.WarmMS), jitterText(n)))
		line(fmt.Sprintf("网页 TTFB %s ms    下载 TTFB %s ms", ms(n.FirstMS[1]), ms(n.FirstMS[2])))
		line(fmt.Sprintf("网页 %s ms    下载 %s ms    波动 %s", ms(n.MS[1]), ms(n.MS[2]), variationText(n)))
		if n.Pass == 3 {
			tail := "–"
			if n.SteadyMiBs > 0 {
				tail = speedText(n)
			}
			line(fmt.Sprintf("单路 %.2f MiB/s    后段 %s MiB/s", n.BodyMiBs[2], tail))
		}
		if n.RepeatError != "" {
			line(bad.Render(n.RepeatError))
		}
		if m.checking {
			line(gold.Render("四路测速中  ·  Esc 取消"))
		} else if m.checks[n.id] != "" {
			line(m.checks[n.id])
		}
		rule()
		line("空格切换  g 选组  v 四路 32MiB   Esc 返回")
		return strings.Join(lines, "\n")
	}
	plan := m.opts.fit(len(m.rows))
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
		line(m.plan())
		line(dim.Render(fmt.Sprintf("%d 个节点   %d 个低倍率", len(m.rows), cheap)))
	} else {
		if m.state == running {
			width := min(78, w-36)
			v := width * m.count / max(1, m.total)
			filled := motion.Rainbow(width, v, int(m.elapsed/motion.FrameInterval))
			stage := []string{"响应", "网页", "下载", "深测"}[m.round]
			line(fmt.Sprintf("%d/%d %s  %s%s  %d/%d  通过 %d", m.round+1, plan.rounds(), stage, filled, dim.Render(strings.Repeat("─", width-v)), m.count, m.total, m.passed))
		} else if m.stopped {
			line(gold.Render("已停止"))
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
		stats := fmt.Sprintf("%.1fs   %.2f / %.2f MiB", m.elapsed.Seconds(), float64(b)/(1<<20), float64(m.opts.budget(len(m.rows)))/(1<<20))
		if m.manualBytes > 0 {
			stats += fmt.Sprintf("   四路 +%.2f MiB", float64(m.manualBytes)/(1<<20))
		} else {
			stats += fmt.Sprintf("   折算 %.2f MiB", cost/(1<<20))
		}
		line(dim.Render(stats))
		if m.showBreakdown() {
			bar, legend := m.breakdown(w)
			line(bar)
			line(legend)
		}
	}
	if m.focus == 3 {
		line(m.search.View())
	} else {
		tab := "全部"
		if m.state == done {
			var labels []string
			for i, name := range []string{"全部", "网页", "下载", "省流", "失败"} {
				label := fmt.Sprintf("%d%s", i+1, name)
				if i == m.tab {
					label = title.Render(" " + label + " ")
				} else {
					label = dim.Render(label)
				}
				labels = append(labels, label)
			}
			tab = strings.Join(labels, "  ")
		}
		line(tab + dim.Render(fmt.Sprintf("   %d/%d  %s", min(m.pos+1, len(a)), len(a), m.search.Value())))
	}
	// Reserve room for the node and status. Narrow terminals keep the active score.
	allScores := w >= 62
	cols := []struct {
		label string
		width int
		show  bool
	}{
		{"倍率", 4, w >= 70}, {"冷", 5, w >= 84}, {"热", 5, true},
		{"抖动", 5, true}, {"TTFB", 5, w >= 76},
		{"网页", 5, allScores || m.tab == 1}, {"下载", 5, allScores || m.tab == 2},
		{"综合", 5, allScores || (m.tab != 1 && m.tab != 2)},
		{"MiB/s", 6, true}, {"波动", 5, w >= 90},
	}
	nw := w - 13
	for _, c := range cols {
		if c.show {
			nw -= c.width + 1
		}
	}
	row := func(name, state string, values ...string) string {
		cells := []string{pad(name, nw)}
		for i, c := range cols {
			if !c.show {
				continue
			}
			v := c.label
			if values != nil {
				v = values[i]
			}
			cells = append(cells, strings.Repeat(" ", max(0, c.width-ansi.StringWidth(v)))+v)
		}
		return strings.Join(append(cells, state), " ")
	}
	line(dim.Render("  " + row("节点", "状态")))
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
		sc := "–"
		if m.state == ready {
			n = node{Name: n.Name, Rate: n.Rate, Known: n.Known}
		}
		if n.Pass == 3 {
			sc = fmt.Sprintf("%.1f", n.Score)
		}
		ttfb := n.FirstMS[1]
		status := m.status(n)
		if m.tab == 1 && n.Pass == 2 {
			status = "已测"
		}
		if m.tab == 2 {
			ttfb = n.FirstMS[2]
			if !n.Accelerating && !n.DeepTested && n.RepeatError == "" {
				status = n.steadyLabel()
			}
		}
		s := row(m.clash.display(n.Name), status, rate(n), ms(n.MS[0]), ms(n.WarmMS), jitterText(n), ms(ttfb),
			scoreText(n.WebScore), scoreText(n.VideoScore), sc, speedText(n), variationText(n))
		if i == pos {
			s = selected.Render(pad("› "+s, w))
		} else if r := m.exitRound(n); m.tab != 1 && r > 0 {
			s = "  " + roundColors[r-1].Render(s)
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
		line(n.Name + "  ·  " + n.Kind)
		info := fmt.Sprintf("%s×   %s", rate(n), m.status(n))
		if m.state != ready {
			if n.webEligible() {
				info += fmt.Sprintf("   网页 %.1f", n.WebScore)
			}
			if n.videoEligible() {
				info += fmt.Sprintf("   下载 %.1f   波动 %s", n.VideoScore, variationText(n))
			}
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
		line("Enter 确认   Esc 清空")
	} else {
		switch m.state {
		case ready:
			line(mint.Render("Enter 开测") + "  空格切换  g 选组  ←→ 档位  b 预算  Esc 返回")
		case running:
			line("Esc 停止   ↑↓ 浏览   / 查找   q 退出")
		case done:
			line("空格切换  g 选组  Enter 详情  Tab 切榜  / 查找  r 重测  q 退出")
		}
	}
	return strings.Join(lines, "\n")
}

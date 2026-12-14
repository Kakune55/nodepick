// Command motion previews NodePick's terminal animations with simulated data.
package main

import (
	"fmt"
	"nodepick/internal/motion"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	mint  = lipgloss.NewStyle().Foreground(lipgloss.Color("43"))
	flash = lipgloss.NewStyle().Foreground(lipgloss.Color("195")).Bold(true)
	gold  = lipgloss.NewStyle().Foreground(lipgloss.Color("215"))
	dim   = lipgloss.NewStyle().Foreground(lipgloss.Color("243"))
	title = lipgloss.NewStyle().Background(lipgloss.Color("43")).Foreground(lipgloss.Color("16")).Bold(true)
	modes = [...]string{"A 流光", "B 波形", "C 数据包", "D 点阵", "E 彩虹"}
	dots  = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	wave  = []rune("▁▂▃▅▆█▆▄▃▂▃▄▇▅▃▂")
)

type model struct {
	width, mode, frame int
	glint              int
	paused             bool
}

type tick struct{}

func next() tea.Cmd {
	return tea.Tick(motion.FrameInterval, func(time.Time) tea.Msg { return tick{} })
}

func (m model) completed() int { return 24 + m.frame/24%37 }

func (m model) Init() tea.Cmd { return next() }
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = min(100, v.Width-4)
	case tick:
		if !m.paused {
			m.frame++
			// Progress changes the end of a sweep, never its current position.
			m.glint++
			if m.glint > (m.width-22)*m.completed()/61+5 {
				m.glint = 0
			}
		}
		return m, next()
	case tea.KeyMsg:
		key := strings.ToLower(v.String())
		switch key {
		case "esc", "q", "ctrl+c":
			return m, tea.Quit
		case "a", "b", "c", "d", "e":
			m.mode = int(key[0] - 'a')
		case "right", "tab":
			m.mode = (m.mode + 1) % len(modes)
		case "left":
			m.mode = (m.mode + len(modes) - 1) % len(modes)
		case " ":
			m.paused = !m.paused
		}
	}
	return m, nil
}

func (m model) bar(width, completed int) string {
	filled := width * completed / 61
	left := mint.Render(strings.Repeat("━", filled))
	right := dim.Render(strings.Repeat("─", width-filled))
	switch m.mode {
	case 0:
		lo, hi := min(filled, max(0, m.glint-5)), min(m.glint, filled)
		left = mint.Render(strings.Repeat("━", lo)) + flash.Render(strings.Repeat("━", hi-lo)) + mint.Render(strings.Repeat("━", filled-hi))
	case 1:
		var b strings.Builder
		for i := 0; i < filled; i++ {
			b.WriteRune(wave[(m.frame/2+i)%len(wave)])
		}
		left = mint.Render(b.String())
	case 2:
		at := (m.frame / 2) % (width - filled)
		right = dim.Render(strings.Repeat("─", at)) + gold.Render("◆") + dim.Render(strings.Repeat("─", width-filled-at-1))
	case 3:
		left = mint.Render(strings.Repeat("━", filled-1) + string(dots[(m.frame/2)%len(dots)]))
	case 4:
		left = motion.Rainbow(width, filled, m.frame)
	}
	return left + right
}

func (m model) View() string {
	if m.width < 48 {
		return "请放大终端至 52 列 · q 退出"
	}
	var out strings.Builder
	line := func(s string) { out.WriteString("  " + s + "\n") }
	var tabs []string
	for i, name := range modes {
		if i == m.mode {
			tabs = append(tabs, title.Render(" "+name+" "))
		} else {
			tabs = append(tabs, dim.Render(" "+name+" "))
		}
	}
	line(title.Render(" NODEPICK ") + mint.Render("  动效预览") + dim.Render("  ·  模拟数据"))
	line("")
	line(strings.Join(tabs, " "))
	line(dim.Render(strings.Repeat("─", m.width)))
	completed := m.completed()
	line(fmt.Sprintf("2/3 网页  %s  %2d/61  %2d%%", m.bar(m.width-22, completed), completed, completed*100/61))
	line(dim.Render(fmt.Sprintf("%.1fs   %.2f / 9.91 MiB", 30+float64(m.frame%(24*37))*.04, float64(completed)/32)))
	line("")
	line(dim.Render("节点                热    抖动   TTFB   状态"))
	line(mint.Render("✓ 日本东京 03      105     1.2    169   通过"))
	line(mint.Render("✓ 新加坡 05         86    12.6    149   通过"))
	for i, row := range []string{"› AWS 日本 06      111     3.3      –   ", "› 美国 04          180     0.2      –   "} {
		status := "测试中"
		if m.mode == 3 {
			status = string(dots[(m.frame/2+i*4)%len(dots)]) + " " + status
		}
		line(row + gold.Render(status))
	}
	line(dim.Render("· 日本东京 02      105     8.7      –   排队"))
	line(dim.Render(strings.Repeat("─", m.width)))
	action := "暂停"
	if m.paused {
		action = "继续"
	}
	line("A–E / ←→ 切换    Space " + action + "    q 退出")
	return out.String()
}

func main() {
	if _, err := tea.NewProgram(model{width: 76}, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

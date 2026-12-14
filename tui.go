package main

import (
	"context"
	"fmt"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type progress struct {
	round int
	ids   []int
	item  *node
}
type loaded struct {
	data []byte
	rows []node
	err  error
}
type finished struct {
	err     error
	stopped bool
}
type tick time.Time

const (
	home = iota
	loading
	ready
	running
	done
)

type model struct {
	checking                                                        bool
	checks                                                          map[int]string
	w, h, state, focus, mode, pos, round, count, total, passed, tab int
	src, pattern, search                                            textinput.Model
	base, opts                                                      options
	rows                                                            []node
	data                                                            []byte
	active                                                          map[int]bool
	events                                                          chan tea.Msg
	cancel                                                          context.CancelFunc
	msg                                                             string
	start                                                           time.Time
	elapsed                                                         time.Duration
	stopping, stopped                                               bool
}

func newModel(src, filter string, o options) *model {
	m := &model{w: 90, h: 25, base: o, opts: o, src: textinput.New(), pattern: textinput.New(), search: textinput.New()}
	if src == "" {
		path := filepath.Join(os.Getenv("APPDATA"), "io.github.clash-verge-rev.clash-verge-rev", "clash-verge.yaml")
		if _, e := os.Stat(path); e == nil {
			src = path
		}
	}
	m.src.Prompt = ""
	m.src.Placeholder = "粘贴订阅网址或 YAML 文件路径"
	m.src.CharLimit = 8192
	m.src.EchoMode = textinput.EchoPassword
	m.src.EchoCharacter = '•'
	m.src.SetValue(src)
	m.pattern.Prompt = ""
	m.pattern.Placeholder = "全部节点，可输入 日本|香港 或 0[.]1倍"
	if filter != ".*" {
		m.pattern.SetValue(filter)
	}
	m.search.Prompt = "筛选  "
	m.search.Placeholder = "按名称查找"
	m.resize()
	if src == "" {
		m.edit(1)
	}
	if o.dual {
		m.mode = 3
		m.base.dual = false
		m.base.shortlist, m.base.finalists, m.base.small, m.base.large = 12, 4, 64, 768
	} else if !o.custom && o.small == 64 && o.large == 768 && o.shortlist == 12 && o.finalists == 4 {
		m.preset(3)
	}
	return m
}
func (m *model) resize() {
	m.src.Width = max(10, m.w-20)
	m.pattern.Width = m.src.Width
	m.search.Width = m.src.Width
}
func (m *model) preset(i int) {
	m.mode = i
	m.opts = m.base
	m.opts.dual = false
	switch i {
	case 3:
		m.opts = dualPlan(m.base)
	case 1:
		m.opts.shortlist = 24
		m.opts.finalists = 8
		m.opts.small = 32
		m.opts.large = 384
	case 2:
		m.opts.shortlist = 8
		m.opts.finalists = 3
		m.opts.small = 32
		m.opts.large = 384
	}
}
func (m *model) edit(i int) {
	m.src.Blur()
	m.pattern.Blur()
	m.search.Blur()
	m.focus = i
	m.msg = ""
	switch i {
	case 1:
		m.src.Focus()
	case 2:
		m.pattern.Focus()
	case 3:
		m.search.Focus()
	}
}
func (m *model) Init() tea.Cmd { return nil }
func launch(src, filter string, o options) int {
	m := newModel(src, filter, o)
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	if m.cancel != nil {
		m.cancel()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "交互界面启动失败，请在终端运行或使用 -cli")
		return 2
	}
	return 0
}
func (m *model) load() tea.Cmd {
	src := strings.Trim(strings.TrimSpace(m.src.Value()), "\"'")
	if src == "" || src == "-" {
		m.edit(1)
		m.msg = "请输入文件路径或订阅链接"
		return nil
	}
	re, e := regexp.Compile(m.pattern.Value())
	if e != nil {
		m.edit(2)
		m.msg = "筛选表达式无效"
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.state = loading
	m.stopping = false
	m.msg = ""
	return func() tea.Msg {
		defer cancel()
		b, e := inputCtx(ctx, src)
		if e != nil {
			return loaded{err: e}
		}
		nodes, e := parseList(b, re, io.Discard)
		if e != nil {
			return loaded{err: e}
		}
		rows := make([]node, len(nodes))
		for i, n := range nodes {
			n.proxy.Close()
			n.proxy = nil
			n.id = i
			rows[i] = *n
		}
		return loaded{data: b, rows: rows}
	}
}
func wait(ch <-chan tea.Msg) tea.Cmd { return func() tea.Msg { return <-ch } }
func clockTick() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(t time.Time) tea.Msg { return tick(t) })
}
func (m *model) startTest() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.state = running
	m.checks = nil
	m.start = time.Now()
	m.elapsed = 0
	m.stopping = false
	m.stopped = false
	m.msg = ""
	m.round = 0
	m.count = 0
	m.total = len(m.rows)
	m.passed = 0
	m.pos = 0
	m.tab = 0
	m.search.Reset()
	m.active = nil
	for i, n := range m.rows {
		m.rows[i] = node{id: i, Name: n.Name, Kind: n.Kind, Rate: n.Rate, Known: n.Known}
	}
	ch := make(chan tea.Msg, len(m.rows)*4+6)
	m.events = ch
	b := m.data
	re := regexp.MustCompile(m.pattern.Value())
	o := m.opts
	o.ctx = ctx
	o.notify = func(p progress) { ch <- p }
	go func() {
		defer cancel()
		a, e := parseList(b, re, io.Discard)
		if e == nil {
			for i, n := range a {
				n.id = i
			}
			tournament(a, o, (*node).run)
			for _, n := range a {
				n.proxy.Close()
			}
		}
		ch <- finished{e, ctx.Err() != nil}
	}()
	return tea.Batch(wait(ch), clockTick())
}
func (m *model) Update(v tea.Msg) (tea.Model, tea.Cmd) {
	switch x := v.(type) {
	case tea.WindowSizeMsg:
		m.w = x.Width
		m.h = x.Height
		m.resize()
	case verification:
		m.checking = false
		m.cancel()
		if m.checks == nil {
			m.checks = map[int]string{}
		}
		m.checks[x.id] = x.String()
	case loaded:
		m.checks = nil
		m.state = home
		if !m.stopping {
			if x.err != nil {
				m.msg = x.err.Error()
			} else {
				m.rows = x.rows
				m.data = x.data
				m.pos = 0
				m.tab = 0
				m.search.Reset()
				m.state = ready
			}
		}
		m.stopping = false
	case progress:
		if x.ids != nil {
			m.round = x.round
			m.count = 0
			m.passed = 0
			m.total = len(x.ids)
			m.active = map[int]bool{}
			for _, i := range x.ids {
				m.active[i] = true
			}
		} else {
			n := x.item
			m.rows[n.id] = *n
			m.count++
			if n.Failure == "" && (n.Multi == nil || n.Multi.Mbps > 0) {
				m.passed++
			}
			delete(m.active, n.id)
		}
		return m, wait(m.events)
	case tick:
		if m.state == running {
			m.elapsed = time.Since(m.start)
			return m, clockTick()
		}
	case finished:
		m.elapsed = time.Since(m.start)
		m.stopped = x.stopped
		m.stopping = false
		m.active = nil
		m.state = done
		m.pos = 0
		if x.err != nil {
			m.msg = x.err.Error()
		}
	}
	if k, ok := v.(tea.KeyMsg); ok {
		s := k.String()
		if s == "ctrl+c" || (m.focus == 0 && s == "q") {
			if m.cancel != nil {
				m.cancel()
			}
			return m, tea.Quit
		}
		if m.checking {
			if s == "esc" {
				m.cancel()
			}
			return m, nil
		}
		if m.focus == 0 && s == "d" && (m.state == ready || m.state == done) {
			rows := m.visible()
			if len(rows) == 0 {
				return m, nil
			}
			id := rows[min(m.pos, len(rows)-1)].id
			data, opts := m.data, m.opts
			re := regexp.MustCompile(m.pattern.Value())
			ctx, cancel := context.WithCancel(context.Background())
			m.checking = true
			m.cancel = cancel
			return m, func() tea.Msg {
				a, e := parseList(data, re, io.Discard)
				if e != nil {
					return verification{id: id, Status: "解析失败"}
				}
				defer func() {
					for _, n := range a {
						n.proxy.Close()
					}
				}()
				if id >= len(a) {
					return verification{id: id, Status: "未找到节点"}
				}
				a[id].id = id
				return verify(ctx, a[id], opts)
			}
		}
		if m.focus != 0 {
			switch s {
			case "esc":
				if m.focus == 3 {
					m.search.Reset()
				}
				m.edit(0)
				return m, nil
			case "enter":
				search := m.focus == 3
				m.edit(0)
				if !search {
					return m, m.load()
				}
				return m, nil
			case "tab":
				if m.focus != 3 {
					m.edit(3 - m.focus)
				}
				return m, nil
			case "ctrl+u":
				switch m.focus {
				case 1:
					m.src.Reset()
				case 2:
					m.pattern.Reset()
				case 3:
					m.search.Reset()
				}
				return m, nil
			}
		} else {
			if s == "esc" {
				if m.state == running || m.state == loading {
					m.stopping = true
					m.cancel()
				} else if m.search.Value() != "" {
					m.search.Reset()
					m.pos = 0
				} else if m.state != home {
					m.state = home
					m.data = nil
					m.rows = nil
					m.msg = ""
				}
				return m, nil
			}
			if (s == "m" || s == "tab") && (m.state == home || m.state == ready) {
				m.preset([]int{3, 2, 0, 1}[m.mode])
				return m, nil
			}
			switch m.state {
			case home:
				switch s {
				case "s":
					m.edit(1)
					m.src.Reset()
				case "f", "/":
					m.edit(2)
				case "enter":
					return m, m.load()
				}
			case ready, done, running:
				switch s {
				case "enter":
					if m.state == ready {
						return m, m.startTest()
					}
				case "r":
					if m.state == done {
						m.state = ready
						m.tab = 0
						m.pos = 0
						m.search.Reset()
						m.msg = ""
					}
				case "/":
					m.edit(3)
					m.pos = 0
				case "tab":
					if m.state == done {
						m.tab = (m.tab + 1) % 5
						m.pos = 0
					}
				case "up", "k":
					m.pos--
				case "down", "j":
					m.pos++
				case "pgup":
					m.pos -= m.page()
				case "pgdown":
					m.pos += m.page()
				case "home":
					m.pos = 0
				case "end":
					m.pos = len(m.rows) - 1
				}
				m.pos = max(0, min(m.pos, len(m.visible())-1))
			}
			return m, nil
		}
	}
	var cmd tea.Cmd
	switch m.focus {
	case 1:
		m.src, cmd = m.src.Update(v)
	case 2:
		m.pattern, cmd = m.pattern.Update(v)
	case 3:
		m.search, cmd = m.search.Update(v)
	}
	return m, cmd
}
func (m *model) visible() []node {
	var a []node
	for _, n := range m.rows {
		if m.state == done && ((m.tab == 1 && !n.webEligible()) || (m.tab == 2 && !n.videoEligible()) || (m.tab == 3 && n.Pass != 3) || (m.tab == 4 && n.Failure == "")) {
			continue
		}
		if strings.Contains(strings.ToLower(n.Name), strings.ToLower(m.search.Value())) {
			a = append(a, n)
		}
	}
	if m.state == done {
		sort.SliceStable(a, func(i, j int) bool {
			x, y := a[i], a[j]
			if m.tab == 1 {
				return x.WebScore > y.WebScore
			}
			if m.tab == 2 {
				return x.VideoScore > y.VideoScore
			}
			if x.Pass != y.Pass {
				return x.Pass > y.Pass
			}
			return x.Score > y.Score
		})
	}
	return a
}

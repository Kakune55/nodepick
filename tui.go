package main

import (
	"context"
	"fmt"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/metacubex/mihomo/component/dialer"
	"io"
	"net"
	"nodepick/internal/motion"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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
	clash                                                           clashState
	nicResults                                                      map[string]nicResult
	nicGeneration                                                   int
	profiles                                                        []localProfile
	profilePos                                                      int
	choosingProfile                                                 bool
	nics                                                            []string
	nicPos                                                          int
	detail                                                          bool
	manualBytes                                                     int64
	dualOpts                                                        options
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

func configPaths() []string {
	const app = "io.github.clash-verge-rev.clash-verge-rev"
	home, _ := os.UserHomeDir()
	config, _ := os.UserConfigDir() // %AppData%, ~/Library/Application Support, or XDG_CONFIG_HOME
	var paths []string
	if runtime.GOOS == "linux" {
		data := os.Getenv("XDG_DATA_HOME")
		if !filepath.IsAbs(data) {
			data = filepath.Join(home, ".local", "share")
		}
		paths = append(paths, filepath.Join(data, app, "clash-verge.yaml"))
	}
	paths = append(paths, filepath.Join(config, app, "clash-verge.yaml"))
	if runtime.GOOS == "linux" {
		paths = append(paths, filepath.Join(home, ".var", "app", app, "data", app, "clash-verge.yaml"))
	}
	for _, root := range []string{config, filepath.Join(home, ".config")} {
		for _, client := range []string{"mihomo", "clash"} {
			paths = append(paths, filepath.Join(root, client, "config.yaml"), filepath.Join(root, client, "config.yml"))
		}
	}
	return paths
}
func localProfiles() []localProfile {
	paths := configPaths()
	var profiles []localProfile
	seen := make(map[string]bool)
	for _, path := range paths {
		if !filepath.IsAbs(path) || seen[path] {
			continue
		}
		seen[path] = true
		dir := filepath.Dir(path)
		verge := filepath.Base(path) == "clash-verge.yaml"
		var subscriptions []localProfile
		if verge {
			subscriptions = vergeProfiles(dir)
		}
		if usableProfile(path) {
			p := localProfile{name: filepath.Base(dir) + " / " + filepath.Base(path), path: path}
			if verge {
				p.name = "Clash Verge · 运行配置"
				if len(subscriptions) > 0 && subscriptions[0].current {
					p.quota = subscriptions[0].quota
				}
			}
			profiles = append(profiles, p)
		}
		profiles = append(profiles, subscriptions...)
	}
	return profiles
}

func newModel(src, filter string, o options) *model {
	m := &model{w: 90, h: 25, base: o, opts: o, src: textinput.New(), pattern: textinput.New(), search: textinput.New()}
	if src == "" {
		m.profiles = localProfiles()
		if len(m.profiles) > 0 {
			src = m.profiles[0].path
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
		m.dualOpts = o
		m.base.dual = false
		m.base.custom = false
		m.base.shortlist, m.base.finalists, m.base.small, m.base.large = 12, 4, 64, 768
		m.preset(3)
	} else {
		m.dualOpts = dualPlan(o)
		if !o.custom && o.small == 64 && o.large == 768 && o.shortlist == 12 && o.finalists == 4 {
			m.preset(1)
		}
	}
	return m
}
func (m *model) resize() {
	m.src.Width = max(10, m.w-20)
	m.pattern.Width = m.src.Width
	m.search.Width = m.src.Width
}

// Presets are ordered by test intensity. The original mode IDs also select
// the sampling parameters in preset.
var tiers = [...]struct {
	mode int
	name string
}{{2, "Lite"}, {1, "Standard"}, {0, "Heavy"}, {3, "Max"}}

func (m *model) tier() int {
	for i, t := range tiers {
		if t.mode == m.mode {
			return i
		}
	}
	return 0
}

func (m *model) preset(i int) {
	m.mode = i
	m.opts = m.base
	m.opts.dual = false
	switch i {
	case 3:
		m.opts = m.dualOpts
		m.opts.allWeb = !m.opts.custom
	case 0:
		if !m.base.custom {
			m.opts = dualPlan(m.base)
			m.opts.allWeb = true
			m.opts.finalists = 16
			m.opts.deep = min(3, m.base.deep)
		}
	case 1:
		m.opts.allWeb = true
		m.opts.finalists = 8
		m.opts.small = 32
		m.opts.large = 1024
	case 2:
		m.opts.allWeb = true
		m.opts.finalists = 4
		m.opts.small = 32
		m.opts.large = 512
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
func (m *model) selectProfile(key string) {
	if !m.choosingProfile {
		m.profiles = localProfiles()
		if len(m.profiles) == 0 {
			m.msg = "未找到本地配置"
			return
		}
		m.msg = ""
		m.profilePos = 0
		for i, p := range m.profiles {
			if p.path == m.src.Value() {
				m.profilePos = i
				break
			}
		}
		m.choosingProfile = true
		return
	}
	switch key {
	case "up", "k":
		m.profilePos = max(0, m.profilePos-1)
	case "down", "j":
		m.profilePos = min(len(m.profiles)-1, m.profilePos+1)
	case "enter":
		m.src.SetValue(m.profiles[m.profilePos].path)
		m.edit(0)
		m.choosingProfile = false
	case "esc", "p":
		m.choosingProfile = false
	}
}

func (m *model) selectNIC(key string) {
	if m.nics == nil {
		list, err := net.Interfaces()
		if err != nil {
			m.msg = "网卡读取失败"
			return
		}
		m.msg = ""
		m.nics = []string{""}
		m.nicPos = 0
		current := dialer.DefaultInterface.Load()
		for _, nic := range list {
			if nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 {
				continue
			}
			if nic.Name == current {
				m.nicPos = len(m.nics)
			}
			m.nics = append(m.nics, nic.Name)
		}
		return
	}
	switch key {
	case "up", "k":
		m.nicPos = max(0, m.nicPos-1)
	case "down", "j":
		m.nicPos = min(len(m.nics)-1, m.nicPos+1)
	case "enter":
		name := m.nics[m.nicPos]
		if name != "" {
			nic, err := net.InterfaceByName(name)
			if err != nil || nic.Flags&net.FlagUp == 0 {
				m.msg = "网卡已断开"
				m.nics = nil
				return
			}
		}
		setOutboundInterface(name)
		m.nics = nil
	case "esc", "f2":
		m.nics = nil
	}
}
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
	return tea.Tick(motion.FrameInterval, func(t time.Time) tea.Msg { return tick(t) })
}
func (m *model) startTest() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.state = running
	m.checks = nil
	m.manualBytes = 0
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
		o.historyPath = o.cachePath(b)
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
	case discovered:
		return m, m.receiveClash(x)
	case switched:
		c := &m.clash
		c.writing = false
		if x.err != nil {
			c.notice = x.err.Error()
			c.client = nil
			c.groups = nil
			return m, nil
		}
		g := c.groups[x.group]
		g.Now = x.name
		c.groups[x.group] = g
		c.notice = "已切换 · " + label(x.group) + " → " + x.name
		return m, nil
	case nicResult:
		if m.nics != nil && x.generation == m.nicGeneration {
			m.nicResults[x.name] = x
		}
	case verification:
		m.checking = false
		m.cancel()
		if m.checks == nil {
			m.checks = map[int]string{}
		}
		m.manualBytes += x.Bytes
		m.checks[x.id] = "四路  " + x.String()
	case loaded:
		m.checks = nil
		m.manualBytes = 0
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
				m.clash = clashState{seq: m.clash.seq, selected: m.clash.selected}
				return m, m.refreshClash(false, "")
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
			if n.Failure == "" && n.RepeatError == "" {
				m.passed++
			} else {
				m.rows[n.id].failedRound = x.round + 1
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
	if _, ok := v.(finished); ok {
		return m, m.refreshClash(false, "")
	}
	if k, ok := v.(tea.KeyMsg); ok {
		s := k.String()
		if s == "ctrl+c" || (m.focus == 0 && s == "q") {
			if m.cancel != nil {
				m.cancel()
			}
			return m, tea.Quit
		}
		if m.clash.writing {
			return m, nil
		}
		if !m.checking && m.focus == 0 && (m.state == ready || m.state == done) && (s == " " || s == "g" || m.clash.menu != nil) {
			return m, m.clashKey(s)
		}
		if m.checking {
			if s == "esc" {
				m.cancel()
			}
			return m, nil
		}
		if m.state == home && (m.choosingProfile || (s == "p" && m.focus == 0 && m.nics == nil)) {
			m.selectProfile(s)
			return m, nil
		}
		if m.state == home && (m.nics != nil || s == "f2") {
			opening := m.nics == nil
			m.selectNIC(s)
			if m.nics != nil && (opening || s == "r") {
				m.nicGeneration++
				m.nicResults = make(map[string]nicResult)
				var cmds []tea.Cmd
				for _, name := range m.nics {
					cmds = append(cmds, checkNIC(name, m.nicGeneration))
				}
				return m, tea.Batch(cmds...)
			}
			return m, nil
		}
		if m.focus == 0 && (s == "d" || s == "v" || s == "V") && (m.state == ready || m.state == done) {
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
		if m.detail {
			switch s {
			case "esc", "enter":
				m.detail = false
			case "up", "k":
				m.pos = max(0, m.pos-1)
			case "down", "j":
				m.pos = min(len(m.visible())-1, m.pos+1)
			}
			return m, nil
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
			if s == "b" && (m.state == home || m.state == ready) {
				o := m.opts
				switch o.budgetMiB {
				case 16:
					o.budgetMiB = 64
				case 64:
					o.budgetMiB = 256
					if m.mode == 3 && !o.custom {
						o.finalists = 96
						if o.deep > 0 {
							o.deep = 24
						}
					}
				case 256:
					if m.mode == 3 {
						o.finalists, o.deep = m.dualOpts.finalists, m.dualOpts.deep
					}
					o.budgetMiB = 0
				default:
					o.budgetMiB = 16
				}
				if o.fit(1).finalists == 0 {
					m.msg = "当前样本超过预算，请调整样本大小"
					return m, nil
				}
				m.msg = ""
				m.opts = o
				return m, nil
			}
			if m.state == home || m.state == ready {
				switch s {
				case "m", "tab", "right", "shift+tab", "left":
					delta := 1
					if s == "left" || s == "shift+tab" {
						delta = -1
					}
					m.preset(tiers[(m.tier()+delta+len(tiers))%len(tiers)].mode)
					return m, nil
				}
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
						if m.opts.fit(len(m.rows)).finalists == 0 {
							m.msg = "预算不足"
							return m, nil
						}
						return m, m.startTest()
					}
					if m.state == done && len(m.visible()) > 0 {
						m.detail = true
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
				case "tab", "shift+tab", "left", "right", "1", "2", "3", "4", "5":
					if m.state == done {
						switch s {
						case "shift+tab", "left":
							m.tab = (m.tab + 4) % 5
						case "tab", "right":
							m.tab = (m.tab + 1) % 5
						default:
							m.tab = int(s[0] - '1')
						}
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
		if m.state == done && ((m.tab == 1 && !n.webEligible()) || (m.tab == 2 && !n.videoEligible()) || (m.tab == 3 && n.Pass != 3) || (m.tab == 4 && n.Failure == "" && n.RepeatError == "")) {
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
			if m.tab == 3 && x.Rate != y.Rate {
				return x.Rate < y.Rate
			}
			if x.Pass != y.Pass {
				return x.Pass > y.Pass
			}
			return x.Score > y.Score
		})
	}
	return a
}

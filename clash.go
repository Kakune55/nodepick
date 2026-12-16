package main

import (
	"context"
	"fmt"
	"nodepick/internal/mihomo"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type clashState struct {
	client                             *mihomo.Client
	groups                             mihomo.Groups
	selected, preview, notice, pending string
	menu                               []string
	cursor, seq                        int
	writing                            bool
}
type discovered struct {
	seq    int
	client *mihomo.Client
	groups mihomo.Groups
	err    error
	menu   bool
	target string
}
type switched struct {
	group, name string
	err         error
}

func (m *model) refreshClash(menu bool, target string) tea.Cmd {
	c := &m.clash
	c.writing = menu || target != ""
	c.seq++
	seq := c.seq
	c.notice = "正在读取 Clash…"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		client, groups, err := mihomo.Discover(ctx, configPaths())
		return discovered{seq, client, groups, err, menu, target}
	}
}

func (c *clashState) choices(rows []node, target string) []string {
	names := map[string]bool{}
	for _, n := range rows {
		names[n.Name] = true
	}
	var keys []string
	for key, g := range c.groups {
		for _, name := range g.All {
			if names[name] && (target == "" || name == target) {
				keys = append(keys, key)
				break
			}
		}
	}
	priority := func(k string) int {
		if k == c.selected {
			return 0
		}
		if strings.Contains(k, "节点选择") {
			return 1
		}
		if k == "GLOBAL" {
			return 3
		}
		return 2
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if priority(a) != priority(b) {
			return priority(a) < priority(b)
		}
		if len(c.groups[a].All) != len(c.groups[b].All) {
			return len(c.groups[a].All) > len(c.groups[b].All)
		}
		return a < b
	})
	return keys
}

func (m *model) receiveClash(x discovered) tea.Cmd {
	c := &m.clash
	if x.seq != c.seq || m.state == home || m.state == loading {
		return nil
	}
	c.writing = false
	c.client, c.groups, c.notice = x.client, x.groups, ""
	if x.err != nil {
		c.notice = x.err.Error()
		return nil
	}
	previous := c.selected
	c.preview = ""
	keys := c.choices(m.rows, x.target)
	if len(keys) == 0 {
		c.notice = "Clash · 无匹配的手动策略组"
		return nil
	}
	if !slices.Contains(keys, c.selected) {
		c.selected = ""
	}
	if c.selected == "" && len(keys) > 1 && strings.Contains(keys[0], "节点选择") {
		c.preview = keys[0]
	}
	if x.menu || (x.target != "" && c.selected == "" && (len(keys) > 1 || previous != "")) {
		c.menu, c.cursor, c.pending = keys, 0, x.target
		return nil
	}
	if len(keys) == 1 {
		c.selected = keys[0]
	}
	if x.target != "" {
		return c.apply(x.target)
	}
	return nil
}

func (c *clashState) apply(name string) tea.Cmd {
	group, client := c.selected, c.client
	c.writing = true
	c.notice = "正在切换 · " + name
	c.seq++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		return switched{group, name, client.Select(ctx, group, name)}
	}
}

func (m *model) clashKey(key string) tea.Cmd {
	c := &m.clash
	if c.menu != nil {
		switch key {
		case "up", "k":
			c.cursor = max(0, c.cursor-1)
		case "down", "j":
			c.cursor = min(len(c.menu)-1, c.cursor+1)
		case "esc":
			c.menu = nil
			c.pending = ""
		case "enter":
			c.selected = c.menu[c.cursor]
			c.menu = nil
			target := c.pending
			c.pending = ""
			if target != "" {
				return c.apply(target)
			}
		}
		return nil
	}
	if key == "g" {
		return m.refreshClash(true, "")
	}
	rows := m.visible()
	if len(rows) == 0 {
		return nil
	}
	name := rows[max(0, min(m.pos, len(rows)-1))].Name
	if c.client == nil {
		return m.refreshClash(false, name)
	}
	c.seq++ // Supersede background refresh before opening the menu.
	c.notice = ""
	if c.selected != "" && slices.Contains(c.groups[c.selected].All, name) {
		return c.apply(name)
	}
	keys := c.choices(m.rows, name)
	if len(keys) == 0 {
		c.notice = "Clash · 节点未匹配，按 g 刷新"
		return nil
	}
	if len(keys) == 1 && c.selected == "" {
		c.selected = keys[0]
		return c.apply(name)
	}
	c.menu, c.cursor, c.pending = keys, 0, name
	return nil
}

func (c clashState) display(name string) string {
	key := c.selected
	if key == "" {
		key = c.preview
	}
	if key != "" && c.groups[key].Now == name {
		return "● " + name
	}
	return name
}
func (c clashState) status() string {
	if c.notice != "" {
		return c.notice
	}
	if c.selected != "" {
		return fmt.Sprintf("Clash · %s → %s", label(c.selected), label(c.groups[c.selected].Now))
	}
	if c.preview != "" {
		return "Clash · " + label(c.preview) + " → " + label(c.groups[c.preview].Now)
	}
	if c.client != nil {
		return "Clash 已连接 · g 选组"
	}
	return ""
}

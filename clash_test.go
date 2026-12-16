package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"nodepick/internal/mihomo"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestClashSwitch(t *testing.T) {
	var puts atomic.Int32
	const group = "🚀 节点选择"
	const target = "日本 02 & +"
	var current atomic.Value
	current.Store("美国")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			w.WriteHeader(401)
			return
		}
		g := mihomo.Group{Type: "Selector", Now: current.Load().(string), All: []string{"美国", target}}
		if r.URL.Path == "/proxies" {
			json.NewEncoder(w).Encode(map[string]any{"proxies": mihomo.Groups{group: g, "GLOBAL": g, "自动": {Type: "URLTest", All: g.All}}})
			return
		}
		if r.URL.Path != "/proxies/"+group {
			w.WriteHeader(404)
			return
		}
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(g)
			return
		}
		var body struct{ Name string }
		if r.Method != "PUT" || json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(400)
			return
		}
		puts.Add(1)
		if body.Name == target {
			current.Store(target)
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	t.Setenv("NODEPICK_CONTROLLER", server.URL)
	t.Setenv("NODEPICK_SECRET", "test")
	m := newModel("test.yaml", ".*", defaults())
	m.state = done
	m.rows = []node{{Name: "美国"}, {Name: target}}
	m.Update(m.refreshClash(false, "")())
	if len(m.clash.groups) != 2 || !strings.Contains(m.View(), "● 美国") {
		t.Fatal(m.View())
	}
	m.search.SetValue("日本")
	space := tea.KeyMsg{Type: tea.KeySpace}
	m.Update(space)
	if len(m.clash.menu) != 2 || puts.Load() != 0 {
		t.Fatal(m.View())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if puts.Load() != 0 {
		t.Fatal("cancel wrote")
	}
	m.detail = true
	m.Update(space)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal(m.View())
	}
	m.Update(cmd())
	if puts.Load() != 1 || !strings.Contains(m.View(), "● "+target) {
		t.Fatal(m.View())
	}
	_, cmd = m.Update(space)
	m.Update(cmd())
	if puts.Load() != 1 {
		t.Fatal("duplicate write")
	}
	if err := m.clash.client.Select(context.Background(), group, "unknown"); err == nil || puts.Load() != 1 {
		t.Fatal("unknown node")
	}
	if err := m.clash.client.Select(context.Background(), group, "美国"); err == nil {
		t.Fatal("missing readback check")
	}
}

func TestClashReadOnly(t *testing.T) {
	if os.Getenv("NODEPICK_TEST_LOCAL") != "1" {
		t.Skip("optional local IPC test")
	}
	t.Setenv("NODEPICK_CONTROLLER", "")
	_, groups, err := mihomo.Discover(context.Background(), configPaths())
	if err != nil || len(groups) == 0 {
		t.Fatal(err)
	}
	t.Log("selectors", len(groups))
}

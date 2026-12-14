package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func defaults() options {
	return options{small: 64, large: 768, workers: 6, shortlist: 12, finalists: 4, timeout: time.Second, ping: "https://localhost:4443/test", download: "https://localhost/data?size={bytes}"}
}
func TestPreviewAndFailure(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer proxy.Close()
	path := filepath.Join(t.TempDir(), "test.yaml")
	content := fmt.Sprintf("proxies:\n  - {name: local-test, type: http, server: 127.0.0.1, port: %d}", proxy.Listener.Addr().(*net.TCPAddr).Port)
	if e := os.WriteFile(path, []byte(content), 0600); e != nil {
		t.Fatal(e)
	}
	m := newModel(path, ".*", defaults())
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	_, cmd := m.Update(enter)
	m.Update(cmd())
	if m.state != ready || len(m.rows) != 1 || m.opts.finalists != 64 || !m.opts.dual {
		t.Fatal(m.View())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.opts.finalists != 3 {
		t.Fatal(m.opts)
	}
	m.Update(enter)
	for m.state == running {
		select {
		case v := <-m.events:
			m.Update(v)
		case <-time.After(3 * time.Second):
			t.Fatal("stuck")
		}
	}
	if m.state != done || m.rows[0].Failure == "" || !strings.Contains(m.View(), "无有效样本") {
		t.Fatal(m.View())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if m.state != ready {
		t.Fatal(m.state)
	}
}
func TestLayoutAndPrivacy(t *testing.T) {
	m := newModel("https://example.com/token123", "", defaults())
	if strings.Contains(m.View(), "token123") {
		t.Fatal("URL exposed")
	}
	m.edit(1)
	if strings.Contains(m.View(), "token123") {
		t.Fatal("editing URL exposed")
	}
	m.edit(0)
	m.rows = []node{{Name: "🇯🇵 测试节点 very long " + strings.Repeat("长", 50), Pass: 3, WebScore: 70, VideoScore: 65, Score: 81, Rate: .1, Known: true, MS: [3]float64{122, 233, 344}, FirstMS: [3]float64{122, 150, 180}}, {Name: "bad", Failure: "超时"}, {Name: "other", Pass: 1}}
	for _, w := range []int{54, 80, 120} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 15})
		for _, s := range []int{home, loading, ready, running, done} {
			m.state = s
			v := m.View()
			if strings.Count(v, "\n") >= m.h {
				t.Fatal("height", s)
			}
			for _, l := range strings.Split(v, "\n") {
				if ansi.StringWidth(l) > w {
					t.Fatal("width", l)
				}
			}
			if s == done && (!strings.Contains(v, "MiB/s") || !strings.Contains(v, "81.0")) {
				t.Fatal(v)
			}
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if len(m.visible()) != 1 || m.visible()[0].Pass != 3 {
		t.Fatal("web")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if len(m.visible()) != 1 || m.visible()[0].Name != "bad" {
		t.Fatal("failure")
	}
}

func TestLiveTournament(t *testing.T) {
	m := newModel("local", ".*", defaults())
	m.state = running
	a := make([]*node, 30)
	for i := range a {
		a[i] = &node{id: i, Name: fmt.Sprint(i), Rate: 1}
		m.rows = append(m.rows, *a[i])
	}
	m.start = time.Now()
	events := make(chan tea.Msg, 100)
	o := m.opts
	o.notify = func(p progress) { events <- p }
	out := tournament(a, o, func(n *node, o options, r int) {
		n.Pass = r + 1
		n.MS[r] = 100 + float64(n.id)
		n.Bytes += o.size(r)
		n.Score = n.quality(r)
	})
	close(events)
	for x := range events {
		m.Update(x)
	}
	m.Update(finished{})
	if len(out) != 30 || m.count != 30 || m.round != 2 || m.passed != 30 || m.visible()[0].Name != "0" || !strings.Contains(m.View(), "37.500") {
		t.Fatal(m.View())
	}
}
func TestCancel(t *testing.T) {
	m := newModel("local", ".*", defaults())
	m.state = running
	called := false
	m.cancel = func() { called = true }
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !called || !m.stopping {
		t.Fatal("cancel")
	}
	m.Update(finished{stopped: true})
	if !m.stopped || m.state != done || m.stopping {
		t.Fatal(m.View())
	}
}

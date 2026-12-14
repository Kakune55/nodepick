package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSingleStreamPlan(t *testing.T) {
	o := dualPlan(defaults())
	o.deep = 6
	if o.budget(500) != (500*32+48*1024)<<10 {
		t.Fatal(o.budget(500))
	}
	for _, cap := range []int{2, 16, 50, 64} {
		o.budgetMiB = cap
		a := make([]*node, 500)
		for i := range a {
			a[i] = &node{Name: strconv.Itoa(i), Rate: 1}
		}
		out := tournament(a, o, func(n *node, o options, r int) { n.Bytes += o.size(r); n.Pass = min(r+1, 3) })
		var used int64
		for _, n := range a {
			used += n.Bytes
		}
		if len(out) == 0 || used != o.budget(len(a)) || used > int64(cap)<<20 {
			t.Fatal(cap, used, o.budget(len(a)))
		}
	}
}

func TestSlowStarter(t *testing.T) {
	a := []*node{{}, {SteadyMiBs: 10}, {SteadyMiBs: 8}, {SteadyMiBs: 1, Accelerating: true}}
	picked := deepCandidates(a, 3)
	if picked[1] != a[3] || picked[2] != a[1] {
		t.Fatal(picked)
	}
	path := filepath.Join(t.TempDir(), "history.json")
	a[3].Name = "slow"
	a[3].Pass = 3
	a[3].VideoScore = 90
	remember(a, path)()
	fresh := &node{Name: "slow"}
	remember([]*node{fresh}, path)
	if fresh.historyScore <= 0 || fresh.Score != 0 {
		t.Fatal(fresh)
	}
}

func TestSingleDownloadAndDeep(t *testing.T) {
	h := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			w.WriteHeader(204)
			return
		}
		size, _ := strconv.Atoi(r.URL.Query().Get("size"))
		w.Header().Set("Content-Type", "application/octet-stream")
		for ; size > 0; size -= 32 << 10 {
			w.Write([]byte(strings.Repeat("X", 32<<10)))
			time.Sleep(time.Millisecond)
		}
	}))
	defer h.Close()
	o := dualPlan(defaults())
	o.deep = 6
	o.ping = h.URL
	o.download = h.URL + "?size={bytes}"
	n := &node{rt: h.Client().Transport.(*http.Transport)}
	out := tournament([]*node{n}, o, (*node).run)
	if len(out) != 1 || n.Bytes != o.budget(1) || n.WarmSamples != 3 || !n.DeepTested || n.DownloadSamples != 2 || n.Score <= 0 {
		t.Fatalf("%+v", n)
	}
}

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDualBoards(t *testing.T) {
	o := dualPlan(defaults())
	o.download = defaultDownload
	if o.endpoint(1) != webObject || o.limit(2) != 18*time.Second || o.budget(61) != (61*32+24*1024)<<10 {
		t.Fatal(o)
	}
	a := &node{Name: "web", Pass: 2, WebScore: 90, Failure: "HTTP 429"}
	b := &node{Name: "video", Pass: 3, WebScore: 70, SteadyMiBs: 6}
	c := &node{Name: "slow", Pass: 3, WebScore: 75}
	c.BodyMiBs[2] = 0.5
	b.VideoScore = b.gradeVideo()
	c.VideoScore = c.gradeVideo()
	w, v := boards([]*node{a, b, c})
	if len(w) != 3 || len(v) != 2 || w[0] != a || v[0] != b {
		t.Fatal(w, v)
	}
}
func TestSpread(t *testing.T) {
	a := []*node{{Name: "美国1", Score: 90}, {Name: "美国2", Score: 80}, {Name: "美国3", Score: 70}, {Name: "美国4", Score: 66}, {Name: "日本1", Score: 50}}
	if dualCandidates(a, 4, 1, 0)[3] != a[4] {
		t.Fatal("missing region")
	}
	for _, n := range a[:4] {
		n.lastTest = 1
	}
	pick := dualCandidates(a, 2, 2, 0)
	if pick[0] != a[0] || pick[1] != a[4] {
		t.Fatal("missing untested contender")
	}
}
func TestSteadySample(t *testing.T) {
	h := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", "1048576")
		for i := 0; i < 8; i++ {
			if i == 1 {
				time.Sleep(140 * time.Millisecond)
			}
			time.Sleep(16 * time.Millisecond)
			w.Write([]byte(strings.Repeat("A", 128<<10)))
		}
	}))
	defer h.Close()
	s := measure(context.Background(), h.Client().Transport, h.URL, 1<<20)
	if s.reason != "" || s.bytes != 1<<20 || s.variation == nil || s.steady <= s.speed {
		t.Fatalf("%+v", s)
	}
}

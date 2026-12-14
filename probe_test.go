package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestConnectionReuseAndBody(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ping", "/close":
			if r.Method != "HEAD" {
				t.Error("expected HEAD")
			}
			if r.URL.Path == "/close" {
				w.Header().Set("Connection", "close")
			}
			w.WriteHeader(204)
		case "/file":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", r.URL.Query().Get("n"))
			if r.Method == "HEAD" {
				return
			}
			size := 32 << 10
			if r.URL.Query().Get("n") == "131072" {
				size = 128 << 10
			}
			for i := 0; i < 4; i++ {
				if i > 0 {
					time.Sleep(20 * time.Millisecond)
				}
				w.Write(make([]byte, size/4))
				w.(http.Flusher).Flush()
			}
		}
	}))
	defer srv.Close()
	o := defaults()
	o.timeout = 3 * time.Second
	o.ping = srv.URL + "/ping"
	o.download = srv.URL + "/file?n={bytes}"
	o.small = 32
	o.large = 128
	n := &node{rt: srv.Client().Transport.(*http.Transport).Clone()}
	defer n.rt.CloseIdleConnections()
	for r := 0; r < 3; r++ {
		n.run(o, r)
	}
	if n.Pass != 3 || n.WarmMS <= 0 || n.Reused[0] || !n.Reused[1] || !n.Reused[2] || n.Bytes != 160<<10 || n.BodyMiBs[2] <= 0 || n.VariationPct == nil || n.FirstMS[1] <= 0 {
		t.Fatalf("unexpected measurement: %+v", n)
	}
	o.ping = srv.URL + "/close"
	n.rt.CloseIdleConnections()
	m := &node{rt: n.rt}
	m.run(o, 0)
	if m.WarmMS != 0 || m.WarmFailure != "未复用" || m.Pass != 1 {
		t.Fatalf("cold reconnect called warm: %+v", m)
	}
}
func TestWeightedScore(t *testing.T) {
	a := node{MS: [3]float64{1700, 310, 500}, WarmMS: 150}
	b := node{MS: [3]float64{700, 310, 500}, WarmMS: 450}
	if a.quality(0) <= b.quality(0) {
		t.Fatal("warm should outweigh cold here")
	}
	b = a
	b.Retried = true
	if b.quality(0) >= a.quality(0) {
		t.Fatal("no retry penalty")
	}
	a.BodyMiBs[2] = 3
	b = a
	b.BodyMiBs[2] = .3
	if a.quality(2) <= b.quality(2) {
		t.Fatal("throughput ignored")
	}
	if variation([4]float64{1, 1, 1, 1}) != 0 || variation([4]float64{1, 2, 1, 9}) <= 0 {
		t.Fatal("variation")
	}
}

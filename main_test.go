package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSources(t *testing.T) {
	link := "vless://00000000-0000-4000-8000-000000000001@127.0.0.1:443?security=tls&type=tcp#test"
	for _, s := range []string{link, base64.StdEncoding.EncodeToString([]byte(link)), "proxies:\n  - {name: a, type: socks5, server: 127.0.0.1, port: 9000}", "- {name: a, type: http, server: 127.0.0.1, port: 9001}"} {
		a, e := loadNodes([]byte(s), regexp.MustCompile(".*"))
		if e != nil || len(a) != 1 {
			t.Fatal(e)
		}
		a[0].proxy.Close()
	}
	if _, e := decode([]byte("bad-input")); e == nil {
		t.Fatal("accepted invalid data")
	}
}
func TestSubscription(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "test") }))
	defer s.Close()
	b, e := input(s.URL + "?token=private")
	if e != nil || string(b) != "test" {
		t.Fatal(e)
	}
}
func TestRounds(t *testing.T) {
	a := make([]*node, 20)
	for i := range a {
		a[i] = &node{Name: fmt.Sprint(i), Rate: 1}
	}
	a[2].Rate, a[2].Known = multiplier("美国02-0.1倍")
	o := options{workers: 4, shortlist: 12, finalists: 4, small: 64, large: 768}
	out := tournament(a, o, func(n *node, o options, r int) {
		if n == a[0] {
			n.Failure = "timeout"
			return
		}
		n.Pass++
		n.Score = 90
		n.Bytes += o.size(r)
	})
	if len(out) != 4 || out[0] != a[1] || choose(out) != a[2] {
		t.Fatal("ranking")
	}
	var b int64
	for _, n := range a {
		b += n.Bytes
	}
	if b != 3932160 {
		t.Fatal(b)
	}
	a[2].Score = 81
	if choose(out) != a[1] {
		t.Fatal("price over quality")
	}
}
func TestLocalHTTPSViaProxy(t *testing.T) {
	dest := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ping":
			w.WriteHeader(204)
		case "/bad":
			w.WriteHeader(403)
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, strings.Repeat("a", 8192))
		}
	}))
	defer dest.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != dest.Listener.Addr().String() {
			w.WriteHeader(403)
			return
		}
		up, e := net.Dial("tcp", r.Host)
		if e != nil {
			t.Error(e)
			return
		}
		defer up.Close()
		c, _, e := w.(http.Hijacker).Hijack()
		if e != nil {
			t.Error(e)
			return
		}
		defer c.Close()
		fmt.Fprint(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go io.Copy(up, c)
		io.Copy(c, up)
	}))
	defer proxy.Close()
	p := parse(map[string]any{"name": "test", "type": "http", "server": "127.0.0.1", "port": proxy.Listener.Addr().(*net.TCPAddr).Port})
	if p == nil {
		t.Fatal("parse")
	}
	defer p.Close()
	rt := transport(p)
	rt.TLSClientConfig = dest.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	for _, v := range []struct {
		path        string
		limit, want int64
		ok          bool
	}{{"/ping", 0, 0, true}, {"/data", 1024, 1024, true}, {"/data", 4096, 4096, true}, {"/bad", 10, 0, false}, {"/data", 9000, 8192, false}} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		sample := measure(ctx, rt, dest.URL+v.path, v.limit)
		b, f := sample.bytes, sample.reason
		cancel()
		if b != v.want || (f == "") != v.ok {
			t.Fatalf("%s: %d %s", v.path, b, f)
		}
	}
}
func TestReserve(t *testing.T) {
	a := []*node{{Score: 90, Rate: 1}, {Score: 89, Rate: 1}, {Score: 87, Rate: 1}, {Score: 78, Rate: .1}, {Score: 75, Rate: .01}}
	b := shortlist(a, 3, 2)
	if b[0] != a[0] || b[1] != a[3] || b[2] != a[4] || shortlist(a, 1, 2)[0] != a[0] || shortlist(a, 3, 0)[2] != a[2] {
		t.Fatal("reserve")
	}
}

package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

type sample struct {
	total, first, speed, steady float64
	bytes                       int64
	reused                      bool
	reason                      string
	variation                   *float64
}

// Time only this HTTP exchange. A new HTTP connection can still use an
// existing tunnel maintained by the underlying proxy protocol.
func measure(ctx context.Context, rt http.RoundTripper, target string, size int64) (s sample) {
	method := "GET"
	if size <= 0 {
		method = "HEAD"
	}
	req, e := http.NewRequestWithContext(ctx, method, target, nil)
	if e != nil {
		s.reason = "URL"
		return
	}
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Accept-Encoding", "identity")
	if target == webObject && size > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", size-1))
	}
	var first atomic.Int64
	var reused atomic.Bool
	start := time.Now()
	trace := &httptrace.ClientTrace{
		GotConn:              func(c httptrace.GotConnInfo) { reused.Store(c.Reused) },
		GotFirstResponseByte: func() { first.CompareAndSwap(0, max(int64(1), time.Since(start).Nanoseconds())) },
	}
	resp, e := rt.RoundTrip(req.WithContext(httptrace.WithClientTrace(ctx, trace)))
	s.first = float64(first.Load()) / 1e6
	s.reused = reused.Load()
	if e != nil {
		s.reason = "连接/TLS"
		if ctx.Err() != nil {
			s.reason = "超时"
		}
		return
	}
	defer resp.Body.Close()
	if (size == 0 && resp.StatusCode != 204) || (size != 0 && resp.StatusCode != 200 && resp.StatusCode != 206) {
		s.reason = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return
	}
	if size > 0 {
		if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
			s.reason = "HTML"
			return
		}
		// Exclude response headers and time to the first payload byte. Compare
		// four equal byte windows, not individual TCP packets or Read calls.
		var one [1]byte
		count, err := io.ReadFull(resp.Body, one[:])
		s.bytes = int64(count)
		bodyStart := time.Now()
		if size >= 1<<20 && err == nil {
			read, werr := io.CopyN(io.Discard, resp.Body, (512<<10)-s.bytes)
			s.bytes += read
			err = werr
		}
		offset := s.bytes
		steadyStart := time.Now()
		var windows [4]float64
		for i := 0; i < 4 && err == nil; i++ {
			t := time.Now()
			end := offset + (size-offset)*int64(i+1)/4
			var read int64
			read, err = io.CopyN(io.Discard, resp.Body, end-s.bytes)
			s.bytes += read
			windows[i] = float64(time.Since(t))
		}
		if err != nil {
			s.reason = "正文不足"
			if ctx.Err() != nil {
				s.reason = "超时"
			}
			return
		}
		elapsed := time.Since(bodyStart)
		if elapsed >= time.Millisecond {
			s.speed = float64(size-1) / 1048576 / elapsed.Seconds()
			tail := time.Since(steadyStart)
			if offset > 1 && tail >= 10*time.Millisecond {
				s.steady = float64(size-offset) / 1048576 / tail.Seconds()
			}
			if size >= 128*1024 && tail >= 40*time.Millisecond {
				v := variation(windows)
				s.variation = &v
			}
		}
	}
	s.total = math.Max(.01, float64(time.Since(start))/1e6)
	return
}
func variation(v [4]float64) float64 {
	avg := (v[0] + v[1] + v[2] + v[3]) / 4
	if avg <= 0 {
		return 0
	}
	var sum float64
	for _, x := range v {
		sum += (x - avg) * (x - avg)
	}
	return 100 * math.Sqrt(sum/4) / avg
}
func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}
func (n *node) run(o options, r int) {
	defer func() {
		if recover() != nil {
			n.Failure = "协议异常"
		}
	}()
	if n.rt == nil {
		n.rt = transport(n.proxy)
	}
	base := o.ctx
	if base == nil {
		base = context.Background()
	}
	probe := func(size int64) sample {
		ctx, cancel := context.WithTimeout(base, o.limit(r))
		defer cancel()
		return measure(ctx, n.rt, o.endpoint(r), size)
	}
	// The default download host differs from the 204 host. Prime it without
	// consuming test payload. A failed HEAD does not disqualify a valid GET.
	if r == 1 && origin(o.ping) != origin(o.endpoint(1)) {
		probe(-1)
	}
	s := probe(o.size(r))
	if r == 0 && (s.reason == "超时" || s.reason == "连接/TLS") && base.Err() == nil {
		n.Retried = true
		s = probe(0)
	}
	n.Bytes += s.bytes
	if o.dual && r == 2 && base.Err() == nil && s.reason != "HTTP 429" {
		second := probe(o.size(r))
		n.Bytes += second.bytes
		s, n.DownloadSamples, n.RepeatError = combineSamples(s, second)
	}
	n.Failure = s.reason
	if s.reason != "" {
		return
	}
	n.MS[r] = s.total
	n.FirstMS[r] = s.first
	n.Reused[r] = s.reused
	n.BodyMiBs[r] = s.speed
	if r == 0 {
		warm := probe(0)
		switch {
		case warm.reason != "":
			n.WarmFailure = warm.reason
		case !warm.reused:
			n.WarmFailure = "未复用"
		default:
			n.WarmMS = warm.total
		}
	} else if r == 1 {
		n.WebScore = n.gradeWeb()
	} else if r == 2 {
		n.SteadyMiBs = s.steady
		n.VariationPct = s.variation
		n.VideoScore = n.gradeVideo()
		if n.RepeatError != "" {
			n.VideoScore *= .65
		}
	}
	n.Pass = r + 1
	n.Score = n.quality(r)
	if o.dual && r == 2 {
		n.Score = n.gradeCombined()
	}
	if o.dual && r == 1 {
		n.Score = n.WebScore
	}
}
func (n *node) quality(r int) float64 {
	delay := func(ms, scale float64) float64 {
		if ms <= 0 {
			return 0
		}
		return scale / (scale + ms)
	}
	cold := delay(n.MS[0], 1500)
	warm := delay(n.WarmMS, 350)
	if n.WarmMS == 0 {
		warm = .45 * cold
	}
	latency := .2*cold + .8*warm
	if n.Retried {
		latency *= .85
	}
	if r == 0 {
		return 100 * latency
	}
	small := .5*delay(n.FirstMS[1], 500) + .5*delay(n.MS[1], 750)
	if r == 1 {
		return 100 * (.50*latency + .50*small)
	}
	speed := n.downloadSpeed()
	// Very short buffered transfers are not reliable throughput samples.
	if speed == 0 {
		return 100 * (.35*latency + .35*small + .3*delay(n.MS[2], 900))
	}
	bandwidth := speed / (speed + 1)
	stable := .5
	if n.VariationPct != nil {
		stable = 100 / (100 + *n.VariationPct)
	}
	return 100 * (.3*latency + .25*small + .35*bandwidth + .1*stable)
}
func speedText(n node) string {
	if n.downloadSpeed() <= 0 {
		return "–"
	}
	return fmt.Sprintf("%.2f", n.downloadSpeed())
}
func variationText(n node) string {
	if n.VariationPct == nil {
		return "–"
	}
	return fmt.Sprintf("%.0f%%", *n.VariationPct)
}
func downloadTTFB(n node) float64 {
	if n.Pass == 3 {
		return n.FirstMS[2]
	}
	return n.FirstMS[1]
}

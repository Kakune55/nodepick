package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

type sample struct {
	accelerating                bool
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
		if strings.Contains(e.Error(), "dns resolve failed") {
			s.reason = "DNS 失败"
		} else if ctx.Err() != nil {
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
			read, werr := io.CopyN(io.Discard, resp.Body, min(size/2, 1<<20)-s.bytes)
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
				s.accelerating = windows[0] > windows[2] && windows[1] > windows[3] && windows[0]+windows[1] > 1.5*(windows[2]+windows[3])
				if !s.accelerating {
					v := variation(windows)
					s.variation = &v
				}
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
	target := o.endpoint(r)
	limit := o.limit(r)
	probe := func(size int64) sample {
		ctx, cancel := context.WithTimeout(base, limit)
		defer cancel()
		return measure(ctx, n.rt, target, size)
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
	if r == 0 && s.reason == "HTTP 403" && o.pingFallback != "" && base.Err() == nil {
		// Keep all warm samples on the same origin as the successful cold probe.
		target = o.pingFallback
		s = probe(0)
	}
	n.Bytes += s.bytes
	if r == 3 {
		if s.reason != "" || s.speed <= 0 {
			n.RepeatError = s.reason
			if n.RepeatError == "" {
				n.RepeatError = "采样过短"
			}
			if base.Err() == nil {
				n.VideoScore *= .65
				n.Score = n.gradeCombined()
			}
			return
		}
		n.DeepTested = true
		r = 2 // replace the short download metrics, preserving the page sample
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
		if !o.customTimeout {
			limit = time.Second
		}
		var times []float64
		for range 3 {
			warm := probe(0)
			if warm.reason != "" {
				n.WarmFailure = warm.reason
				break
			}
			if !warm.reused {
				n.WarmFailure = "未复用"
				continue
			}
			times = append(times, warm.total)
		}
		if len(times) > 0 {
			// Jitter uses consecutive responses in arrival order, before sorting.
			if len(times) >= 2 {
				var jitter float64
				for i := 1; i < len(times); i++ {
					jitter += math.Abs(times[i] - times[i-1])
				}
				jitter /= float64(len(times) - 1)
				n.JitterMS = &jitter
			}
			sort.Float64s(times)
			n.WarmMS = (times[len(times)/2] + times[(len(times)-1)/2]) / 2
			n.WarmSamples = len(times)
			n.WarmSpread = (times[len(times)-1] - times[0]) / max(1, n.WarmMS)
		}
		n.Score = 100 * n.responsePoints() / 65
	} else if r == 1 {
		n.WebScore = n.gradeWeb()
		n.Score = n.WebScore
	} else if r == 2 {
		n.DownloadSamples++
		n.Accelerating = s.accelerating
		n.SteadyMiBs = s.steady
		n.VariationPct = s.variation
		n.VideoScore = n.gradeVideo()
		n.Score = n.gradeCombined()
	}
	n.Pass = r + 1
}
func speedText(n node) string {
	if n.downloadSpeed() <= 0 {
		return "–"
	}
	return fmt.Sprintf("%.2f", n.downloadSpeed())
}
func variationText(n node) string {
	switch {
	case n.VariationPct != nil:
		return fmt.Sprintf("%.0f%%", *n.VariationPct)
	case n.Accelerating:
		return "↗"
	case n.DownloadSamples > 0:
		return "?"
	default:
		return "–"
	}
}
func downloadTTFB(n node) float64 {
	if n.Pass == 3 {
		return n.FirstMS[2]
	}
	return n.FirstMS[1]
}

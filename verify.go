package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type verification struct {
	id            int
	Bytes         int64
	Seconds, Mbps float64
	Streams       int
	Status        string
}

func (v verification) String() string {
	return fmt.Sprintf("%.1f Mbps · %.2f MiB/s · %.1f MiB · %d/4 路 %s", v.Mbps, v.Mbps/8.388608, float64(v.Bytes)/1048576, v.Streams, v.Status)
}

// Count aggregate payload over one shared clock. Keep startup traffic
// in the data budget, excluding the first second from the speed estimate.
func verify(parent context.Context, n *node, o options) verification {
	const size = 8 << 20
	ctx, cancel := context.WithTimeout(parent, 16*time.Second)
	defer cancel()
	rt := transport(n.proxy)
	defer rt.CloseIdleConnections()
	rt.DisableKeepAlives = true
	target := strings.ReplaceAll(o.download, "{bytes}", fmt.Sprint(size))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first, last time.Time
	var timed int64
	v := verification{id: n.id}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
			if err != nil {
				return
			}
			req.Header.Set("Accept-Encoding", "identity")
			req.Header.Set("Cache-Control", "no-cache")
			resp, err := rt.RoundTrip(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if (resp.StatusCode != 200 && resp.StatusCode != 206) || strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
				mu.Lock()
				v.Status = fmt.Sprintf("HTTP %d", resp.StatusCode)
				mu.Unlock()
				return
			}
			buf := make([]byte, 32<<10)
			for read := 0; read < size; {
				count, e := resp.Body.Read(buf[:min(len(buf), size-read)])
				if count > 0 {
					mu.Lock()
					now := time.Now()
					if first.IsZero() {
						first = now
						time.AfterFunc(8*time.Second, cancel)
					}
					if read == 0 {
						v.Streams++
					}
					read += count
					v.Bytes += int64(count)
					if now.Sub(first) >= time.Second {
						timed += int64(count)
					}
					last = now
					mu.Unlock()
				}
				if e != nil {
					return
				}
			}
		}()
	}
	wg.Wait()
	if parent.Err() != nil {
		v.Status = "已取消"
		return v
	}
	if first.IsZero() {
		if v.Status == "" {
			v.Status = "无有效数据"
		}
		return v
	}
	if ctx.Err() != nil {
		last = time.Now()
	}
	v.Seconds = last.Sub(first).Seconds()
	total := v.Bytes
	if v.Seconds >= 2 {
		total = timed
		v.Seconds--
	}
	if v.Seconds > .01 {
		v.Mbps = float64(total) * 8 / 1e6 / v.Seconds
	}
	return v
}

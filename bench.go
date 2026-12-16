package main

import (
	"context"
	"fmt"
	C "github.com/metacubex/mihomo/constant"
	"io"

	"net/http"

	"os"
	"sort"
	"strings"
	"sync"

	"time"
)

type node struct {
	failedRound                      int
	Accelerating, DeepTested         bool
	WarmSamples                      int
	WarmSpread                       float64
	historyScore                     float64
	lastTest                         int64
	DownloadSamples                  int
	RepeatError                      string
	WebScore, VideoScore, SteadyMiBs float64
	id                               int
	rt                               *http.Transport
	WarmMS                           float64
	JitterMS                         *float64
	WarmFailure                      string
	Retried                          bool
	Reused                           [3]bool
	BodyMiBs                         [3]float64
	VariationPct                     *float64
	FirstMS                          [3]float64
	Name, Kind                       string
	Rate                             float64
	Known                            bool
	Pass                             int
	Failure                          string
	MS                               [3]float64
	Bytes                            int64
	Score                            float64
	proxy                            C.Proxy
}
type options struct {
	allWeb              bool
	budgetMiB           int
	historyPath         string
	noHistory           bool
	deep                int
	dual, customTimeout bool
	custom              bool
	ctx                 context.Context
	notify              func(progress)

	small, large, workers, finalists, shortlist, reserve int
	timeout                                              time.Duration
	ping, pingFallback, download                         string
}

func (o options) size(round int) int64 {
	return int64([4]int{0, o.small, o.large, max(4096, o.large)}[round]) * 1024
}
func (o options) endpoint(round int) string {
	if round == 0 {
		return o.ping
	}
	if round == 1 && (o.dual || o.allWeb) && o.download == defaultDownload && o.small <= 360 {
		return webObject
	}
	return strings.ReplaceAll(o.download, "{bytes}", fmt.Sprint(o.size(round)))
}
func ranked(a []*node, r int) []*node {
	var b []*node
	for _, n := range a {
		if n.Pass >= r+1 {
			b = append(b, n)
		}
	}
	sort.SliceStable(b, func(i, j int) bool { return b[i].Score > b[j].Score })
	return b
}
func choose(a []*node) *node {
	best := a[0]
	for _, n := range a {
		if a[0].Score-n.Score <= 8 && n.Rate < best.Rate {
			best = n
		}
	}
	return best
}
func tournament(a []*node, o options, run func(*node, options, int)) []*node {
	o = o.fit(len(a))
	if o.dual && o.historyPath != "" {
		defer remember(a, o.historyPath)()
	}
	defer func(nodes []*node) {
		for _, n := range nodes {
			if n.rt != nil {
				n.rt.CloseIdleConnections()
				n.rt = nil
			}
		}
	}(a)
	var log io.Writer = os.Stderr
	if o.notify != nil {
		log = io.Discard
	}
	for r := 0; r < 3; r++ {
		if o.ctx != nil && o.ctx.Err() != nil {
			return nil
		}
		k := min(len(a), []int{len(a), o.shortlist, o.finalists}[r])
		if k == 0 {
			return nil
		}
		if r > 0 {
			if o.dual || (o.allWeb && r == 1) {
				a = dualCandidates(a, k, r, o.reserve)
			} else {
				a = shortlist(a, k, min(o.reserve, 3-r))
			}
		}
		w := min(k, []int{o.workers, 3, 1}[r])
		if o.dual && r == 2 {
			w = min(k, 3, o.workers)
		}
		fmt.Fprintf(log, "[%d/%d] %s · %d 个节点 · 并发 %d ", r+1, o.rounds(), []string{"冷/热 204", fmt.Sprintf("%d KiB", o.small), fmt.Sprintf("%d KiB", o.large)}[r], k, w)
		if o.notify != nil {
			ids := make([]int, k)
			for i, n := range a {
				ids[i] = n.id
			}
			o.notify(progress{round: r, ids: ids})
		}
		jobs := make(chan *node)
		var wg sync.WaitGroup
		for range w {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for n := range jobs {
					if o.ctx != nil && o.ctx.Err() != nil {
						continue
					}
					run(n, o, r)
					if o.notify != nil {
						copy := *n
						copy.proxy = nil
						copy.rt = nil
						o.notify(progress{round: r, item: &copy})
					}
				}
			}()
		}
		for _, n := range a {
			jobs <- n
		}
		close(jobs)
		wg.Wait()
		next := ranked(a, r)
		passed := len(next)
		if (o.dual || o.allWeb) && r == 0 {
			// The 204 endpoint is a single site. Give even failed probes a chance
			// to reach the independent small-object host.
			next = append([]*node(nil), a...)
			sort.SliceStable(next, func(i, j int) bool { return next[i].Score > next[j].Score })
		}
		fail := map[string]int{}
		for _, n := range a {
			if n.Failure != "" {
				fail[n.Failure]++
			}
		}
		fmt.Fprintf(log, "→ %d 通过", passed)
		if r == 0 && passed < len(next) {
			fmt.Fprintf(log, "，%d 个冷/热探测失败节点仍参与小样", len(next)-passed)
		}
		if len(fail) > 0 {
			fmt.Fprintf(log, "，失败 %v", fail)
		}
		fmt.Fprintln(log)
		if len(next) == 0 {
			return nil
		}
		a = next
	}
	if o.deepCount(len(a)) > 0 {
		return deepRound(a, o, log, run)
	}
	return a
}

// Keep the fastest node and only replace tail entries when cheap nodes are missing.
func shortlist(a []*node, k, quota int) []*node {
	out := append([]*node(nil), a[:k]...)
	need := min(quota, k-1)
	for _, n := range out {
		if n.Rate < 1 {
			need--
		}
	}
	for i, j := k, k-1; need > 0 && i < len(a); i++ {
		if a[i].Rate >= 1 {
			continue
		}
		for j > 0 && out[j].Rate < 1 {
			j--
		}
		if j <= 0 {
			break
		}
		out[j] = a[i]
		j--
		need--
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

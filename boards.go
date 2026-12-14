package main

import (
	"regexp"
	"sort"
	"strings"
	"time"
)

const defaultDownload = "https://speed.cloudflare.com/__down?bytes={bytes}"
const webObject = "https://www.gstatic.com/webp/gallery/1.png"

func dualPlan(o options) options {
	o.dual = true
	o.shortlist, o.finalists, o.small, o.large = 500, 64, 256, 1024
	return o
}
func (o options) limit(r int) time.Duration {
	if o.dual && r == 2 && !o.customTimeout {
		return 18 * time.Second
	}
	return o.timeout
}
func (n *node) webEligible() bool {
	return n.Pass >= 2 && n.WebScore > 0
}
func (n *node) videoEligible() bool { return n.Pass == 3 && n.VideoScore > 0 }
func (n *node) downloadSpeed() float64 {
	if n.SteadyMiBs > 0 {
		return n.SteadyMiBs
	}
	return n.BodyMiBs[2]
}
func (n *node) gradeWeb() float64 {
	// A page load includes both the response wait and the first small object.
	return .48*n.quality(0) + 27/(1+n.FirstMS[1]/400) + 25/(1+n.MS[1]/900)
}
func (n *node) gradeCombined() float64 {
	if n.WebScore+n.VideoScore == 0 {
		return 0
	}
	return 2 * n.WebScore * n.VideoScore / (n.WebScore + n.VideoScore)
}
func (n *node) gradeVideo() float64 {
	v := n.downloadSpeed()
	if v <= 0 {
		return 0
	}
	stability := .5
	if n.VariationPct != nil {
		stability = 100 / (100 + *n.VariationPct)
	}
	return 80*v/(v+2) + 12*stability + 8/(1+n.FirstMS[2]/750)
}
func boards(nodes []*node) (web, video []*node) {
	for _, n := range nodes {
		if n.webEligible() {
			web = append(web, n)
		}
		if n.videoEligible() {
			video = append(video, n)
		}
	}
	sort.SliceStable(web, func(i, j int) bool { return web[i].WebScore > web[j].WebScore })
	sort.SliceStable(video, func(i, j int) bool { return video[i].VideoScore > video[j].VideoScore })
	return
}
func firstName(a []*node) string {
	if len(a) == 0 {
		return ""
	}
	return a[0].Name
}

var regionFlag = regexp.MustCompile("[🇦-🇿]{2}")

func region(name string) string {
	if f := regionFlag.FindString(name); f != "" {
		return f
	}
	for _, s := range []string{"美国", "台湾", "新加坡", "日本", "香港", "韩国", "英国", "德国", "加拿大", "澳大利亚"} {
		if strings.Contains(name, s) {
			return s
		}
	}
	return ""
}

// Take the best of each named region, or blend short-transfer candidates
// with the web leaders. Both paths keep the leader and respect the cap.
func dualCandidates(a []*node, k, r, reserve int) []*node {
	if k >= len(a) || k < 2 {
		return shortlist(a, k, reserve)
	}
	picked := make(map[*node]bool)
	order := make([]*node, 0, len(a))
	add := func(n *node) {
		if !picked[n] {
			picked[n] = true
			order = append(order, n)
		}
	}
	add(a[0])
	if r == 1 {
		seen := map[string]bool{}
		for _, n := range a {
			loc := region(n.Name)
			if loc != "" && !seen[loc] {
				add(n)
				seen[loc] = true
			}
			if len(order) >= k/2 {
				break
			}
		}
	} else {
		hot := append([]*node(nil), a...)
		sort.SliceStable(hot, func(i, j int) bool {
			x, y := hot[i].WarmMS, hot[j].WarmMS
			return x > 0 && (y <= 0 || x < y)
		})
		// Give the fastest warm probes and distinct regions independent
		// chances before filling the remaining slots by web and throughput.
		if k >= 6 {
			for _, n := range hot {
				if n.WarmMS <= 0 || len(order) >= 1+k/4 {
					break
				}
				add(n)
			}
			seen := map[string]bool{}
			for _, n := range order {
				seen[region(n.Name)] = true
			}
			for _, n := range hot {
				loc := region(n.Name)
				if len(order) >= k/2 {
					break
				}
				if n.WarmMS > 0 && loc != "" && !seen[loc] {
					add(n)
					seen[loc] = true
				}
			}
		}
		fast := append([]*node(nil), a...)
		sort.SliceStable(fast, func(i, j int) bool { return fast[i].BodyMiBs[1] > fast[j].BodyMiBs[1] })
		for i := 0; i < len(fast) && len(order) < k; i++ {
			add(fast[i])
			if len(order) < k {
				add(a[i])
			}
		}
	}
	for _, n := range a {
		add(n)
	}
	return shortlist(order, k, reserve)
}
func (n *node) steadyLabel() string {
	if n.SteadyMiBs > 0 {
		return "后段"
	}
	return "全段"
}

func (o options) budget(count int) int64 {
	runs := int64(1)
	if o.dual {
		runs = 2
	}
	return int64(o.deepCount(count))*(32<<20) + int64(min(count, o.shortlist))*o.size(1) + runs*int64(min(count, o.finalists))*o.size(2)
}

func equalSizeRate(a, b float64) float64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	return 2 * a * b / (a + b)
}

func combineSamples(a, b sample) (sample, int, string) {
	if a.reason != "" && b.reason != "" {
		return a, 0, b.reason
	}
	if a.reason != "" {
		return b, 1, a.reason
	}
	if b.reason != "" {
		return a, 1, b.reason
	}
	a.total = (a.total + b.total) / 2
	a.first = (a.first + b.first) / 2
	a.reused = a.reused && b.reused
	a.speed = equalSizeRate(a.speed, b.speed)
	a.steady = equalSizeRate(a.steady, b.steady)
	if a.variation != nil && b.variation != nil {
		v := (*a.variation + *b.variation) / 2
		a.variation = &v
	} else {
		a.variation = nil
	}
	return a, 2, ""
}

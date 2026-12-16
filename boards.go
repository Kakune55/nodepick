package main

import (
	"math/rand/v2"
	"regexp"
	"sort"
	"strings"
	"time"
)

const defaultDownload = "https://speed.cloudflare.com/__down?bytes={bytes}"
const webObject = "https://www.gstatic.com/webp/gallery/1.png"

func dualPlan(o options) options {
	o.dual = true
	o.shortlist, o.finalists, o.small, o.large = 500, 24, 32, 1024
	return o
}
func (o options) limit(r int) time.Duration {
	if o.customTimeout {
		return o.timeout
	}
	return [...]time.Duration{3 * time.Second, 3 * time.Second, 4 * time.Second, 10 * time.Second}[r]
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

// The same 65 response points drive first-round selection and the web grade.
func (n *node) responsePoints() float64 {
	cold := 0.0
	if n.MS[0] > 0 {
		cold = 10 / (1 + max(0, n.MS[0]-300)/1500)
	}
	if n.Retried {
		cold *= .5
	}
	if n.WarmMS <= 0 {
		return cold
	}
	hot := max(0, n.WarmMS-50) / 220
	stable := 0.0
	if n.JitterMS != nil {
		j := *n.JitterMS / 40
		stable = 20 * float64(n.WarmSamples) / 3 / (1 + j*j)
	}
	return cold + 35/(1+hot*hot) + stable
}

func (n *node) gradeWeb() float64 {
	return n.responsePoints() + 20/(1+n.FirstMS[1]/400) + 15/(1+n.MS[1]/900)
}
func (n *node) gradeCombined() float64 {
	if n.WebScore <= 0 || n.VideoScore <= 0 {
		return 0
	}
	return 1 / (.65/n.WebScore + .35/n.VideoScore)
}
func (n *node) gradeVideo() float64 {
	v := n.downloadSpeed()
	if v <= 0 {
		return 0
	}
	// Missing variation (including a rising transfer) is neutral, not zero jitter.
	stability := .5
	if n.VariationPct != nil {
		spread := *n.VariationPct / 80
		stability = 1 / (1 + spread*spread)
	}
	return 75*v/(v+2) + 17*stability + 8/(1+n.FirstMS[2]/750)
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
		for _, n := range a[:max(1, k/4)] {
			add(n)
		}
		hot := append([]*node(nil), a...)
		sort.SliceStable(hot, func(i, j int) bool {
			x, y := hot[i].WarmMS, hot[j].WarmMS
			return x > 0 && (y <= 0 || x < y)
		})
		limit := len(order) + k/6
		for _, n := range hot {
			if n.WarmMS <= 0 || len(order) >= limit {
				break
			}
			add(n)
		}
		seen := map[string]bool{}
		for _, n := range order {
			seen[region(n.Name)] = true
		}
		limit = len(order) + k/6
		for _, n := range a {
			if len(order) >= limit {
				break
			}
			if loc := region(n.Name); loc != "" && !seen[loc] {
				add(n)
				seen[loc] = true
			}
		}
		sort.SliceStable(hot, func(i, j int) bool { return hot[i].historyScore > hot[j].historyScore })
		limit = len(order) + k/6
		for _, n := range hot {
			if len(order) >= limit || n.historyScore <= 0 {
				break
			}
			add(n)
		}
		// Rotate untested nodes first. A short page load is not a bandwidth test.
		rand.Shuffle(len(hot), func(i, j int) { hot[i], hot[j] = hot[j], hot[i] })
		sort.SliceStable(hot, func(i, j int) bool { return hot[i].lastTest < hot[j].lastTest })
		for _, n := range hot {
			add(n)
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
	o = o.fit(count)
	return int64(o.deepCount(count))*o.size(3) + int64(o.shortlist)*o.size(1) + int64(o.finalists)*o.size(2)
}

func (o options) fit(count int) options {
	if o.allWeb {
		o.shortlist = count
	} else {
		o.shortlist = min(count, o.shortlist)
	}
	o.finalists = min(o.shortlist, o.finalists)
	o.deep = o.deepCount(count)
	if o.budgetMiB == 0 {
		return o
	}
	left := int64(o.budgetMiB) << 20
	// Reserve at least one download, then share the remaining bytes between stages.
	web := min(max(left/4, o.size(1)), max(0, left-o.size(2)))
	if o.allWeb {
		web = max(0, left-o.size(2))
	}
	o.shortlist = min(o.shortlist, int(web/o.size(1)))
	left -= int64(o.shortlist) * o.size(1)
	if left >= int64(o.finalists)*o.size(2)+int64(o.deep)*o.size(3) {
		return o
	}
	o.finalists = min(o.shortlist, o.finalists, int(left/o.size(2)))
	o.deep = min(o.deep, o.finalists/2, int(left/(2*o.size(3))))
	o.finalists = min(o.finalists, int((left-int64(o.deep)*o.size(3))/o.size(2)))
	return o
}

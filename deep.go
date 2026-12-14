package main

import (
	"context"
	"fmt"
	"io"
	"sort"
)

func (o options) deepCount(count int) int {
	if !o.dual {
		return 0
	}
	return min(count, o.finalists, o.deep)
}
func (o options) rounds() int {
	if o.dual && o.deep > 0 {
		return 4
	}
	return 3
}

func deepCandidates(a []*node, k int) []*node {
	bySpeed := append([]*node(nil), a...)
	sort.SliceStable(bySpeed, func(i, j int) bool { return bySpeed[i].downloadSpeed() > bySpeed[j].downloadSpeed() })
	out := []*node{a[0]}
	seen := map[*node]bool{a[0]: true}
	for _, n := range bySpeed {
		if len(out) >= 1+k/3 {
			break
		}
		if !seen[n] && n.Accelerating {
			out = append(out, n)
			seen[n] = true
		}
	}
	for _, n := range bySpeed {
		if len(out) >= k {
			break
		}
		if !seen[n] {
			out = append(out, n)
		}
	}
	return out
}

func deepRound(a []*node, o options, log io.Writer, run func(*node, options, int)) []*node {
	ctx := o.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	finalists := deepCandidates(a, o.deepCount(len(a)))
	fmt.Fprintf(log, "[4/4] 单路深测 · %d 个节点 · 逐个测试\n", len(finalists))
	if o.notify != nil {
		ids := make([]int, len(finalists))
		for i, n := range finalists {
			ids[i] = n.id
		}
		o.notify(progress{round: 3, ids: ids})
	}
	for _, n := range finalists {
		if ctx.Err() != nil {
			break
		}
		run(n, o, 3)
		if o.notify != nil {
			cp := *n
			cp.proxy = nil
			cp.rt = nil
			o.notify(progress{round: 3, item: &cp})
		}
	}
	return ranked(a, 2)
}

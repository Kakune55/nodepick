package main

import (
	"context"
	"fmt"
	"io"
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

func (n *node) applyMulti(v verification) {
	n.Multi = &v
	n.Bytes += v.Bytes
	if v.Mbps <= 0 {
		return
	}
	speed := v.Mbps / 8.388608
	weight := .55 * float64(v.Streams) / 4
	n.VideoScore += (100*speed/(speed+2) - n.VideoScore) * weight
	n.Score = n.gradeCombined()
}

func deepRound(a []*node, o options, log io.Writer) []*node {
	ctx := o.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	finalists := a[:o.deepCount(len(a))]
	fmt.Fprintf(log, "[4/4] 四路复测 · 综合前 %d 名 · 逐个测试\n", len(finalists))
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
		v := verify(ctx, n, o)
		n.applyMulti(v)
		if o.notify != nil {
			cp := *n
			cp.proxy = nil
			cp.rt = nil
			o.notify(progress{round: 3, item: &cp})
		}
	}
	return ranked(a, 2)
}

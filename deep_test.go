package main

import "testing"

func TestMultiRanking(t *testing.T) {
	o := dualPlan(options{deep: 5})
	if o.rounds() != 4 || o.budget(61) != 297*1048576+262144 {
		t.Fatal(o.budget(61))
	}
	a := &node{WebScore: 60, VideoScore: 60, Score: 60, Pass: 3}
	b := &node{WebScore: 60, VideoScore: 55, Pass: 3}
	a.applyMulti(verification{Bytes: 42})
	b.applyMulti(verification{Streams: 4, Mbps: 100})
	if a.Score != 60 || a.Bytes != 42 || ranked([]*node{a, b}, 2)[0] != b || b.WebScore != 60 {
		t.Fatal(a, b)
	}
	o.deep = 0
	if o.rounds() != 3 || o.deepCount(61) != 0 {
		t.Fatal(o)
	}
}

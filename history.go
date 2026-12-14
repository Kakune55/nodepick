package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func (o options) cachePath(data []byte) string {
	dir, err := os.UserCacheDir()
	if err != nil || o.noHistory || !o.dual {
		return ""
	}
	return filepath.Join(dir, "nodepick", fmt.Sprintf("%x.json", sha256.Sum256(data)))
}

type pastResult struct {
	At       int64
	Download float64
}

// History only informs selection. Scores in the results are always from this run.
func remember(nodes []*node, path string) func() {
	data, _ := os.ReadFile(path)
	records := map[string]pastResult{}
	if json.Unmarshal(data, &records) != nil || records == nil {
		records = map[string]pastResult{}
	}
	now := time.Now().Unix()
	const week = 7 * 86400
	for key, r := range records {
		if now-r.At >= week || r.At > now {
			delete(records, key)
		}
	}
	key := func(n *node) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(n.Kind+"\x00"+n.Name))) }
	for _, n := range nodes {
		if r, ok := records[key(n)]; ok {
			n.lastTest = r.At
			n.historyScore = r.Download * (1 - float64(now-r.At)/week)
		}
	}
	return func() {
		changed := false
		for _, n := range nodes {
			if n.videoEligible() {
				records[key(n)] = pastResult{now, n.VideoScore}
				changed = true
			}
		}
		if !changed || os.MkdirAll(filepath.Dir(path), 0700) != nil {
			return
		}
		f, err := os.CreateTemp(filepath.Dir(path), ".run-*")
		if err != nil {
			return
		}
		defer os.Remove(f.Name())
		err = json.NewEncoder(f).Encode(records)
		if f.Close() == nil && err == nil {
			_ = os.Rename(f.Name(), path)
		}
	}
}

package main

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type localProfile struct {
	name, path string
	current    bool
	quota      trafficQuota
}

type trafficQuota struct{ Upload, Download, Total uint64 }

func usableProfile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func vergeProfiles(dir string) []localProfile {
	index := filepath.Join(dir, "profiles.yaml")
	if !usableProfile(index) {
		return nil
	}
	b, err := input(index)
	var manifest struct {
		Current string
		Items   []struct {
			UID, Type, Name, File string
			Extra                 yaml.Node
		}
	}
	if err != nil || yaml.Unmarshal(b, &manifest) != nil {
		return nil
	}
	var out []localProfile
	for _, item := range manifest.Items {
		if item.Type != "remote" && item.Type != "local" {
			continue
		}
		if !filepath.IsLocal(item.File) || filepath.Base(item.File) != item.File {
			continue
		}
		path := filepath.Join(dir, "profiles", item.File)
		if !usableProfile(path) {
			continue
		}
		name := strings.TrimSpace(label(item.Name))
		if name == "" || strings.Contains(name, "://") || strings.Contains(name, "?") {
			name = "订阅 " + label(item.UID)
		}
		p := localProfile{name: name, path: path, current: item.UID != "" && manifest.Current == item.UID}
		if err := item.Extra.Decode(&p.quota); err != nil {
			p.quota = trafficQuota{}
		}
		out = append(out, p)
		if p.current {
			out[0], out[len(out)-1] = p, out[0]
		}
	}
	return out
}

package main

import (
	"context"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const nicTarget = "223.5.5.5"

var pingTime = regexp.MustCompile(`(?i)([=<])\s*([0-9]+(?:\.[0-9]+)?)\s*ms`)

type nicResult struct {
	name, ip, status string
	generation       int
}

func checkNIC(name string, generation int) tea.Cmd {
	return func() tea.Msg {
		r := nicResult{name: name, generation: generation, ip: "–", status: "不可达"}
		if name != "" {
			nic, err := net.InterfaceByName(name)
			if err != nil {
				return r
			}
			addrs, _ := nic.Addrs()
			for _, a := range addrs {
				if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil {
					r.ip = ip.IP.String()
					break
				}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		args := []string{"-n", "-c", "1"}
		if runtime.GOOS == "windows" {
			args = []string{"-4", "-n", "1", "-w", "1000"}
		}
		if name == "" {
			// Ask the OS which source IP it would use without sending a datagram.
			if c, err := net.Dial("udp4", nicTarget+":53"); err == nil {
				r.ip, _, _ = net.SplitHostPort(c.LocalAddr().String())
				c.Close()
			}
		} else if r.ip == "–" {
			r.status = "无 IPv4"
			return r
		} else {
			switch runtime.GOOS {
			case "windows":
				args = append(args, "-S", r.ip)
			case "darwin":
				args = append(args, "-b", name)
			default:
				args = append(args, "-I", name)
			}
		}
		cmd := exec.CommandContext(ctx, "ping", append(args, nicTarget)...)
		cmd.Env = append(cmd.Environ(), "LC_ALL=C")
		out, err := cmd.Output()
		switch {
		case ctx.Err() != nil:
			r.status = "超时"
		case cmd.Err != nil:
			r.status = "无 ping"
		case err == nil:
			if match := pingTime.FindSubmatch(out); match != nil {
				r.status = string(match[2]) + " ms"
				if string(match[1]) == "<" {
					r.status = "<" + r.status
				}
			}
		}
		return r
	}
}

package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Group struct {
	Type, Now string
	All       []string
}
type Groups map[string]Group
type Client struct {
	base, secret string
	http         *http.Client
}

func newClient(base, secret string, tr *http.Transport) *Client {
	return &Client{base, secret, &http.Client{Transport: tr, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *Client) request(ctx context.Context, method, path string, data []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return errors.New("控制器拒绝访问，请检查密钥")
	}
	if res.StatusCode/100 != 2 {
		return errors.New("控制器请求失败")
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out)
	}
	return nil
}

func (c *Client) Groups(ctx context.Context) (Groups, error) {
	var data struct{ Proxies Groups }
	if err := c.request(ctx, "GET", "/proxies", nil, &data); err != nil {
		return nil, err
	}
	if data.Proxies == nil {
		return nil, errors.New("控制器响应无效")
	}
	for name, g := range data.Proxies {
		if g.Type != "Selector" || len(g.All) == 0 {
			delete(data.Proxies, name)
		}
	}
	return data.Proxies, nil
}

func (c *Client) Select(ctx context.Context, group, name string) error {
	path := "/proxies/" + url.PathEscape(group)
	var g Group
	if err := c.request(ctx, "GET", path, nil, &g); err != nil {
		return errors.New("无法读取策略组，请按 g 刷新")
	}
	if g.Type != "Selector" || !slices.Contains(g.All, name) {
		return errors.New("节点不在该手动策略组，请按 g 重新选择")
	}
	if g.Now == name {
		return nil
	}
	body, _ := json.Marshal(map[string]string{"name": name})
	if err := c.request(ctx, "PUT", path, body, nil); err != nil {
		return errors.New("切换未确认，请按 g 刷新")
	}
	g = Group{}
	if err := c.request(ctx, "GET", path, nil, &g); err != nil || g.Now != name {
		return errors.New("未能确认切换结果，请按 g 刷新")
	}
	return nil
}

// Only read endpoints from known local configs, never from subscriptions.
func Discover(ctx context.Context, paths []string) (*Client, Groups, error) {
	if addr := os.Getenv("NODEPICK_CONTROLLER"); addr != "" {
		u, err := url.Parse(addr)
		if err != nil || u.Scheme != "http" || u.User != nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
			return nil, nil, errors.New("NODEPICK_CONTROLLER 需为本机 HTTP 回环地址及端口")
		}
		c := newClient("http://"+u.Host, os.Getenv("NODEPICK_SECRET"), &http.Transport{DisableKeepAlives: true})
		gs, err := c.Groups(ctx)
		if err != nil {
			return nil, nil, errors.New("连接本机 HTTP 控制器失败，请检查地址与密钥")
		}
		return c, gs, nil
	}
	var endpoints []string
	for _, path := range paths {
		var conf struct {
			Pipe   string `yaml:"external-controller-pipe"`
			Socket string `yaml:"external-controller-unix"`
		}
		if b, err := os.ReadFile(path); err == nil && yaml.Unmarshal(b, &conf) == nil {
			if ep := endpoint(conf.Pipe, conf.Socket); ep != "" && !slices.Contains(endpoints, ep) {
				endpoints = append(endpoints, ep)
			}
		}
	}
	if !slices.Contains(endpoints, defaultIPC) {
		endpoints = append(endpoints, defaultIPC)
	}
	for _, ep := range endpoints {
		c := newClient("http://localhost", "", &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dialIPC(ctx, ep) }})
		attempt, cancel := context.WithTimeout(ctx, 900*time.Millisecond)
		gs, err := c.Groups(attempt)
		cancel()
		if err == nil {
			return c, gs, nil
		}
	}
	return nil, nil, errors.New("未连接 Clash · g 重试")
}

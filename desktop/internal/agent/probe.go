package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/clientapi/wire"
)

// Explicit diagnostic only. Do not issue search requests, forward credentials,
// follow redirects or include raw responses in the result.
func (s services) probe() []wire.Item {
	var probes []wire.Item
	for _, v := range s.items()[:3] {
		if v.Title != "" {
			probes = append(probes, wire.Item{ID: v.ID, Title: map[string]string{"browser": "Chromium", "bitmagnet": "Bitmagnet", "searx": "SearXNG"}[v.ID]})
		}
	}
	if len(probes) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var wg sync.WaitGroup
	for i := range probes {
		wg.Go(func() {
			item := &probes[i]
			item.Detail = s.check(ctx, client, item.ID)
			item.Enabled = item.Detail == ""
			if item.Enabled {
				item.Detail = "连接正常"
			}
		})
	}
	wg.Wait()
	return probes
}
func (s services) check(ctx context.Context, client *http.Client, id string) string {
	var body io.Reader
	method, path := "GET", strings.TrimRight(s.Browser, "/")+"/json/version"
	switch id {
	case "bitmagnet":
		method, path = "POST", s.Bitmagnet
		body = strings.NewReader(`{"query":"query LinkRadarHealth { __typename }"}`)
	case "searx":
		path = strings.TrimSuffix(s.Searx, "/search") + "/config"
	}
	req, err := http.NewRequestWithContext(ctx, method, path, body)
	if err != nil {
		return "地址无效"
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "连接超时"
		}
		return "无法连接，请检查地址和证书"
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return res.Status
	}
	var result struct {
		Browser, WebSocketDebuggerURL string
		Data                          struct {
			Name string `json:"__typename"`
		}
		Engines []struct{ Name string }
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result) != nil {
		return "服务响应格式不符"
	}
	switch id {
	case "browser":
		if result.Browser == "" || !strings.HasPrefix(result.WebSocketDebuggerURL, "ws://") {
			return "未检测到浏览器调试接口"
		}
	case "bitmagnet":
		if result.Data.Name == "" {
			return "未检测到 GraphQL 查询接口"
		}
	case "searx":
		found := map[string]bool{}
		for _, engine := range result.Engines {
			found[engine.Name] = true
		}
		for _, name := range strings.Split(s.Engines, ",") {
			if !found[name] {
				return "未找到指定引擎"
			}
		}
	}
	return ""
}

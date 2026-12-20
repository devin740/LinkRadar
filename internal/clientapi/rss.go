package clientapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/sources"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Registration is local to the selected instance. No URL is fetched here.
// The worker applies the standard robots, host, DNS and redirect checks.
func (a *API) addRSS(ctx context.Context, c wire.Command) (out wire.Page, err error) {
	name, raw := strings.TrimSpace(c.Name), strings.TrimSpace(c.Q)
	u, e := (&fetch.Fetcher{}).ValidateURL(raw, nil)
	if e != nil || u.Scheme != "https" || (u.Port() != "" && u.Port() != "443") ||
		u.Fragment != "" || u.RawQuery != "" || len(raw) > 2048 || !strings.Contains(u.Hostname(), ".") ||
		name == "" || utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return out, problem{400, "请填写名称和公开 HTTPS 订阅地址，不含密码、查询参数或片段"}
	}
	u.Host = strings.ToLower(u.Hostname())
	u.ForceQuery = false
	if u.Path == "" {
		u.Path = "/"
	}
	raw = u.String()
	cfg, e := json.Marshal(sources.RSSConfig{FeedURL: raw, Hosts: []string{u.Hostname()}})
	if e != nil {
		return out, e
	}
	out.ID = fmt.Sprintf("rss-%x", sha256.Sum256([]byte(raw)))[:28]
	tag, e := a.Pool.Exec(ctx, `INSERT INTO sources (id,kind,name,base_url,capabilities,config,enabled,interval_seconds,request_interval_ms,page_budget,timeout_seconds,cooldown_seconds)
 SELECT $1,'rss',$2,$3,ARRAY['rss','latest'],$4::jsonb,$5,1800,3000,1,25,1800
 WHERE NOT EXISTS(SELECT FROM sources WHERE kind='rss' AND config->>'feed_url'=$6)
 ON CONFLICT(id) DO NOTHING`, out.ID, name, "https://"+u.Host, cfg, c.Enabled, raw)
	if e != nil {
		return out, e
	}
	if tag.RowsAffected() == 0 {
		return out, problem{409, "订阅地址已存在，请在来源列表中管理"}
	}
	return
}

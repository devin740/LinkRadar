package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/metadata"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var repositoryID = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
var importID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)

// ImportCollectors accepts only declarative site, feed and catalogue adapters.
// Reimport never overwrites an existing configuration, credential or consent.
func ImportCollectors(ctx context.Context, pool *pgxpool.Pool, raw string, enable bool) (int, error) {
	var parsed []src
	for i, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var row src
		if len(parsed) >= 100 || len(line) > 131072 || json.Unmarshal([]byte(line), &row) != nil || !importID.MatchString(row.ID) || row.Name == "" || len(row.Name) > 256 {
			return 0, fmt.Errorf("第 %d 行的采集配置无效", i+1)
		}
		if e := validateCollector(row); e != nil {
			return 0, fmt.Errorf("第 %d 行 %w", i+1, e)
		}
		parsed = append(parsed, row)
	}
	if len(parsed) == 0 {
		return 0, errors.New("请粘贴采集配置")
	}
	count := 0
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, s := range parsed {
			config, _ := json.Marshal(s.Config)
			r, e := tx.Exec(ctx, `INSERT INTO sources(id,kind,name,base_url,capabilities,config,enabled,interval_seconds,backfill_enabled,
    backfill_interval_seconds,request_interval_ms,page_budget,item_budget,timeout_seconds,cooldown_seconds,max_concurrency)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,1) ON CONFLICT(id) DO NOTHING`,
				s.ID, s.Kind, s.Name, s.BaseURL, append([]string{}, s.Caps...), config, enable && s.Enabled,
				max(120, min(s.Interval, 604800)), enable && s.Enabled && s.Backfill, max(120, min(s.BackfillInt, 604800)),
				max(1000, min(s.ReqMS, 60000)), max(1, min(s.Pages, 100)), max(0, min(s.Items, 500)), max(5, min(s.Timeout, 60)), max(60, min(s.Cooldown, 86400)))
			if e != nil {
				return e
			}
			count += int(r.RowsAffected())
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

func validateCollector(row src) error {
	f := &fetch.Fetcher{}
	base, err := f.ValidateURL(row.BaseURL, nil)
	if err != nil || base.Fragment != "" {
		return errors.New("请使用公开 HTTP(S) 网址")
	}
	cfg, ok := row.Config.(map[string]any)
	if !ok {
		return errors.New("无效配置")
	}
	cfg["hosts"] = []string{base.Hostname()}
	for _, key := range []string{"feed_url", "sitemap_url", "child_prefix"} {
		if raw, ok := cfg[key].(string); ok && raw != "" {
			u, e := f.ValidateURL(raw, nil)
			if e != nil || !strings.EqualFold(u.Hostname(), base.Hostname()) {
				return errors.New("订阅与入口必须同站")
			}
		}
	}
	data, _ := json.Marshal(cfg)
	s := sources.Source{ID: row.ID, Kind: row.Kind, BaseURL: row.BaseURL, Config: data}
	switch row.Kind {
	case "site":
		_, err = sources.NewSiteAdapter(s)
	case "sitemap":
		_, err = sources.NewSitemapAdapter(s)
	case "rss":
		_, err = sources.NewRSSAdapter(s)
	case "metadata":
		var feed metadata.Feed
		feed, err = metadata.Find(s.ID)
		if feed.ID == "datacite" || feed.ID == "openalex" {
			ids, _ := cfg["repository_ids"].([]any)
			if len(ids) == 0 || len(ids) > 10000 {
				return errors.New("请指定数据仓库 ID")
			}
			for _, v := range ids {
				if id, ok := v.(string); !ok || len(id) > 128 || !repositoryID.MatchString(id) {
					return errors.New("无效数据仓库 ID")
				}
			}
		}
		if err == nil && feed.Endpoint != "" && feed.Endpoint != s.BaseURL {
			return errors.New("接口地址不匹配")
		}
	default:
		return errors.New("只允许网站、站点地图、订阅和元数据")
	}
	return err
}

package clientapi

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/jackc/pgx/v5"
)

// Device managers may delegate only the default read/search permissions.
// Provisioning a new administrator remains an explicit server-side action.
func (a *API) devices(ctx context.Context, p principal, path, method string, c wire.Command) (out wire.Page, err error) {
	switch {
	case method == "GET" && path == "devices":
		rows, e := a.Pool.Query(ctx, `SELECT id::text,name,created_at::text,permissions,id=$1::uuid,xmin::text FROM client_devices WHERE NOT is_local AND revoked_at IS NULL ORDER BY created_at DESC`, p.id)
		if e != nil {
			return out, e
		}
		defer rows.Close()
		for rows.Next() {
			var v wire.Item
			if err = rows.Scan(&v.ID, &v.Title, &v.Date, &v.Tags, &v.Current, &v.Revision); err != nil {
				return
			}
			out.Items = append(out.Items, v)
		}
		return out, rows.Err()
	case method == "POST" && path == "devices/pair":
		code, e := Issue(ctx, a.Pool, false)
		if e != nil {
			return out, e
		}
		out.Items = []wire.Item{{Code: code}}
	case method == "POST" && path == "devices/"+c.ID+"/revoke" && validID(c.ID):
		tag, e := a.Pool.Exec(ctx, `UPDATE client_devices SET revoked_at=now() WHERE id=$1 AND id<>$2 AND NOT is_local AND revoked_at IS NULL AND xmin::text=$3`, c.ID, p.id, c.Revision)
		if e != nil {
			return out, e
		}
		if tag.RowsAffected() != 1 {
			return out, problem{409, "设备状态已改变，或无法撤销当前设备"}
		}
	default:
		return out, pgx.ErrNoRows
	}
	return
}

// Patch one allow-listed property at a time. Other server settings and secrets
// are never copied to the webview or overwritten by an older client.
func (a *API) preferences(ctx context.Context, path, method string, c wire.Command) (out wire.Page, err error) {
	if path != "preferences" {
		return out, pgx.ErrNoRows
	}
	st := a.Settings.Get(ctx)
	flags := []struct {
		key string
		on  bool
	}{
		{"show_hot_searches", st.ShowHotSearches}, {"reuse_searches", st.ReuseSearches},
		{"hide_adult", st.HideAdult}, {"auto_publish", st.AutoPublish}, {"online_search_enabled", st.OnlineSearchEnabled},
		{"link_check_enabled", st.LinkCheckEnabled}, {"backup_auto", st.BackupAuto},
	}
	limits := []struct {
		key             string
		value, min, max int
	}{
		{"backup_interval_hours", st.BackupIntervalHours, 1, 720}, {"backup_keep", st.BackupKeep, 1, 100},
		{"check_interval_days", st.CheckIntervalDays, 1, 90}, {"check_batch", st.CheckBatch, 5, 100},
		{"search_budget_seconds", st.SearchBudgetSeconds, 20, 300}, {"online_search_per_minute", st.OnlineSearchPerMinute, 1, 60},
		{"retain_jobs_days", st.RetainJobsDays, 1, 90}, {"retain_runs_days", st.RetainRunsDays, 3, 365}, {"retain_events_days", st.RetainEventsDays, 3, 365},
	}
	if method == "GET" {
		for _, flag := range flags {
			out.Items = append(out.Items, wire.Item{ID: flag.key, Enabled: flag.on})
		}
		for _, limit := range limits {
			out.Items = append(out.Items, wire.Item{ID: limit.key, Count: limit.value, Info: strconv.Itoa(limit.min), Detail: strconv.Itoa(limit.max)})
		}
		out.Items = append(out.Items, wire.Item{ID: "proxy_mode", State: st.ProxyMode, Enabled: st.ProxyURL != ""})
		return
	}
	if method != "PUT" {
		return out, pgx.ErrNoRows
	}
	patch := map[string]any{}
	for _, flag := range flags {
		if c.Name == flag.key {
			patch[c.Name] = c.Enabled
		}
	}
	for _, limit := range limits {
		if c.Name == limit.key {
			if n, e := strconv.Atoi(c.Q); e == nil && n >= limit.min && n <= limit.max {
				patch[c.Name] = n
			}
		}
	}
	if c.Name == "proxy_mode" && (c.Q == "off" || c.Q == "all" || c.Q == "fallback") {
		patch[c.Name] = c.Q
		raw := strings.TrimSpace(c.Through)
		if raw != "" {
			if _, e := fetch.ParseProxy(raw); e != nil || len(raw) > 2048 {
				return out, problem{400, "代理地址无效"}
			}
			patch["proxy_url"] = raw
		} else if c.Enabled {
			patch["proxy_url"] = ""
		}
	}
	if len(patch) == 0 {
		return out, problem{400, "设置项或数值无效"}
	}
	data, e := json.Marshal(patch)
	if e != nil {
		return out, e
	}
	tag, e := a.Pool.Exec(ctx, `WITH changed AS (INSERT INTO settings(key,value)
 SELECT 'app',$1::jsonb WHERE $2='0' OR EXISTS(SELECT FROM settings WHERE key='app')
 ON CONFLICT(key) DO UPDATE SET value=settings.value||excluded.value,updated_at=now() WHERE settings.xmin::text=$2 RETURNING key)
 INSERT INTO events(kind,message) SELECT 'settings_changed','桌面端修改设置' FROM changed`, data, c.Revision)
	if e != nil {
		return out, e
	}
	if tag.RowsAffected() != 1 {
		return out, problem{409, "设置已改变，请刷新后重试"}
	}
	a.Settings.Invalidate()
	return
}

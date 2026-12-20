package clientapi

import (
	"context"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/linkcheck"
	"github.com/jackc/pgx/v5"
	"strconv"
	"strings"
)

func (a *API) save(ctx context.Context, p principal, c wire.Command, action string) error {
	var id int64
	if action != "create" {
		v, e := strconv.ParseInt(c.ID, 10, 64)
		if e != nil || v <= 0 {
			return pgx.ErrNoRows
		}
		id = v
	}
	if c.Filter.Engine != "" {
		return problem{400, "请先清除本轮引擎筛选"}
	}
	f := search.Filter{Query: c.Q, Category: expandSection(c.Filter.Category), Tag: c.Filter.Tag, Genre: c.Filter.Genre, Year: c.Filter.Year, Region: c.Filter.Region, Format: c.Filter.Format, Days: c.Filter.Days, OriginSource: c.Filter.Origin, ResourceLanguage: c.Filter.Language, Provider: c.Filter.Provider, Check: c.Filter.Check}
	e := search.Save(ctx, a.Pool, a.Settings.Get(ctx).HideAdult, search.SavedChange{Device: p.id, ID: id, Action: action, Name: strings.TrimSpace(c.Name), Filter: f, Revision: c.Revision, Through: c.Through})
	if errors.Is(e, search.ErrCriteria) {
		return problem{409, e.Error()}
	}
	return e
}
func (a *API) manage(ctx context.Context, path []string, c wire.Command, method string) (out wire.Page, err error) {
	conflict := problem{409, "操作已过期或当前状态不支持，请刷新后重试"}
	switch {
	case method == "PUT" && len(path) == 3 && path[0] == "sources" && path[2] == "settings":
		return a.setDiscovery(ctx, c)
	case method == "POST" && strings.Join(path, "/") == "sources/rss":
		return a.addRSS(ctx, c)
	case method == "POST" && len(path) == 3 && path[0] == "sources" && (path[2] == "incremental" || path[2] == "backfill" || path[2] == "reset"):
		err = pgx.BeginFunc(ctx, a.Pool, func(tx pgx.Tx) error {
			var kind string
			var enabled, backfill bool
			if e := tx.QueryRow(ctx, `SELECT kind,enabled,backfill_enabled OR 'backfill'=ANY(capabilities) FROM sources WHERE id=$1 AND xmin::text=$2 AND kind NOT IN ('native_dht','bitmagnet') FOR UPDATE`, c.ID, c.Revision).Scan(&kind, &enabled, &backfill); e != nil {
				return e
			}
			if path[2] == "reset" {
				_, e := tx.Exec(ctx, `UPDATE sources SET cooldown_until=NULL,consecutive_failures=0,status='idle',next_run_at=now(),updated_at=now() WHERE id=$1`, c.ID)
				return e
			}
			if a.LocalID != "" && a.Settings.Get(ctx).DesktopNetworkPaused {
				return conflict
			}
			if kind == "search" || kind == "peer" || !enabled || (path[2] == "backfill" && !backfill) {
				return conflict
			}
			id, inserted, e := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "discover", Lane: jobs.LaneBackground, Priority: 50, Payload: map[string]string{"source_id": c.ID, "mode": path[2]}, DedupeKey: "discover:" + c.ID + ":" + path[2], MaxAttempts: 2})
			if e == nil && !inserted {
				// A manual request should expedite the pending auto job, not create a duplicate.
				var updated int64
				tag, err := tx.Exec(ctx, "UPDATE jobs SET priority=greatest(priority,50),run_after=now() WHERE id=$1 AND state='queued'", id)
				if err != nil {
					return err
				}
				updated = tag.RowsAffected()
				if updated == 0 {
					out.Status = "running"
				}
			}
			out.ID = fmt.Sprint(id)
			return e
		})
	case method == "PUT" && len(path) == 2 && path[0] == "sources":
		tag, e := a.Pool.Exec(ctx, `UPDATE sources SET enabled=$2,next_run_at=CASE WHEN NOT enabled AND $2 THEN now() ELSE next_run_at END,config=config||'{"admin_set":true}'::jsonb WHERE id=$1 AND xmin::text=$3 AND kind NOT IN ('native_dht','bitmagnet')`, c.ID, c.Enabled, c.Revision)
		if e != nil {
			return out, e
		}
		if tag.RowsAffected() != 1 {
			return out, conflict
		}
	case method == "PUT" && (strings.Join(path, "/") == "collection/state" || (a.LocalID != "" && strings.Join(path, "/") == "collection/network")):
		key := "collection_paused"
		if path[1] == "network" {
			key = "desktop_network_paused"
		}
		tag, e := a.Pool.Exec(ctx, `INSERT INTO settings(key,value) SELECT 'app',jsonb_build_object($3::text,$1::boolean) WHERE $2='0' OR EXISTS(SELECT FROM settings WHERE key='app')
 ON CONFLICT(key) DO UPDATE SET value=settings.value||excluded.value,updated_at=now() WHERE settings.xmin::text=$2`, !c.Enabled, c.Revision, key)
		if e != nil {
			return out, e
		}
		if tag.RowsAffected() != 1 {
			return out, conflict
		}
		a.Settings.Invalidate()
	case method == "POST" && len(path) == 3 && path[0] == "jobs":
		if path[1] == "staged" && path[2] == "retry" {
			return a.retryStaged(ctx, c)
		}
		return out, a.changeJob(ctx, c, path[2])
	case method == "POST" && len(path) == 3 && path[0] == "links" && path[2] == "check":
		id, e := strconv.ParseInt(c.ID, 10, 64)
		if e != nil {
			return out, pgx.ErrNoRows
		}
		st := a.Settings.Get(ctx)
		if !st.LinkCheckEnabled {
			return out, problem{409, "链接检查已关闭"}
		}
		var providers []string
		for k := range linkcheck.Supported {
			providers = append(providers, k)
		}
		err = pgx.BeginFunc(ctx, a.Pool, func(tx pgx.Tx) error {
			tag, e := tx.Exec(ctx, `UPDATE resource_links l SET manual_check_at=now(),check_due_at=now() FROM resources r WHERE r.id=l.resource_id AND r.status='published' AND NOT ($3 AND r.category='adult') AND l.id=$1 AND l.status='active' AND l.provider=ANY($2) AND l.manual_check_at IS NULL`, id, providers, st.HideAdult)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return conflict
			}
			_, _, e = jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "check_links", Lane: jobs.LaneCheck, Priority: 10, DedupeKey: "check_links:manual", MaxAttempts: 2})
			return e
		})
	case method == "POST" && len(path) == 1 && path[0] == "backups":
		id, _, e := jobs.Enqueue(ctx, a.Pool, jobs.Spec{Kind: "backup", Lane: jobs.LaneMaintenance, DedupeKey: "backup:manual", MaxAttempts: 1})
		out.ID = fmt.Sprint(id)
		err = e
	default:
		err = pgx.ErrNoRows
	}
	return
}

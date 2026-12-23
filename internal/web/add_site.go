package web

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/jackc/pgx/v5"
)

func seedRevision(seeds []string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(seeds, "\n"))))
}

func parseSeeds(value string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range strings.Fields(strings.ReplaceAll(value, ",http", "\nhttp")) {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(crawler.Normalize(nil, raw))
		if err != nil || u.Host == "" || u.Port() != "" || !crawler.Crawlable(u) || len(raw) > 2048 || strings.ContainsAny(u.Path, "\\%") {
			return nil, errors.New("请输入有效的公开网站地址")
		}
		if !seen[u.String()] {
			seen[u.String()] = true
			out = append(out, u.String())
		}
	}
	return out, nil
}

var errStaleSeeds = errors.New("网站列表已更改，请刷新后重试")
var errSeedLimit = errors.New("种子网址最多 2000 个")

// Lock the canonical row before appending. A stale bulk editor must never
// overwrite a concurrent quick add. Do not resume paused or disabled jobs.
func (s *Server) saveSeeds(r *http.Request, seeds []string, appendOne bool) (bool, error) {
	ctx := r.Context()
	changed := false
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var prev []string
		if err := tx.QueryRow(ctx, "SELECT config->'seeds' FROM sources WHERE id='webcrawl' FOR UPDATE").Scan(&prev); err != nil {
			return err
		}
		if appendOne {
			for _, v := range prev {
				if v == seeds[0] {
					return nil
				}
			}
			seeds = append(prev, seeds[0])
		} else if r.PostFormValue("revision") != seedRevision(prev) {
			return errStaleSeeds
		}
		if len(seeds) > 2000 {
			return errSeedLimit
		}
		b, err := json.Marshal(seeds)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE sources SET config=CASE WHEN id='webcrawl' THEN jsonb_set(config,'{seeds}',$1::jsonb) ELSE config END,
    next_run_at=now(),updated_at=now() WHERE id IN ('webcrawl','directory')`, string(b))
		changed = err == nil
		return err
	})
	return changed, err
}

func (s *Server) addSite(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.render(w, r, "add_site", "添加网站", nil)
		return
	}
	raw := strings.TrimSpace(r.PostFormValue("url"))
	seeds, err := parseSeeds(raw)
	if err != nil || len(seeds) != 1 || len(strings.Fields(raw)) != 1 {
		rejectFlash(w, r, "/admin/add-site", "请输入有效的公开网站地址")
		return
	}
	added, err := s.saveSeeds(r, seeds, true)
	if err != nil {
		if errors.Is(err, errSeedLimit) {
			rejectFlash(w, r, "/admin/add-site", err.Error())
			return
		}
		s.fail(w, r, err)
		return
	}
	msg := "该网站已在种子列表中"
	if added {
		msg = "已添加网站，已启用的采集任务将在下一轮处理"
		s.event(r.Context(), "collect_settings", "", "管理员添加网站", map[string]string{"by": adminName(r)})
	}
	redirectFlash(w, r, "/admin/add-site", msg)
}

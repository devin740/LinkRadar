package web

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/jackc/pgx/v5"
)

func builtinRevision(resources, directory bool) string {
	return fmt.Sprintf("%t-%t", resources, directory)
}

func seedRevision(seeds []string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(seeds, "\n"))))
}

type invalidSeed int

func (line invalidSeed) Error() string {
	return fmt.Sprintf("第 %d 行的网址无效，请每行填写一个公开网址", line)
}

func parseSeeds(value string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for i, line := range strings.Split(value, "\n") {
		raw := strings.TrimSpace(line)
		if raw == "" {
			continue
		}
		if len(strings.Fields(raw)) != 1 || strings.Contains(raw, ",http") || strings.Count(raw, "://") > 1 {
			return nil, invalidSeed(i + 1)
		}
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(crawler.Normalize(nil, raw))
		if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(u.Host, ",，") || strings.Contains(u.Host, "..") || u.Port() != "" || !crawler.Crawlable(u) || len(raw) > 2048 || strings.ContainsAny(u.Path, "\\%") {
			return nil, invalidSeed(i + 1)
		}
		if !seen[u.String()] {
			seen[u.String()] = true
			out = append(out, u.String())
			if len(out) > crawler.ManagedSeedLimit {
				return nil, errSeedLimit
			}
		}
	}
	return out, nil
}

var errStaleSeeds = errors.New("网站列表已更改，请刷新后重试")
var errSeedLimit = errors.New("种子网址最多 2000 个")

// The receipt follows a submission across the redirect and subsequent polls.
// Only positions in the managed list and their revision travel in the URL.
// Appends leave it valid, while edits must never silently show other hosts.
func seedBatch(all, submitted []string) string {
	selected := make(map[string]bool, len(submitted))
	for _, u := range submitted {
		selected[u] = true
	}
	mask := make([]byte, (len(all)+7)/8)
	var entries []string
	for i, u := range all {
		if selected[u] {
			mask[i/8] |= 1 << (i % 8)
			entries = append(entries, u)
		}
	}
	return base64.RawURLEncoding.EncodeToString(mask) + "." + seedRevision(entries)
}

func batchSeeds(all []string, batch string) ([]string, error) {
	raw, revision, ok := strings.Cut(batch, ".")
	if !ok || len(raw) > base64.RawURLEncoding.EncodedLen((crawler.ManagedSeedLimit+7)/8) {
		return nil, errStaleSeeds
	}
	mask, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, errStaleSeeds
	}
	var entries []string
	for i, u := range all {
		if i/8 < len(mask) && mask[i/8]&(1<<(i%8)) != 0 {
			entries = append(entries, u)
		}
	}
	if len(entries) == 0 || revision != seedRevision(entries) {
		return nil, errStaleSeeds
	}
	return entries, nil
}

func (s *Server) saveSeeds(r *http.Request, seeds []string, appendOnly bool) (int, error) {
	n, _, err := s.saveSeedBatch(r, seeds, appendOnly)
	return n, err
}

// Lock the canonical row before appending. A stale bulk editor must never
// overwrite a concurrent quick add. Do not resume paused or disabled jobs.
func (s *Server) saveSeedBatch(r *http.Request, seeds []string, appendOnly bool) (int, string, error) {
	ctx := r.Context()
	added := 0
	var batch string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var prev []string
		if err := tx.QueryRow(ctx, "SELECT config->'seeds' FROM sources WHERE id='webcrawl' FOR UPDATE").Scan(&prev); err != nil {
			return err
		}
		before := slices.Clone(prev)
		if appendOnly {
			seen := make(map[string]bool, len(prev))
			for _, u := range prev {
				seen[u] = true
			}
			for _, u := range seeds {
				if !seen[u] {
					prev = append(prev, u)
					seen[u] = true
					added++
				}
			}
			if added == 0 {
				batch = seedBatch(prev, seeds)
				return nil
			}
			batch = seedBatch(prev, prev[len(before):])
			seeds = prev
		} else if r.PostFormValue("revision") != seedRevision(prev) {
			return errStaleSeeds
		}
		if revision := r.PostFormValue("builtin_revision"); !appendOnly && revision != "" {
			var resources, directory bool
			if err := tx.QueryRow(ctx, "SELECT coalesce((config->>'no_builtin_seeds')::bool,false) FROM sources WHERE id='webcrawl'").Scan(&resources); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, "SELECT coalesce((config->>'no_builtin_seeds')::bool,false) FROM sources WHERE id='directory' FOR UPDATE").Scan(&directory); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if revision != builtinRevision(resources, directory) {
				return errStaleSeeds
			}
			mode := r.PostFormValue("builtin_mode")
			if mode != "keep" {
				if mode != "on" && mode != "off" && (mode != "" || resources != directory) {
					return errStaleSeeds
				}
				if _, err := tx.Exec(ctx, "UPDATE sources SET config=jsonb_set(config,'{no_builtin_seeds}',to_jsonb($1::boolean)),next_run_at=now(),updated_at=now() WHERE id IN ('webcrawl','directory') AND coalesce((config->>'no_builtin_seeds')::bool,false)<>$1", mode != "on"); err != nil {
					return err
				}
			}
		}
		if !appendOnly && slices.Equal(prev, seeds) {
			return nil
		}
		if len(seeds) > crawler.ManagedSeedLimit {
			return errSeedLimit
		}
		existing := make(map[string]bool, len(before))
		for _, raw := range before {
			existing[raw] = true
		}
		var fresh []string
		for _, raw := range seeds {
			if !existing[raw] {
				fresh = append(fresh, raw)
			}
		}
		var cfg, dir crawler.Config
		if err := tx.QueryRow(ctx, `SELECT config,coalesce((SELECT config FROM sources WHERE id='directory'),'{}'::jsonb) FROM sources WHERE id='webcrawl'`).Scan(&cfg, &dir); err != nil {
			return err
		}
		if err := crawler.RegisterSeeds(ctx, tx, fresh, cfg, dir); err != nil {
			return err
		}
		b, err := json.Marshal(seeds)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE sources SET config=CASE WHEN id='webcrawl' THEN jsonb_set(config,'{seeds}',$1::jsonb) ELSE config END,
    next_run_at=now(),updated_at=now() WHERE id IN ('webcrawl','directory')`, string(b))

		return err
	})
	return added, batch, err
}

type addSiteData struct {
	Raw, Error string
	Seeds      *seedPanel
}

func (s *Server) addSite(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		data := addSiteData{}
		if r.URL.Query().Get("batch") != "" {
			panel := s.seedProgress(r, true)
			data.Seeds = &panel
		}
		s.render(w, r, "add_site", "添加网站", data)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", 400)
		return
	}
	raw := r.PostFormValue("url")
	lang, _ := s.uiLanguage(r)
	showError := func(msg string) {
		s.render(w, r, "add_site", "添加网站", addSiteData{Raw: raw, Error: msg})
	}
	seeds, err := parseSeeds(raw)
	if err != nil || len(seeds) == 0 {
		if line, ok := err.(invalidSeed); ok {
			showError(i18n.Tf(lang, "第 %d 行的网址无效，请每行填写一个公开网址", line))
		} else if err != nil {
			showError(i18n.T(lang, err.Error()))
		} else {
			showError(i18n.T(lang, "请输入有效的公开网站地址"))
		}
		return
	}
	added, batch, err := s.saveSeedBatch(r, seeds, true)
	if err != nil {
		if errors.Is(err, errSeedLimit) {
			showError(i18n.T(lang, err.Error()))
			return
		}
		s.fail(w, r, err)
		return
	}
	total := len(strings.Fields(raw))
	msg := i18n.Tf(lang, "已添加 %d 个网址，跳过 %d 个重复项", added, total-added)
	if added > 0 {
		s.event(r.Context(), "collect_settings", "", "管理员添加网站", map[string]any{"by": adminName(r), "count": added})
	}
	redirectFlash(w, r, "/admin/add-site?batch="+url.QueryEscape(batch), msg)
}

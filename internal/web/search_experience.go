package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/app/store"
	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// Only the result refinement form carries these fields. The header and a new
// search always start from an unrestricted query, including on code/site pages.
var refinements = []struct{ key, label string }{
	{"cat", "分类"}, {"resource_lang", "资源语言"}, {"provider", "平台"}, {"check", "链接状态"},
	{"days", "时间"}, {"tag", "标签"}, {"level", "学段"}, {"genre", "题材"}, {"region", "地区"},
	{"year", "年份"}, {"fmt", "格式"}, {"origin", "来源"},
}

func hasRefinements(q url.Values) bool {
	for _, k := range refinements {
		if v := q.Get(k.key); v != "" && !(k.key == "resource_lang" && v == "all") {
			return true
		}
	}
	return false
}

type appliedFilter struct{ Key, Value, Label, Display string }

func (s *Server) appliedFilters(r *http.Request) []appliedFilter {
	q := r.URL.Query()
	lang, _ := s.uiLanguage(r)
	tr := func(v string) string { return i18n.T(lang, v) }
	var active []appliedFilter
	for _, k := range refinements {
		v := q.Get(k.key)
		if v == "" || k.key == "resource_lang" && v == "all" {
			continue
		}
		display := v
		switch k.key {
		case "cat":
			var name string
			if s.Pool.QueryRow(r.Context(), "SELECT name FROM categories WHERE slug=$1", v).Scan(&name) == nil {
				display = tr(name)
			}
		case "provider":
			if n := linkid.ProviderNames[v]; n != "" {
				display = tr(n)
			}
		case "check":
			if n := checkLabel(v); n != "" {
				display = tr(n)
			}
		case "days":
			if n := map[string]string{"1": "24 小时内", "7": "7 天内", "30": "30 天内"}[v]; n != "" {
				display = tr(n)
			}
		case "resource_lang":
			for _, l := range localizedLanguages(lang) {
				if v == l.Code {
					display = l.Name
				}
			}
			if v == "und" {
				display = tr("未知")
			}
		case "origin":
			display = strings.TrimPrefix(v, "web:")
		}
		active = append(active, appliedFilter{k.key, v, tr(k.label), display})
	}
	return active
}

func (s *Server) canSearchOnline(ctx context.Context, enabled bool) bool {
	if !enabled {
		return false
	}
	var ready bool
	return s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM enabled_search_sources WHERE cooldown_until IS NULL OR cooldown_until<=now())`).Scan(&ready) == nil && ready
}

func (s *Server) searchError(w http.ResponseWriter, r *http.Request, code int, msg, q string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(code)
	s.render(w, r, "search_error", "资源搜索", map[string]any{"Message": msg, "Keyword": q, "Configure": code == 503})
}

// Keep task and version tokens for a filter reset; never start another online task.
func (s *Server) decorateResults(ctx context.Context, r *http.Request, data map[string]any, l *Listing, f Filter, o searchView, merged bool) {
	q := r.URL.Query()
	applied := s.appliedFilters(r)
	data["Active"] = applied
	clean := r.URL.Query()
	for _, k := range refinements {
		clean.Del(k.key)
	}
	clean.Del("page")
	clean.Del("ref_page")
	data["Clear"] = "/search?" + clean.Encode()
	data["Searching"] = f.Query != "" && o.Scope != "prefill"
	if l == nil {
		return
	}
	if l.Total == 0 && len(applied) > 0 && !(o.Status == "queued" || o.Status == "running") {
		reset := Filter{Public: true, Query: f.Query, Language: f.Language, NativeDHT: f.NativeDHT, TaskID: f.TaskID, Version: f.Version, PerPage: 1}
		if merged {
			reset.HybridTask, reset.TaskID, reset.Before = f.TaskID, "", o.Created
		}
		// Secondary counts must not turn an empty page into a timeout.
		budget, cancel := context.WithTimeout(ctx, 650*time.Millisecond)
		defer cancel()
		if all, err := s.list(budget, reset); err == nil && !all.Capped {
			data["Broader"] = all.Total
		}
	}
	if s.Cfg.DemoMode || f.NativeDHT || !safeKeyword(f.Query) || classify.TitleRating(f.Query) != "" || localOnly(f.Query) || q.Get("scope") == "online" || o.Scope == "online" && !merged {
		return
	}
	data["Explore"] = true
	data["Apps"] = store.Browse(s.availableApps(ctx), s.displayLanguage(r), "", "", f.Query, 1, 3)
}

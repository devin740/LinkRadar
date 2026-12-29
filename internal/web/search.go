package web

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func searchSession(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie("lr-search")
	if err != nil || len(c.Value) != 64 {
		c = &http.Cookie{Name: "lr-search", Value: randomHex(32), HttpOnly: true, Path: "/", SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil}
		http.SetCookie(w, c)
		r.AddCookie(c)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Value)))
}

func (s *Server) searchOwner(w http.ResponseWriter, r *http.Request) string {
	owner := searchSession(w, r)
	if _, err := r.Cookie(sessionCookie); err == nil {
		if a := s.currentAdmin(r); a != nil {
			return hashToken(owner + ":" + a.CSRF)
		}
	}
	return owner
}

var safeKeyword = search.SafeKeyword

type searchView struct {
	Catalog    *search.LocalMatches  `json:"catalog,omitempty"`
	Hybrid     bool                  `json:"-"`
	Indexed    *indexHits            `json:"indexed,omitempty"`
	Preference string                `json:"preference,omitempty"`
	Language   string                `json:"language,omitempty"`
	References []netsearch.Reference `json:"references,omitempty"`
	TaskID     string                `json:"task_id,omitempty"`
	Status     string                `json:"status"`
	Keyword    string                `json:"keyword"`
	Scope      string                `json:"scope"`
	Reason     string                `json:"reason_code"`
	Version    int64                 `json:"result_version"`
	Latest     int64                 `json:"latest_version"`
	Found      int                   `json:"found"`
	Total      int                   `json:"visible_total"`
	Items      int                   `json:"items_on_page"`
	New        int                   `json:"new_links"`
	Progress   json.RawMessage       `json:"progress"`
	Error      string                `json:"error,omitempty"`
	Created    time.Time             `json:"created_at"`
	Updated    time.Time             `json:"updated_at"`
	Finished   *time.Time            `json:"finished_at,omitempty"`
	Results    []map[string]any      `json:"results"`
	Page       int                   `json:"page"`
	Pages      int                   `json:"pages"`
	Note       string                `json:"message"`
	Sources    string                `json:"sources"`
	Recovered  bool                  `json:"recovered"`
	Until      int64                 `json:"-"`
}
type localView struct {
	Q, Scope, Language, Preference string
	Until                          int64
}

func (s *Server) box(ctx context.Context, owner string) (cipher.AEAD, error) {
	var secret string
	if err := s.Pool.QueryRow(ctx, "SELECT key FROM search_key").Scan(&secret); err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(secret + owner))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func (s *Server) localRedirect(w http.ResponseWriter, r *http.Request, owner, q, scope, language, preference string, v url.Values) {
	box, err := s.box(r.Context(), owner)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data, _ := json.Marshal(localView{q, scope, language, preference, time.Now().Add(30 * time.Minute).Unix()})
	v.Set("view", base64.RawURLEncoding.EncodeToString(box.Seal(nil, nil, data, nil)))
	if r.URL.Path == "/search" {
		http.Redirect(w, r, "/search?"+v.Encode(), 303)
		return
	}
	writeJSON(w, 200, map[string]string{"scope": scope, "url": "/search?" + v.Encode()})
}

func (s *Server) handleOnlineSearchCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	fail := func(code int, msg string) {
		if code == 429 {
			w.Header().Set("Retry-After", "60")
		}
		if r.URL.Path == "/search" {
			q := r.PostForm.Get("q")
			if !safeKeyword(q) {
				q = ""
			}
			s.searchError(w, r, code, msg, q)
		} else {
			writeJSON(w, code, map[string]string{"error": msg})
		}
	}
	if !sameOrigin(r) {
		fail(403, "跨站请求被拒绝")
		return
	}
	owner := s.searchOwner(w, r)
	var b struct {
		Scope    string `json:"scope"`
		Language string `json:"language"`
		Category string `json:"category"`
		Platform string `json:"platform"`
		Q        string `json:"q"`
		ID       string `json:"request_id"`
	}
	v := url.Values{}
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			fail(400, "无效请求")
			return
		}
	} else {
		b.Scope = r.PostFormValue("scope")
		if r.URL.Path == "/search" && b.Scope == "round" {
			b.Scope = "online"
			v.Set("scope", "online")
		}
		b.Language = r.PostFormValue("language")
		b.Category = r.PostFormValue("category")
		b.Platform = r.PostFormValue("platform")
		b.Q = r.PostFormValue("q")
		if base := strings.TrimSpace(r.PostFormValue("within")); base != "" && safeKeyword(base) && b.Scope == "library" {
			b.Q = base + " " + b.Q
		}
		b.ID = r.PostFormValue("request_id")
		for _, k := range []string{"cat", "provider", "check", "days", "sort", "genre", "region", "year", "tag", "fmt", "resource_lang", "per_page", "level", "origin"} {
			if val := r.PostFormValue(k); val != "" {
				v.Set(k, val)
			}
		}
	}
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	form := r.URL.Path == "/search"
	st := s.st(ctx)
	scope := b.Scope
	if scope == "" && r.URL.Path == "/api/search/online" {
		scope = "online"
	}
	if s.Cfg.DemoMode || scope == "" {
		scope = "library"
	}
	if form && scope == "online" && v.Get("scope") == "" && st.HybridDefault {
		scope = "hybrid"
	}
	if b.Language == "auto" {
		b.Language = ""
	}
	ui := s.displayLanguage(r)
	result, p := search.Submit(ctx, s.Pool, st, owner, s.clientIP(r), search.Intent{AllowFallback: form, ID: b.ID, Q: b.Q, Scope: scope, UI: ui, Language: b.Language, Category: b.Category, Platform: b.Platform})
	if p != nil {
		fail(p.Code, p.Message)
		return
	}

	if result.Scope != "online" {
		s.localRedirect(w, r, owner, strings.Join(strings.Fields(b.Q), " "), result.Scope, result.Language, result.Preference, v)
		return
	}
	if r.URL.Path == "/search" {
		v.Set("task", result.ID)
		if scope != "hybrid" {
			v.Set("scope", "online")
		}
		http.Redirect(w, r, "/search?"+v.Encode(), 303)
		return
	}
	writeJSON(w, 202, map[string]string{"task_id": result.ID, "status": result.Status, "request_id": b.ID})
}
func (s *Server) handleSearchTask(w http.ResponseWriter, r *http.Request) { s.handleSearch(w, r) }

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	st := s.st(ctx)
	v := r.URL.Query()
	f := filterFromQuery(v)
	f.ResourceLanguage = categoryLanguage(v.Get("resource_lang"))
	f.OriginSource = v.Get("origin")
	api := r.PathValue("id") != ""
	f.Language = s.displayLanguage(r)
	if f.Query == "" && f.Sort == "" && !v.Has("task") && !v.Has("view") && !api {
		f.Sort = "new"
	}
	f.Public = true
	f.PerPage = pageSize(r, st.PageSize)
	partial := r.Header.Get("X-LR-Partial") == "1"
	owner := s.searchOwner(w, r)
	o := searchView{Scope: "catalog", TaskID: v.Get("task"), Results: []map[string]any{}}
	if api && v.Get("per_page") == "2" {
		f.PerPage = 2
	}
	if api {
		o.TaskID = r.PathValue("id")
		if v.Get("per_page") == "" {
			f.PerPage = 100
		}
	}
	deny := func(code int) {
		if !api && !partial {
			message := "无法读取该搜索，请重新提交"
			if code == 429 {
				message = "搜索过于频繁，请稍后再试。"
			}
			if code == 410 || code == 404 {
				message = "该搜索已失效，请重新搜索"
			}
			s.searchError(w, r, code, message, f.Query)
			return
		}
		writeJSON(w, code, map[string]string{"error": "无法读取该搜索，请重新提交"})
	}
	if o.TaskID != "" {
		if _, e := uuid.Parse(o.TaskID); e != nil {
			deny(404)
			return
		}
		var expired bool
		err := s.Pool.QueryRow(ctx, `SELECT keyword,status,scope,reason_code,result_version,new_links,progress,error,created_at,updated_at,finished_at,expires_at<=now(),coalesce(intent->>'language',''),coalesce(intent->>'preference',''), hybrid FROM search_tasks WHERE id=$1 AND principal=$2`, o.TaskID, owner).Scan(&o.Keyword, &o.Status, &o.Scope, &o.Reason, &o.Latest, &o.New, &o.Progress, &o.Error, &o.Created, &o.Updated, &o.Finished, &expired, &o.Language, &o.Preference, &o.Hybrid)
		if errors.Is(err, pgx.ErrNoRows) {
			deny(404)
			return
		}
		if err != nil {
			deny(503)
			return
		}
		if expired {
			deny(410)
			return
		}
		f.Query = o.Keyword
		// Respect an explicit preference. Otherwise a Latin query from a
		// Chinese interface should also rank matching English editions highly.
		if o.Language != "" {
			f.Language = o.Language
		}
		if o.Preference != "" && o.Preference != "auto" {
			f.Language = o.Preference
		}
		if o.Scope == "online" {
			f.TaskID = o.TaskID
			f.Version = o.Latest
			if ver, e := strconv.ParseInt(v.Get("v"), 10, 64); e == nil && ver >= 0 && ver <= o.Latest && (f.Page > 1 || v.Get("fixed") == "1") {
				f.Version = ver
			}
			o.Version = f.Version
			if f.Page > 1 {
				v.Set("fixed", "1")
			}
			v.Set("v", strconv.FormatInt(f.Version, 10))
		} else {
			v.Del("v")
		}
	} else if token := v.Get("view"); token != "" {
		box, e := s.box(ctx, owner)
		if e != nil {
			deny(503)
			return
		}
		data, _ := base64.RawURLEncoding.DecodeString(token)
		data, e = box.Open(nil, nil, data, nil)
		var local localView
		if e != nil || json.Unmarshal(data, &local) != nil || local.Until < time.Now().Unix() {
			deny(410)
			return
		}
		f.Query = local.Q
		if local.Q != "" {
			f.Language = netsearch.NewPlan(local.Q, f.Language, "", "", "").Language
		}
		o.Scope = local.Scope
		f.NativeDHT = local.Scope == "dht"
		if local.Scope == "offline" {
			o.Language, o.Preference = local.Language, local.Preference
			if local.Preference != "" && local.Preference != "auto" {
				f.Language = local.Preference
			}
		}
	} else if f.Query != "" {
		if _, ok := linkQuery(f.Query); ok {
			o.Scope = "exact"
		} else {
			o.Scope = "prefill"
			o.Note = "请点击搜索以获取本轮结果"
		}
	}
	if f.Query != "" && f.Sort == "language" {
		f.Sort = "relevance"
		v.Del("sort")
	}
	if o.Scope == "offline" {
		if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM search_exits WHERE state='online' AND checked>now()-interval '15 seconds')`).Scan(&o.Recovered); err != nil {
			deny(503)
			return
		}
	}
	if !validSavedOrigin(v.Get("origin")) || !validSavedLevel(v.Get("level")) {
		deny(400)
		return
	}
	if partial && !api && o.TaskID == "" && o.Scope != "offline" {
		deny(400)
		return
	}
	if (partial || api) && !s.allow(ctx, "round:"+s.clientIP(r), 360, time.Minute) {
		w.Header().Set("Retry-After", "5")
		deny(429)
		return
	}
	if !partial && !api && !s.allow(ctx, "local:"+s.clientIP(r), st.LocalSearchPerMinute, time.Minute) {
		w.Header().Set("Retry-After", "60")
		deny(429)
		return
	}
	if o.Scope != "prefill" && (o.Scope != "exact" || v.Has("view")) {
		v.Del("q")
		r.URL.RawQuery = v.Encode()
	}
	// Polls without new evidence do not need to rank or render the same page again.
	if partial && !api && o.TaskID != "" && (o.Status == "queued" || o.Status == "running") && r.Header.Get("X-LR-Version") == strconv.FormatInt(o.Version, 10) && r.Header.Get("X-LR-Status") == o.Status {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var l *Listing
	var err error
	// Explicit hybrid searches and legacy mix links include historical evidence.
	merged := v.Get("scope") != "online" && (o.Hybrid || (!api && o.Scope == "online" && v.Get("mix") == "1"))
	if o.Scope != "prefill" {
		view := f
		view.WithFacets = !api && f.TaskID == "" && (f.Query != "" || hasRefinements(v))
		view.Group = !api && !merged && !f.NativeDHT && o.Scope != "exact" && (f.Query != "" || f.TaskID != "")
		if merged {
			if o.Hybrid {
				o.Scope = "hybrid"
			}
			view.WithFacets = !api
			view.HybridTask, view.TaskID, view.Before = f.TaskID, "", o.Created
		}
		l, err = s.list(ctx, view)
		if err != nil {
			deny(503)
			return
		}
		o.Found = l.Total
		o.Total = l.Total
		o.Items = len(l.Cards)
		o.Page = l.Page
		o.Pages = l.Pages
		for _, c := range l.Cards {
			names := []string{}
			for _, p := range c.Providers {
				names = append(names, funcs["provider"].(func(string) string)(p))
			}
			o.Results = append(o.Results, map[string]any{"id": c.ID, "origin": c.Origin, "native_verified": c.NativeVerified, "observed": c.Observed, "title": c.Title, "cross_language": c.CrossLanguage, "source_host": c.SourceHost, "page_language": c.PageLanguage, "title_language": c.TitleLanguage, "category": c.CategoryName, "providers": names, "check": checkSummary(c), "first_seen": ago(c.FirstSeen)})
		}
	}
	refs, refErr := search.References(ctx, s.Pool, st, f, o.Scope)
	if refErr != nil {
		deny(503)
		return
	}
	o.References = refs
	// Search the durable index once, independently of live evidence.
	// Keep the default task API and pinned views strictly round-scoped.
	if !partial && (api || v.Get("scope") != "online") && (!api || v.Get("index") == "1" || o.Scope == "hybrid") && v.Get("fixed") != "1" &&
		(o.Scope == "hybrid" || strings.HasPrefix(o.Scope, "local_") || o.Scope == "online" || o.Scope == "offline" || o.Scope == "library") {
		refPage := min(100000, max(1, atoiDefault(v.Get("ref_page"), 1)))
		o.Indexed = s.indexed(ctx, f, o.Created, refPage, st.HideAdult, st.AutoPublish, api && o.Scope == "online" && !o.Hybrid && v.Get("scope") != "online")
	}
	if !api && (len(o.References) > 0 || o.Indexed != nil) {
		plan := netsearch.NewPlan(f.Query, o.Language, o.Preference, f.Category, f.Provider)
		refs := o.References[:0]
		for _, ref := range o.References {
			if f.Page <= 1 && f.Category == "" && f.Provider == "" && f.Check == "" && plan.MatchesTitle(ref.Title) {
				refs = append(refs, ref)
			}
		}
		o.References = refs
		if o.Indexed != nil {
			matches := o.Indexed.References[:0]
			for _, ref := range o.Indexed.References {
				if plan.MatchesTitle(ref.Title) {
					matches = append(matches, ref)
				}
			}
			o.Indexed.References = matches
		}
	}
	if !partial && (o.Scope == "library" || o.Scope == "offline" || strings.HasPrefix(o.Scope, "local_")) && v.Get("fixed") != "1" && v.Get("ref_page") == "" {
		o.Catalog = search.LocalCatalog(ctx, s.Pool, f, st.HideAdult)
	}
	o.describe()
	if s.Cfg.DemoMode {
		o.Note = "模拟搜索，仅使用本地样本。"
	}
	if o.Scope == "hybrid" && o.Status == "completed" && o.Latest == 0 {
		o.Note = "在线来源未找到匹配结果"
	}
	if api {
		writeJSON(w, 200, o)
		return
	}
	data := map[string]any{"HybridDefault": st.HybridDefault, "Listing": l, "Filter": f, "Online": o, "OnlineSearch": s.canSearchOnline(ctx, st.OnlineSearchEnabled)}
	data["CanSave"] = l != nil && canSaveSearch(f)
	s.decorateResults(ctx, r, data, l, f, o, merged)

	{
		data["CanMix"] = o.Hybrid || (o.Scope == "online" && v.Get("mix") == "1")
		if merged && l != nil && f.TaskID != "" {
			strict, e := s.list(ctx, f)
			if e != nil {
				deny(503)
				return
			}
			data["Merged"], data["LiveCount"], data["HistoricCount"] = true, strict.Total, max(0, l.Total-strict.Total)

			data["Categories"], data["Providers"] = l.Categories, l.Providers
		} else if f.TaskID == "" && l != nil && (f.Query != "" || hasRefinements(v)) {
			data["Categories"], data["Providers"] = l.Categories, l.Providers
		} else if f.TaskID == "" {
			data["Categories"], _ = s.publicCategories(ctx)
			data["Providers"] = s.providers(ctx)
		} else {
			cats, providers, e := s.taskFacets(ctx, f)
			if e != nil {
				deny(503)
				return
			}
			data["Categories"] = cats
			data["Providers"] = providers
		}
	}
	s.render(w, r, "search", "资源搜索", data)
}
func (o *searchView) describe() {
	// Engine reports and raw errors are operator diagnostics, not public API data.
	progress := o.Progress
	o.Error, o.Progress = "", nil
	switch o.Scope {
	case "local_disabled":
		o.Note = "在线搜索未启用"
		return
	case "local_empty":
		o.Note = "没有可用来源，请检查来源设置"
		return
	case "local_limited":
		o.Note = "搜索过于频繁，请稍后再试。"
		return
	case "library":
		o.Note = "本机收录库"
		return
	case "dht":
		o.Note = "本机 DHT 索引"
		return
	case "offline":
		o.Note = "网络已断开，当前显示本地已收录资源"
		o.New = 0
		return
	case "exact":
		o.Note = "精确标识 · 本地收录"
		return
	case "online", "hybrid":
	default:
		return
	}
	var p struct {
		Engines []string          `json:"engines"`
		Reports []json.RawMessage `json:"reports"`
	}
	_ = json.Unmarshal(progress, &p)
	done, total := len(p.Reports), len(p.Engines)
	o.Sources = fmt.Sprintf("%d/%d", done, total)
	o.Progress, _ = json.Marshal(map[string]int{"completed": done, "total": total})
	switch o.Status {
	case "queued":
		o.Note = "等待搜索服务"
		if time.Since(o.Created) > 15*time.Second {
			o.Note = "等待超时，请检查 Worker 是否运行"
		}
	case "running":
		o.Note = "正在查询在线来源…"
	case "completed":
		o.Note = "本轮在线搜索完成"
		if o.Total == 0 {
			o.Note = "当前筛选下没有结果"
			if o.Latest == 0 {
				o.Note = "在线来源未找到匹配结果"
				if total == 1 && done == 1 && p.Engines[0] == "origin" {
					var report netsearch.EngineReport
					if json.Unmarshal(p.Reports[0], &report) == nil && report.Engine == "origin" && report.Requests == 0 && report.Error == "" {
						o.Note = "本机索引尚无匹配的公开页面，本轮未发出请求。"
					}
				}
			}
		}
	case "partial":
		o.Note = "部分来源未完成，当前结果不完整"
	case "timeout":
		o.Note = "联网搜索超时，请重新搜索"
	default:
		switch o.Reason {
		case "storage":
			o.Note = "结果写入失败，请重试"
		case "no_sources", "not_configured":
			o.Note = "没有可用来源，请检查来源设置"
		case "job_cancelled":
			o.Note = "本次搜索已取消"
		default:
			o.Note = "在线搜索未完成，请稍后重试"
		}
	}
}
func (s *Server) taskFacets(ctx context.Context, f Filter) ([]CategoryCount, []string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT coalesce(c.parent,c.slug),coalesce(p.name,c.name),count(distinct r.id),array_agg(distinct l.provider)
 FROM search_evidence e JOIN resource_links l ON l.id=e.link_id JOIN resources r ON r.id=l.resource_id JOIN categories c ON c.slug=r.category LEFT JOIN categories p ON p.slug=c.parent
 WHERE e.task_id=$1 AND e.version<=$2 AND l.status='active' AND l.check_state<>'invalid' AND r.status='published' AND resource_content_visible(r,$3) GROUP BY 1,2 ORDER BY 3 DESC`, f.TaskID, f.Version, s.st(ctx).HideAdult)
	if err != nil {
		return nil, nil, err
	}
	return search.ScanSearchFacets(rows)
}

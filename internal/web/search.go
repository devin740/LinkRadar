package web

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"

	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/textsearch"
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

var validIntent = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func safeKeyword(q string) bool {
	return utf8.ValidString(q) && utf8.RuneCountInString(q) <= 60 && !strings.ContainsRune(q, 0) && !textsearch.SensitiveKeyword(q) && !textsearch.ParseQuery(textsearch.ParseFilters(q).Keywords).Empty()
}

type searchView struct {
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
			http.Error(w, msg, code)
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
		b.ID = r.PostFormValue("request_id")
		for _, k := range []string{"cat", "provider", "check", "days", "sort", "genre", "region", "year", "tag", "fmt", "resource_lang", "per_page"} {
			if val := r.PostFormValue(k); val != "" {
				v.Set(k, val)
			}
		}
	}
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	q := strings.Join(strings.Fields(b.Q), " ")
	if !validIntent.MatchString(b.ID) || len(q) > 16384 {
		fail(400, "无效请求")
		return
	}
	if _, ok := linkQuery(q); ok {
		s.localRedirect(w, r, owner, q, "exact", "", "", v)
		return
	}
	if longIdentifierQuery(q) != "" {
		scope := "library"
		if b.Scope == "dht" {
			scope = "dht"
		}
		s.localRedirect(w, r, owner, q, scope, "", "", v)
		return
	}
	if !safeKeyword(q) {
		fail(400, "请输入 1–60 个字符，移除凭证或使用完整的分享链接")
		return
	}
	// A deliberate, local-only action, separate from submitting a live task.
	// Keep the term out of URLs and share the existing owner-bound local view.
	if s.Cfg.DemoMode {
		b.Scope = "library"
	}
	if b.Scope == "library" || b.Scope == "dht" {
		s.localRedirect(w, r, owner, q, b.Scope, "", "", v)
		return
	}
	st := s.st(ctx)
	if b.Scope != "" && b.Scope != "online" && b.Scope != "hybrid" {
		fail(400, "无效请求")
		return
	}
	hybrid := b.Scope == "hybrid" || (r.URL.Path == "/search" && (b.Scope == "" || b.Scope == "online") && v.Get("scope") == "" && st.HybridDefault)
	if !st.OnlineSearchEnabled {
		if hybrid {
			s.localRedirect(w, r, owner, q, "local_disabled", "", "", v)
			return
		}
		if r.URL.Path == "/search" {
			s.localRedirect(w, r, owner, q, "library", "", "", v)
			return
		}
		fail(503, "在线搜索未启用")
		return
	}
	if b.Language == "auto" {
		b.Language = ""
	}
	if !validLanguage(b.Language) || !validTarget(b.Category, b.Platform) {
		fail(400, "无效请求")
		return
	}
	ui := s.displayLanguage(r)
	plan := netsearch.NewPlan(q, ui, b.Language, b.Category, b.Platform)
	key := queryKey(q)
	// Domain-separated tags cannot correlate the same offline term across intents.
	tag := func(value string) string {
		mac := hmac.New(sha256.New, []byte(owner))
		mac.Write([]byte(b.ID + "\x00" + value))
		return fmt.Sprintf("%x", mac.Sum(nil))
	}
	nonce, digest := tag("intent"), tag("query:"+key+"\x00"+plan.Language+"\x00"+plan.Preference+"\x00"+b.Category+"\x00"+b.Platform)
	if hybrid {
		digest = tag("hybrid:" + digest)
	}
	var offline bool
	var id, status string
	reply := func() {
		if offline {
			s.localRedirect(w, r, owner, q, "offline", plan.Language, plan.Preference, v)
			return
		}
		if r.URL.Path == "/search" {
			v.Set("task", id)
			if !hybrid {
				v.Set("scope", "online")
			}
			http.Redirect(w, r, "/search?"+v.Encode(), 303)
			return
		}
		writeJSON(w, 202, map[string]string{"task_id": id, "status": status, "request_id": b.ID})
	}
	lookup := func(db jobs.Querier) error {
		var k, prior string
		err := db.QueryRow(ctx, `SELECT id::text,status,query_key,intent_digest FROM search_tasks WHERE principal=$1 AND request_id=$2`, owner, b.ID).Scan(&id, &status, &k, &prior)
		if errors.Is(err, pgx.ErrNoRows) {
			var match bool
			err = db.QueryRow(ctx, `SELECT digest=$2 FROM offline_intents WHERE nonce=$1 AND expires_at>now()`, nonce, digest).Scan(&match)
			if err != nil {
				return err
			}
			if !match {
				return errConflict
			}
			offline = true
			return nil
		}
		if err == nil {
			offline = false
		}
		if err == nil && (k != key || prior != "" && prior != digest) {
			return errConflict
		}
		return err
	}
	if err := lookup(s.Pool); err == nil {
		if _, e := s.Pool.Exec(ctx, `INSERT INTO search_buckets(replays) VALUES(1) ON CONFLICT(bucket,term) DO UPDATE SET replays=search_buckets.replays+1`); e != nil {
			fail(503, "搜索服务不可用")
			return
		}
		reply()
		return
	} else if errors.Is(err, errConflict) {
		fail(409, "提交标识已使用")
		return
	}
	var enabled, available int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE cooldown_until IS NULL OR cooldown_until<=now()) FROM enabled_search_sources`).Scan(&enabled, &available); err != nil {
		s.fail(w, r, err)
		return
	}
	if hybrid && available == 0 && r.URL.Path != "/search" {
		reason := "local_empty"
		if enabled > 0 {
			reason = "local_limited"
		}
		s.localRedirect(w, r, owner, q, reason, "", "", v)
		return
	}
	if enabled == 0 {
		fail(503, "没有启用的搜索引擎")
		return
	}
	if available == 0 {
		fail(429, "来源冷却中，请稍后重试")
		return
	}
	offline, err := s.confirmOffline(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ip := s.clientIP(r)
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(719284)"); err != nil {
			return err
		}
		if e := lookup(tx); !errors.Is(e, pgx.ErrNoRows) {
			if e == nil {
				_, e = tx.Exec(ctx, `INSERT INTO search_buckets(replays) VALUES(1) ON CONFLICT(bucket,term) DO UPDATE SET replays=search_buckets.replays+1`)
			}
			return e
		}
		var n int
		if !offline {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM search_tasks WHERE finished_at IS NULL AND expires_at>now()`).Scan(&n); err != nil {
				return err
			}
			if n >= 30 {
				return errBusy
			}
		}
		if st.OnlineSearchPerMinute > 0 {
			if e := tx.QueryRow(ctx, `INSERT INTO rate_counters(key,window_start,count) VALUES($1,date_trunc('minute',now()),1) ON CONFLICT(key,window_start) DO UPDATE SET count=rate_counters.count+1 RETURNING count`, "online:"+ip).Scan(&n); e != nil {
				return e
			}
			if n > st.OnlineSearchPerMinute {
				return errRate
			}
		}
		if offline {
			if _, e := tx.Exec(ctx, `INSERT INTO offline_intents(nonce,digest) VALUES($1,$2) ON CONFLICT(nonce) DO UPDATE SET digest=excluded.digest,expires_at=excluded.expires_at WHERE offline_intents.expires_at<=now()`, nonce, digest); e != nil {
				return e
			}
			_, e := tx.Exec(ctx, `INSERT INTO search_buckets(submissions,offline) VALUES(1,1) ON CONFLICT(bucket,term) DO UPDATE SET submissions=search_buckets.submissions+1,offline=search_buckets.offline+1`)
			return e
		}
		id, status = uuid.NewString(), "queued"
		intent, _ := json.Marshal(plan)
		job, _, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "online_search", Lane: jobs.LaneInteractive, Priority: 20, Payload: map[string]string{"task_id": id, "language": plan.Language}, DedupeKey: "online_search:" + id, MaxAttempts: 2})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO search_tasks(id,principal,request_id,query_key,keyword,job_id,intent,intent_digest,hybrid)
 VALUES($1,$2,$3,$4,$5,$6,jsonb_set($7::jsonb,'{sources}',(SELECT coalesce(jsonb_agg(substr(id,8) ORDER BY id),'[]') FROM enabled_search_sources WHERE (cooldown_until IS NULL OR cooldown_until<=now()))),$8,$9)`, id, owner, b.ID, key, q, job, intent, digest, hybrid)
		return err
	})
	switch err {
	case nil:
		reply()
	case errRate, errBusy:
		if hybrid && r.URL.Path != "/search" {
			s.localRedirect(w, r, owner, q, "local_limited", "", "", v)
			return
		}
		fail(429, err.Error())
	case errConflict:
		fail(409, "提交标识已使用")
	default:
		fail(503, "暂时无法创建搜索任务")
	}
}

var errConflict = errors.New("request conflict")
var errBusy = errors.New("联网搜索队列繁忙，请稍后重试")
var errRate = errors.New("搜索过于频繁，请稍后重试")

func (s *Server) handleSearchTask(w http.ResponseWriter, r *http.Request) { s.handleSearch(w, r) }

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	st := s.st(ctx)
	v := r.URL.Query()
	f := filterFromQuery(v)
	f.ResourceLanguage = categoryLanguage(v.Get("resource_lang"))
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
	// Only explicitly configured hybrid tasks and legacy mix links include historical evidence.
	merged := v.Get("scope") != "online" && (o.Hybrid || (!api && o.Scope == "online" && v.Get("mix") == "1"))
	if o.Scope != "prefill" {
		view := f
		view.group = !api && !merged && !f.NativeDHT && o.Scope != "exact" && (f.Query != "" || f.TaskID != "")
		if merged {
			if o.Hybrid {
				o.Scope = "hybrid"
			}
			view.withFacets = !api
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
	// Offline records are metadata only. Never consult book_catalog for
	// a foreground online task, even when every source returned zero hits.
	refsSQL := ""
	var params []any
	if f.TaskID != "" && st.AutoPublish {
		refsSQL = `SELECT DISTINCT title,page,rights,variant FROM search_references WHERE task_id=$1 AND version<=$2 AND NOT ($3 AND adult) ORDER BY variant,title,page LIMIT 12`
		params = []any{f.TaskID, f.Version, st.HideAdult}
	} else if o.Scope == "offline" && st.AutoPublish && !textsearch.ParseFilters(f.Query).Advanced() && !textsearch.ParseQuery(f.Query).Empty() && f.Category == "" && f.Provider == "" && f.Check == "" {
		refsSQL = `SELECT title||' · '||author,page,rights,0 FROM book_catalog WHERE search_tsv @@ $1::tsquery AND NOT ($2 AND adult) ORDER BY title,page,author LIMIT 12`
		params = []any{textsearch.ParseQuery(f.Query).TSQuery(), st.HideAdult}
	}
	if refsSQL != "" {
		rows, err := s.Pool.Query(ctx, refsSQL, params...)
		if err != nil {
			deny(503)
			return
		}
		for rows.Next() {
			var ref netsearch.Reference
			if rows.Scan(&ref.Title, &ref.Page, &ref.Rights, &ref.Variant) != nil {
				rows.Close()
				deny(503)
				return
			}
			o.References = append(o.References, ref)
		}
		rows.Close()
		if rows.Err() != nil {
			deny(503)
			return
		}
	}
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
	data := map[string]any{"HybridDefault": st.HybridDefault, "Listing": l, "Filter": f, "Online": o, "OnlineSearch": st.OnlineSearchEnabled}
	{
		data["CanMix"] = o.Hybrid || (o.Scope == "online" && v.Get("mix") == "1")
		if merged && l != nil && f.TaskID != "" {
			strict, e := s.list(ctx, f)
			if e != nil {
				deny(503)
				return
			}
			data["Merged"], data["LiveCount"], data["HistoricCount"] = true, strict.Total, max(0, l.Total-strict.Total)
			data["Categories"], data["Providers"] = l.categories, l.providers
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
 WHERE e.task_id=$1 AND e.version<=$2 AND l.status='active' AND l.check_state<>'invalid' AND r.status='published' AND NOT ($3 AND r.category='adult') GROUP BY 1,2 ORDER BY 3 DESC`, f.TaskID, f.Version, s.st(ctx).HideAdult)
	if err != nil {
		return nil, nil, err
	}
	return scanSearchFacets(rows)
}

func scanSearchFacets(rows pgx.Rows) ([]CategoryCount, []string, error) {
	defer rows.Close()
	var cats []CategoryCount
	providers := []string{}
	seen := map[string]bool{}
	for rows.Next() {
		var c CategoryCount
		var ps []string
		if e := rows.Scan(&c.Slug, &c.Name, &c.Count, &ps); e != nil {
			return nil, nil, e
		}
		cats = append(cats, c)
		for _, p := range ps {
			if !seen[p] {
				providers = append(providers, p)
				seen[p] = true
			}
		}
	}
	return cats, providers, rows.Err()
}

// An offline observation is a hint. A new intent must get a newer Worker observation.
func (s *Server) confirmOffline(ctx context.Context) (bool, error) {
	var stamp int64
	if err := s.Pool.QueryRow(ctx, `SELECT coalesce(max(stamp) FILTER(WHERE state='offline'),0) FROM search_exits WHERE checked>now()-interval '15 seconds' AND NOT EXISTS(SELECT FROM search_exits WHERE state<>'offline' AND checked>now()-interval '15 seconds')`).Scan(&stamp); err != nil || stamp == 0 {
		return false, err
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE search_exits SET recheck=true WHERE stamp<=$1 AND state='offline' AND checked>now()-interval '15 seconds'`, stamp); err != nil {
		return false, err
	}
	limit := time.NewTimer(2500 * time.Millisecond)
	defer limit.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-limit.C:
			return false, nil
		case <-tick.C:
			var ok, ready bool
			if err := s.Pool.QueryRow(ctx, `SELECT coalesce(bool_and(state='offline'),false),coalesce(bool_and(stamp>$1),false) FROM search_exits WHERE checked>now()-interval '15 seconds'`, stamp).Scan(&ok, &ready); err != nil {
				return false, err
			}
			if !ok || ready {
				return ok && ready, nil
			}
		}
	}
}

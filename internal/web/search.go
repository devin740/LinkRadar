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

var sensitive = regexp.MustCompile(`(?i)(?:https?[:/]|://|www\.|magnet:|ed2k:|bt[im]h:|提取码|访问码|解压码|密[码碼]|password|passcode|access[_ -]?code|api[_ -]?key|提取[碼码]|解壓碼|bearer\s|secret|token|pwd\s*[:=]|[?&=]|(?:^|\s)[\da-f]{32,128}(?:\s|$)|[\w.-]+\.[a-z]{2,}/)`)
var validIntent = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func safeKeyword(q string) bool {
	return utf8.ValidString(q) && utf8.RuneCountInString(q) <= 60 && !strings.ContainsRune(q, 0) && !sensitive.MatchString(queryKey(q)) && !textsearch.ParseQuery(textsearch.ParseFilters(q).Keywords).Empty()
}

type searchView struct {
	TaskID    string           `json:"task_id,omitempty"`
	Status    string           `json:"status"`
	Keyword   string           `json:"keyword"`
	Scope     string           `json:"scope"`
	Reason    string           `json:"reason_code"`
	Version   int64            `json:"result_version"`
	Latest    int64            `json:"latest_version"`
	Found     int              `json:"found"`
	Total     int              `json:"visible_total"`
	Items     int              `json:"items_on_page"`
	New       int              `json:"new_links"`
	Progress  json.RawMessage  `json:"progress"`
	Error     string           `json:"error,omitempty"`
	Created   time.Time        `json:"created_at"`
	Updated   time.Time        `json:"updated_at"`
	Finished  *time.Time       `json:"finished_at,omitempty"`
	Results   []map[string]any `json:"results"`
	Page      int              `json:"page"`
	Pages     int              `json:"pages"`
	Note      string           `json:"message"`
	Sources   string           `json:"sources"`
	Recovered bool             `json:"recovered"`
	Until     int64            `json:"-"`
}
type localView struct {
	Q, Scope string
	Until    int64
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
func (s *Server) localRedirect(w http.ResponseWriter, r *http.Request, owner, q, scope string, v url.Values) {
	box, err := s.box(r.Context(), owner)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data, _ := json.Marshal(localView{q, scope, time.Now().Add(30 * time.Minute).Unix()})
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
		Q  string `json:"q"`
		ID string `json:"request_id"`
	}
	v := url.Values{}
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			fail(400, "无效请求")
			return
		}
	} else {
		b.Q = r.PostFormValue("q")
		b.ID = r.PostFormValue("request_id")
		for _, k := range []string{"cat", "provider", "check", "days", "sort", "genre", "region", "year", "tag", "fmt", "per_page"} {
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
		s.localRedirect(w, r, owner, q, "exact", v)
		return
	}
	if !safeKeyword(q) {
		fail(400, "请输入 1–60 个字符，移除凭证或使用完整的分享链接")
		return
	}
	st := s.st(ctx)
	if !st.OnlineSearchEnabled {
		fail(503, "在线搜索未启用")
		return
	}
	key := queryKey(q)
	// Domain-separated tags cannot correlate the same offline term across intents.
	tag := func(value string) string {
		mac := hmac.New(sha256.New, []byte(owner))
		mac.Write([]byte(b.ID + "\x00" + value))
		return fmt.Sprintf("%x", mac.Sum(nil))
	}
	nonce, digest := tag("intent"), tag("query:"+key)
	var offline bool
	var id, status string
	reply := func() {
		if offline {
			s.localRedirect(w, r, owner, q, "offline", v)
			return
		}
		if r.URL.Path == "/search" {
			v.Set("task", id)
			http.Redirect(w, r, "/search?"+v.Encode(), 303)
			return
		}
		writeJSON(w, 202, map[string]string{"task_id": id, "status": status, "request_id": b.ID})
	}
	lookup := func(db jobs.Querier) error {
		var k string
		err := db.QueryRow(ctx, `SELECT id::text,status,query_key FROM search_tasks WHERE principal=$1 AND request_id=$2`, owner, b.ID).Scan(&id, &status, &k)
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
		if err == nil && k != key {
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
	if err := s.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE cooldown_until IS NULL OR cooldown_until<=now()) FROM sources WHERE kind='search' AND enabled`).Scan(&enabled, &available); err != nil {
		s.fail(w, r, err)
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
		job, _, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "online_search", Lane: jobs.LaneInteractive, Priority: 20, Payload: map[string]string{"task_id": id}, DedupeKey: "online_search:" + id, MaxAttempts: 2})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO search_tasks(id,principal,request_id,query_key,keyword,job_id) VALUES($1,$2,$3,$4,$5,$6)`, id, owner, b.ID, key, q, job)
		return err
	})
	switch err {
	case nil:
		reply()
	case errRate, errBusy:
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
	f.Public = true
	f.PerPage = pageSize(r, st.PageSize)
	api := r.PathValue("id") != ""
	partial := r.Header.Get("X-LR-Partial") == "1"
	owner := s.searchOwner(w, r)
	o := searchView{Scope: "catalog", TaskID: v.Get("task"), Results: []map[string]any{}}
	if v.Get("per_page") == "2" {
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
		err := s.Pool.QueryRow(ctx, `SELECT keyword,status,scope,reason_code,result_version,new_links,progress,error,created_at,updated_at,finished_at,expires_at<=now() FROM search_tasks WHERE id=$1 AND principal=$2`, o.TaskID, owner).Scan(&o.Keyword, &o.Status, &o.Scope, &o.Reason, &o.Latest, &o.New, &o.Progress, &o.Error, &o.Created, &o.Updated, &o.Finished, &expired)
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
		o.Scope = local.Scope
	} else if f.Query != "" {
		if _, ok := linkQuery(f.Query); ok {
			o.Scope = "exact"
		} else {
			o.Scope = "prefill"
			o.Note = "请点击搜索以获取本轮结果"
		}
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
	var l *Listing
	var err error
	if o.Scope != "prefill" {
		l, err = s.list(ctx, f)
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
			o.Results = append(o.Results, map[string]any{"id": c.ID, "title": c.Title, "category": c.CategoryName, "providers": names, "check": checkSummary(c), "first_seen": ago(c.FirstSeen)})
		}
	}
	o.describe()
	if api {
		writeJSON(w, 200, o)
		return
	}
	data := map[string]any{"Listing": l, "Filter": f, "Online": o, "OnlineSearch": st.OnlineSearchEnabled}
	{
		if f.Query == "" && !partial {
			data["Hot"] = s.hotSearches(ctx, 12)
		}
		if f.TaskID == "" {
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
	if !partial && o.Scope == "online" && safeKeyword(f.Query) {
		if a := s.currentAdmin(r); a != nil && !a.MustChange {
			data["SaveCSRF"] = a.CSRF
		}
	}
	s.render(w, r, "search", "资源搜索", data)
}
func (o *searchView) describe() {
	// Engine reports and raw errors are operator diagnostics, not public API data.
	progress := o.Progress
	o.Error, o.Progress = "", nil
	switch o.Scope {
	case "offline":
		o.Note = "网络已断开，当前显示本地已收录资源"
		o.New = 0
		return
	case "exact":
		o.Note = "精确标识 · 本地收录"
		return
	case "online":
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
		case "no_sources":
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
 WHERE e.task_id=$1 AND e.version<=$2 AND l.status='active' AND r.status='published' AND NOT ($3 AND r.category='adult') GROUP BY 1,2 ORDER BY 3 DESC`, f.TaskID, f.Version, s.st(ctx).HideAdult)
	if err != nil {
		return nil, nil, err
	}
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

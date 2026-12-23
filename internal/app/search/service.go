// Package search owns submission receipts and evidence-scoped listings for Web and Desktop.
package search

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/settings"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var validIntent = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func SafeKeyword(q string) bool {
	return utf8.ValidString(q) && utf8.RuneCountInString(q) <= 60 && !strings.ContainsRune(q, 0) && !textsearch.SensitiveKeyword(q) && !textsearch.ParseQuery(textsearch.ParseFilters(q).Keywords).Empty()
}

func queryKey(q string) string { return strings.Join(strings.Fields(textsearch.Normalize(q)), " ") }

type Intent struct {
	AllowFallback                           bool
	UI, Language, Category, Platform, Scope string
	Q                                       string `json:"q"`
	ID                                      string `json:"request_id"`
}
type Submission struct{ ID, Status, Scope, Language, Preference string }
type Problem struct {
	Code    int
	Message string
}

func Submit(ctx context.Context, pool *pgxpool.Pool, st settings.Settings, owner, ip string, b Intent) (out Submission, problem *Problem) {
	fail := func(code int, msg string) { problem = &Problem{code, msg} }
	if owner == "" {
		fail(401, "未授权")
		return
	}
	q := strings.Join(strings.Fields(b.Q), " ")
	if !validIntent.MatchString(b.ID) || len(q) > 16384 {
		fail(400, "无效请求")
		return
	}
	if _, ok := LinkQuery(q); ok {
		out.Scope = "exact"
		return
	}
	if LongIdentifierQuery(q) != "" {
		out.Scope = "library"
		if b.Scope == "dht" {
			out.Scope = "dht"
		}
		return
	}
	if !SafeKeyword(q) {
		fail(400, "请输入 1–60 个字符，移除凭证或使用完整的分享链接")
		return
	}

	if b.Scope == "" {
		b.Scope = "library"
	}
	if b.Scope == "library" || b.Scope == "dht" {
		out.Scope = b.Scope
		return
	}
	hybrid := b.Scope == "hybrid"
	if b.Scope != "" && b.Scope != "online" && !hybrid {
		fail(400, "无效搜索范围")
		return
	}
	if !st.OnlineSearchEnabled {
		if hybrid {
			out.Scope = "local_disabled"
			return
		}
		if b.AllowFallback {
			out.Scope = "library"
			return
		}
		fail(503, "在线搜索未启用")
		return
	}
	if b.Language == "auto" {
		b.Language = ""
	}
	if !ValidLanguage(b.Language) || !ValidTarget(b.Category, b.Platform) {
		fail(400, "无效搜索偏好")
		return
	}
	plan := netsearch.NewPlan(q, b.UI, b.Language, b.Category, b.Platform)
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
		out = Submission{ID: id, Status: status, Scope: "online", Language: plan.Language, Preference: plan.Preference}
		if offline {
			out.Scope = "offline"
		}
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
	if err := lookup(pool); err == nil {
		if _, e := pool.Exec(ctx, `INSERT INTO search_buckets(replays) VALUES(1) ON CONFLICT(bucket,term) DO UPDATE SET replays=search_buckets.replays+1`); e != nil {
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
	if err := pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE cooldown_until IS NULL OR cooldown_until<=now()) FROM enabled_search_sources`).Scan(&enabled, &available); err != nil {
		fail(503, "搜索服务不可用")
		return
	}
	if available == 0 && hybrid && !b.AllowFallback {
		out.Scope = "local_empty"
		if enabled > 0 {
			out.Scope = "local_limited"
		}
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
	offline, err := confirmOffline(ctx, pool)
	if err != nil {
		fail(503, "搜索服务不可用")
		return
	}

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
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
		if hybrid && !b.AllowFallback {
			out.Scope = "local_limited"
			return
		}
		fail(429, err.Error())
	case errConflict:
		fail(409, "提交标识已使用")
	default:
		fail(503, "暂时无法创建搜索任务")
	}
	return
}

var errConflict = errors.New("request conflict")
var errBusy = errors.New("联网搜索队列繁忙，请稍后重试")
var errRate = errors.New("搜索过于频繁，请稍后重试")

// An offline observation is a hint. A new intent must get a newer Worker observation.
func confirmOffline(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	var stamp int64
	if err := pool.QueryRow(ctx, `SELECT coalesce(max(stamp) FILTER(WHERE state='offline'),0) FROM search_exits WHERE checked>now()-interval '15 seconds' AND NOT EXISTS(SELECT FROM search_exits WHERE state<>'offline' AND checked>now()-interval '15 seconds')`).Scan(&stamp); err != nil || stamp == 0 {
		return false, err
	}
	if _, err := pool.Exec(ctx, `UPDATE search_exits SET recheck=true WHERE stamp<=$1 AND state='offline' AND checked>now()-interval '15 seconds'`, stamp); err != nil {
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
			if err := pool.QueryRow(ctx, `SELECT coalesce(bool_and(state='offline'),false),coalesce(bool_and(stamp>$1),false) FROM search_exits WHERE checked>now()-interval '15 seconds'`, stamp).Scan(&ok, &ready); err != nil {
				return false, err
			}
			if !ok || ready {
				return ok && ready, nil
			}
		}
	}
}

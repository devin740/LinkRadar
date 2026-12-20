package clientapi

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/jackc/pgx/v5"
)

var tagName = regexp.MustCompile(`^[\p{L}\p{N} ._+-]{1,20}$`)

func (a *API) library(ctx context.Context, p principal, parts []string, method string, c wire.Command) (out wire.Page, err error) {
	st := a.Settings.Get(ctx)
	title := strings.TrimSpace(c.Name)
	if method == "POST" && len(parts) == 2 && parts[1] == "import" {
		if title == "" || utf8.RuneCountInString(title) > 300 {
			return out, problem{400, "标题需要 1 到 300 个字符"}
		}
		uris := strings.Fields(c.Q)
		if len(uris) == 0 || len(uris) > 50 {
			return out, problem{400, "请输入 1 到 50 条链接"}
		}
		candidate := ingest.Candidate{SourceID: "desktop-import", ItemKey: fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(uris, "\n")))), Title: title}
		for _, u := range uris {
			if _, e := linkid.Parse(u); e != nil {
				return out, problem{400, "存在不支持的链接，请检查后重新提交"}
			}
			candidate.Links = append(candidate.Links, ingest.CandidateLink{URI: u})
		}
		pipe := ingest.New(a.Pool, ingest.Options{AutoPublish: st.AutoPublish, HideAdult: st.HideAdult})
		if e := pipe.ReloadRules(ctx); e != nil {
			return out, e
		}
		var result ingest.ItemResult
		e := pgx.BeginFunc(ctx, a.Pool, func(tx pgx.Tx) error {
			var e error
			result, e = pipe.IngestTx(ctx, tx, candidate)
			if e != nil || result.Status != "created" || (c.Filter.Tag == "" && c.Filter.Category == "") {
				return e
			}
			var v wire.Item
			var locks []string
			if e = tx.QueryRow(ctx, "SELECT title,category,tags,manual_locks FROM resources WHERE id=$1 AND NOT ($2 AND category='adult')", result.ResourceID, st.HideAdult).Scan(&v.Title, &v.Detail, &v.Tags, &locks); e != nil {
				return e
			}
			f := c.Filter
			if f.Category == "" {
				f.Category = v.Detail
			}
			if f.Tag == "" {
				f.Tag = strings.Join(v.Tags, ",")
			}
			return writeMetadata(ctx, tx, result.ResourceID, p.id, st.HideAdult, v.Title, v.Detail, v.Tags, locks, v.Title, f)
		})
		if e != nil {
			return out, e
		}
		pipe.AfterCommit(ctx, result)
		if result.Status == "rejected" || result.ResourceID == 0 {
			return out, problem{409, "链接未通过入库规则"}
		}
		out.Status = result.Status
		if result.Hidden {
			out.Status = "review"
		}
		return
	}
	if len(parts) < 2 {
		return out, pgx.ErrNoRows
	}
	if method == "GET" && len(parts) == 2 && parts[1] == "categories" {
		rows, e := a.Pool.Query(ctx, "SELECT c.slug,c.name,coalesce(p.name,'') FROM categories c LEFT JOIN categories p ON c.parent=p.slug WHERE NOT($1 AND c.slug='adult') ORDER BY coalesce(p.sort,c.sort),coalesce(p.slug,c.slug),c.parent NULLS FIRST,c.sort,c.slug", st.HideAdult)
		if e != nil {
			return out, e
		}
		defer rows.Close()
		for rows.Next() {
			var v wire.Item
			if e = rows.Scan(&v.ID, &v.Title, &v.Info); e != nil {
				return out, e
			}
			out.Items = append(out.Items, v)
		}
		return out, rows.Err()
	}
	id, e := strconv.ParseInt(parts[1], 10, 64)
	if e != nil || id < 1 {
		return out, pgx.ErrNoRows
	}
	if method == "GET" && len(parts) == 2 {
		var v wire.Item
		e = a.Pool.QueryRow(ctx, `SELECT id::text,title,category,tags,xmin::text,status FROM resources WHERE id=$1 AND (status='published' OR (status='pending' AND status_reason='awaiting_review')) AND NOT ($2 AND category='adult')`, id, st.HideAdult).Scan(&v.ID, &v.Title, &v.Detail, &v.Tags, &v.Revision, &v.State)
		if e != nil {
			return out, e
		}
		out.Items = []wire.Item{v}
		return
	}
	if method != "POST" || len(parts) != 3 {
		return out, pgx.ErrNoRows
	}
	err = pgx.BeginFunc(ctx, a.Pool, func(tx pgx.Tx) error {
		var oldTitle, cat, status string
		var tags, locks []string
		e := tx.QueryRow(ctx, `SELECT title,category,tags,manual_locks,status FROM resources WHERE id=$1 AND xmin::text=$2 AND (status='published' OR (status='pending' AND status_reason='awaiting_review')) AND NOT ($3 AND category='adult') FOR UPDATE`, id, c.Revision, st.HideAdult).Scan(&oldTitle, &cat, &tags, &locks, &status)
		if e != nil {
			return e
		}
		switch parts[2] {
		case "publish":
			if status != "pending" {
				return pgx.ErrNoRows
			}
			tag, e := tx.Exec(ctx, `UPDATE resources SET status='published',status_reason='manual',manual_locks=array_append(array_remove(manual_locks,'status'),'status'),updated_at=now() WHERE id=$1 AND NOT EXISTS(SELECT FROM resource_links l JOIN suppressions s USING(provider,identity) WHERE l.resource_id=$1)`, id)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return problem{409, "资源受到抑制规则保护"}
			}
			return nil
		case "reclassify":
			_, _, e := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Payload: map[string]any{"ids": []int64{id}}})
			return e
		case "edit":
			if title == "" || utf8.RuneCountInString(title) > 300 {
				return problem{400, "标题需要 1 到 300 个字符"}
			}
			return writeMetadata(ctx, tx, id, p.id, st.HideAdult, oldTitle, cat, tags, locks, title, c.Filter)
		}
		return pgx.ErrNoRows
	})
	return
}

// Manual choices are applied in the ingest transaction, only for a new item.
// A duplicate import must never overwrite an existing resource's metadata.
func writeMetadata(ctx context.Context, tx pgx.Tx, id int64, actor string, hideAdult bool, oldTitle, cat string, tags, locks []string, title string, f wire.Filter) error {
	var e error
	edited := []string{}
	for _, v := range strings.FieldsFunc(f.Tag, func(r rune) bool { return r == ',' || r == '，' || r == '\n' }) {
		v = strings.TrimSpace(v)
		if v == "" || slices.Contains(edited, v) {
			continue
		}
		if !tagName.MatchString(v) || len(edited) >= 20 {
			return problem{400, "最多 20 个标签，每个不超过 20 个字符"}
		}
		edited = append(edited, v)
	}
	if f.Category == "" || hideAdult && f.Category == "adult" {
		return problem{400, "分类不可用"}
	}
	var exists bool
	if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM categories WHERE slug=$1)", f.Category).Scan(&exists); e != nil {
		return e
	}
	if !exists {
		return problem{400, "分类不可用"}
	}
	lock := func(k string) {
		if !slices.Contains(locks, k) {
			locks = append(locks, k)
		}
	}
	if title != oldTitle {
		lock("title")
	}
	if !slices.Equal(tags, edited) {
		lock("tags")
	}
	if cat != f.Category {
		lock("category")
		if _, e = tx.Exec(ctx, `INSERT INTO classifications(resource_id,category,tags,confidence,method,version,input_hash,evidence) VALUES($1,$2,$3,1,'manual','manual','',jsonb_build_object('by',$4::text))`, id, f.Category, edited, actor); e != nil {
			return e
		}
	}
	if _, e = tx.Exec(ctx, `UPDATE resources SET title=$2,tags=$3,manual_locks=$4,category_confidence=CASE WHEN category<>$5 THEN 1 ELSE category_confidence END,category=$5,content_updated_at=now(),updated_at=now() WHERE id=$1`, id, title, edited, locks, f.Category); e != nil {
		return e
	}
	return ingest.UpdateSearchVector(ctx, tx, id)
}

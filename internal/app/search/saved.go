package search

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrCriteria = errors.New("请使用普通主题词和有效筛选条件")

// Criteria encodes a normalized local subscription. The options available on
// this instance are checked by savedCriteria before either preview or commit.
func Criteria(f Filter) ([]byte, error) {
	if _, exact := LinkQuery(f.Query); exact || !SafeKeyword(f.Query) || f.Days < 0 || f.Days > 3650 ||
		!ValidSavedOrigin(f.OriginSource) || !ValidSavedLevel(f.Level) ||
		(f.ResourceLanguage != "und" && !ValidLanguage(f.ResourceLanguage)) ||
		(f.Check != "" && CheckLabel(f.Check) == "") {
		return nil, ErrCriteria
	}
	k := textsearch.ParseFilters(f.Query)
	tags := []string{}
	for _, v := range []string{f.Tag, f.Genre, f.Region, f.Year, f.Format, f.Level} {
		if v != "" {
			tags = append(tags, v)
		}
	}
	for _, v := range append([]string{f.Category, f.Provider, f.Check}, tags...) {
		if !validSavedField(v, 120) {
			return nil, ErrCriteria
		}
	}
	// Use the local listing's same full-text expansion, literal title rules,
	// phrases and exclusions. Never persist an online task, page or user ID.
	ts := indexQuery(f.Query, f.Language)
	if ts == "" {
		ts = textsearch.ParseQuery(k.Keywords).TSQuery()
	}
	phrases := append([]string{}, k.Phrases...)
	for _, literal := range []string{"c++", "c#", ".net"} {
		if strings.Contains(textsearch.Normalize(k.Keywords), literal) {
			phrases = append(phrases, literal)
		}
	}
	data := map[string]any{
		"cat": f.Category, "language": f.ResourceLanguage, "indexed_language": true,
		"origin": f.OriginSource, "days": f.Days, "provider": f.Provider, "check": f.Check,
		"tag": f.Tag, "genre": f.Genre, "region": f.Region, "year": f.Year, "fmt": f.Format,
		"ts": ts, "tags": tags, "phrases": phrases, "exclude": append([]string{}, k.Exclude...),
	}
	if f.Level != "" {
		data["level"] = f.Level
	}
	if versions := textsearch.Versions(k.Keywords); len(versions) > 0 {
		data["versions"] = versions
	}
	return json.Marshal(data)
}

func savedCriteria(ctx context.Context, db savedDB, opts SavedOptions, f Filter) (Filter, []byte, error) {
	f, err := opts.Normalize(f)
	if err != nil {
		return f, nil, err
	}
	data, err := Criteria(f)
	if err == nil {
		err = validateSavedTags(ctx, db, f)
	}
	return f, data, err
}

// An explicit text-search predicate lets PostgreSQL shortlist via the GIN
// index before calling the full visibility function on individual resources.
func PreviewSaved(ctx context.Context, pool *pgxpool.Pool, hide bool, opts SavedOptions, f Filter) (Filter, int, error) {
	f, data, err := savedCriteria(ctx, pool, opts, f)
	if err != nil {
		return f, 0, err
	}
	var n int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM resources r
 WHERE r.status='published' AND r.search_tsv @@ ($1::jsonb->>'ts')::tsquery
 AND saved_visible(r,$1,$2)`, data, hide).Scan(&n)
	return f, n, err
}

type SavedChange struct {
	Admin                           any
	Device                          any
	Filter                          Filter
	ID                              int64
	Action, Name, Revision, Through string
}

func Save(ctx context.Context, pool *pgxpool.Pool, hide bool, change SavedChange) error {
	if (change.Admin == nil) == (change.Device == nil) {
		return ErrCriteria
	}
	id, action, name, f := change.ID, change.Action, strings.TrimSpace(change.Name), change.Filter
	if id < 0 || (id == 0) != (action == "create") || !validSavedField(name, 200) {
		return ErrCriteria
	}
	var data []byte
	if action == "create" || action == "edit" {
		opts, err := loadSavedOptions(ctx, pool, hide, f.OriginSource != "", f.Provider != "" && linkid.ProviderNames[f.Provider] == "")
		if err != nil {
			return err
		}
		f, data, err = savedCriteria(ctx, pool, opts, f)
		if err != nil {
			return err
		}
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if id != 0 {
			var v int64
			if err := tx.QueryRow(ctx, "select revision from saved_searches where id=$1 and (owner=$2 OR device_id=$3) for update", id, change.Admin, change.Device).Scan(&v); err != nil {
				return err
			}
			if strconv.FormatInt(v, 10) != change.Revision {
				return ErrCriteria
			}
		}
		switch action {
		case "create":
			if name == "" {
				name = f.Query
			}
			if err := tx.QueryRow(ctx, `INSERT INTO saved_searches(owner,name,keyword,criteria,device_id) VALUES($1,$2,$3,$4,$5) RETURNING id`, change.Admin, name, f.Query, data, change.Device).Scan(&id); err != nil {
				return err
			}
		case "edit":
			if name != "" {
				if _, err := tx.Exec(ctx, "UPDATE saved_searches SET name=$2 WHERE id=$1 AND name<>$2", id, name); err != nil {
					return err
				}
			}
			tag, err := tx.Exec(ctx, `UPDATE saved_searches SET keyword=$2,criteria=$3,revision=revision+1 WHERE id=$1 AND (keyword<>$2 OR criteria<>$3::jsonb)`, id, f.Query, data)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if _, err = tx.Exec(ctx, "delete from saved_matches where subscription=$1", id); err != nil {
				return err
			}
		case "rename":
			if name == "" {
				return ErrCriteria
			}
			_, e := tx.Exec(ctx, "update saved_searches set name=$2 where id=$1", id, name)
			return e
		case "delete":
			_, e := tx.Exec(ctx, "delete from saved_searches where id=$1", id)
			return e
		case "pause", "resume":
			tag, e := tx.Exec(ctx, "update saved_searches set paused=$2 where id=$1 and paused<>$2", id, action == "pause")
			if e != nil || action == "pause" || tag.RowsAffected() == 0 {
				return e
			}
		case "read":
			boundary, e := strconv.ParseInt(change.Through, 10, 64)
			if e != nil || boundary < 0 {
				return ErrCriteria
			}
			_, e = tx.Exec(ctx, `UPDATE saved_matches m SET unread=false FROM saved_searches s,resources r WHERE s.id=$1 AND m.subscription=s.id AND m.revision=s.revision AND m.receipt<=$2 AND r.id=m.resource_id AND saved_visible(r,s.criteria,$3)`, id, boundary, hide)
			return e
		default:
			return ErrCriteria
		}
		_, err := tx.Exec(ctx, `INSERT INTO saved_matches(subscription,revision,resource_id,unread,notified)
 SELECT s.id,s.revision,r.id,false,false FROM saved_searches s JOIN resources r
 ON r.status='published' AND r.search_tsv @@ (s.criteria->>'ts')::tsquery
 WHERE s.id=$1 AND saved_visible(r,s.criteria,$2) ON CONFLICT DO NOTHING`, id, hide)
		return err
	})
}

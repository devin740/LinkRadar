package search

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"strconv"
)

var ErrCriteria = errors.New("请使用普通主题词和有效筛选条件")

func Criteria(f Filter) ([]byte, error) {
	if _, exact := LinkQuery(f.Query); exact || !SafeKeyword(f.Query) || f.Days < 0 || f.Days > 3650 {
		return nil, ErrCriteria
	}
	k := textsearch.ParseFilters(f.Query)
	tags := []string{}
	for _, v := range []string{f.Tag, f.Genre, f.Region, f.Year, f.Format} {
		if v != "" {
			tags = append(tags, v)
		}
	}
	for _, v := range append([]string{f.Category, f.Provider, f.Check, f.OriginSource, f.ResourceLanguage}, tags...) {
		if len(v) > 120 || textsearch.SensitiveKeyword(v) {
			return nil, ErrCriteria
		}
	}
	return json.Marshal(map[string]any{"cat": f.Category, "language": f.ResourceLanguage, "indexed_language": true, "origin": f.OriginSource, "days": f.Days, "provider": f.Provider, "check": f.Check, "tag": f.Tag, "genre": f.Genre, "region": f.Region, "year": f.Year, "fmt": f.Format, "ts": textsearch.ParseQuery(k.Keywords).TSQuery(), "tags": tags, "phrases": append([]string{}, k.Phrases...), "exclude": append([]string{}, k.Exclude...)})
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
	id, action, name, f := change.ID, change.Action, change.Name, change.Filter
	f.Query = queryKey(f.Query)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if id != 0 {
			var v int64
			if err := tx.QueryRow(ctx, "select revision from saved_searches where id=$1 and (owner=$2 OR device_id=$3) for update", id, change.Admin, change.Device).Scan(&v); err != nil {
				return err
			}
			if strconv.FormatInt(v, 10) != change.Revision {
				return ErrCriteria
			}
		} else if action != "create" {
			return ErrCriteria
		}
		if len(name) > 200 || textsearch.SensitiveKeyword(name) {
			return ErrCriteria
		}
		switch action {
		case "create", "edit":
			data, err := Criteria(f)
			if err != nil {
				return err
			}
			if name == "" {
				name = f.Query
			}
			if action == "create" {
				if id != 0 {
					return ErrCriteria
				}
				if err = tx.QueryRow(ctx, `INSERT INTO saved_searches(owner,name,keyword,criteria,device_id) VALUES($1,$2,$3,$4,$5) RETURNING id`, change.Admin, name, f.Query, data, change.Device).Scan(&id); err != nil {
					return err
				}
			} else {
				tag, e := tx.Exec(ctx, `UPDATE saved_searches SET keyword=$2,criteria=$3,revision=revision+1 WHERE id=$1 AND (keyword<>$2 OR criteria<>$3::jsonb)`, id, f.Query, data)
				if e != nil {
					return e
				}
				if tag.RowsAffected() == 0 {
					return nil
				}
				if _, e = tx.Exec(ctx, "delete from saved_matches where subscription=$1", id); e != nil {
					return e
				}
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
			if e != nil {
				return ErrCriteria
			}
			_, e = tx.Exec(ctx, `UPDATE saved_matches m SET unread=false FROM saved_searches s,resources r WHERE s.id=$1 AND m.subscription=s.id AND m.revision=s.revision AND m.receipt<=$2 AND r.id=m.resource_id AND saved_visible(r,s.criteria,$3)`, id, boundary, hide)
			return e
		default:
			return ErrCriteria
		}
		_, err := tx.Exec(ctx, `INSERT INTO saved_matches(subscription,revision,resource_id,unread,notified)
 SELECT s.id,s.revision,r.id,false,false FROM saved_searches s CROSS JOIN resources r WHERE s.id=$1 AND saved_visible(r,s.criteria,$2) ON CONFLICT DO NOTHING`, id, hide)
		return err
	})
}

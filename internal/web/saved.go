package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
)

type savedRow struct {
	ID, Revision, Boundary                                          int64
	Name, Q, Cat, Provider, Check, Tag, Genre, Region, Year, Format string
	Paused                                                          bool
	Unread                                                          int
	Cards                                                           []Card
}

var badCriteria = errors.New("请使用普通主题词和有效筛选条件")

func criteria(f Filter) ([]byte, error) {
	if _, exact := linkQuery(f.Query); exact || !safeKeyword(f.Query) {
		return nil, badCriteria
	}
	k := textsearch.ParseFilters(f.Query)
	tags := []string{}
	for _, v := range []string{f.Tag, f.Genre, f.Region, f.Year, f.Format} {
		if v != "" {
			tags = append(tags, v)
		}
	}
	for _, v := range append([]string{f.Category, f.Provider, f.Check}, tags...) {
		if len(v) > 120 || textsearch.SensitiveKeyword(v) {
			return nil, badCriteria
		}
	}
	return json.Marshal(map[string]any{"cat": f.Category, "provider": f.Provider, "check": f.Check, "tag": f.Tag, "genre": f.Genre, "region": f.Region, "year": f.Year, "fmt": f.Format, "ts": textsearch.ParseQuery(k.Keywords).TSQuery(), "tags": tags, "phrases": append([]string{}, k.Phrases...), "exclude": append([]string{}, k.Exclude...)})
}

func (s *Server) adminSaved(w http.ResponseWriter, r *http.Request) {
	a := r.Context().Value(adminKey{}).(*adminCtx)
	ctx := r.Context()
	hide := s.st(ctx).HideAdult
	if r.Method == "POST" {
		action := r.PostFormValue("action")
		id, _ := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
		name := strings.TrimSpace(r.PostFormValue("name"))
		f := filterFromQuery(r.PostForm)
		f.Query = queryKey(f.Query)
		err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			if id != 0 {
				var v int64
				if err := tx.QueryRow(ctx, "select revision from saved_searches where id=$1 and owner=$2 for update", id, a.UserID).Scan(&v); err != nil {
					return err
				}
				if strconv.FormatInt(v, 10) != r.PostFormValue("revision") {
					return badCriteria
				}
			} else if action != "create" {
				return badCriteria
			}
			if len(name) > 200 || textsearch.SensitiveKeyword(name) {
				return badCriteria
			}
			switch action {
			case "create", "edit":
				data, err := criteria(f)
				if err != nil {
					return err
				}
				if name == "" {
					name = f.Query
				}
				if action == "create" {
					if id != 0 {
						return badCriteria
					}
					if err = tx.QueryRow(ctx, `INSERT INTO saved_searches(owner,name,keyword,criteria) VALUES($1,$2,$3,$4) RETURNING id`, a.UserID, name, f.Query, data).Scan(&id); err != nil {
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
					return badCriteria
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
				boundary, e := strconv.ParseInt(r.PostFormValue("through"), 10, 64)
				if e != nil {
					return badCriteria
				}
				_, e = tx.Exec(ctx, `UPDATE saved_matches m SET unread=false FROM saved_searches s,resources r WHERE s.id=$1 AND m.subscription=s.id AND m.revision=s.revision AND m.receipt<=$2 AND r.id=m.resource_id AND saved_visible(r,s.criteria,$3)`, id, boundary, hide)
				return e
			default:
				return badCriteria
			}
			_, err := tx.Exec(ctx, `INSERT INTO saved_matches(subscription,revision,resource_id,unread,notified)
 SELECT s.id,s.revision,r.id,false,false FROM saved_searches s CROSS JOIN resources r WHERE s.id=$1 AND saved_visible(r,s.criteria,$2) ON CONFLICT DO NOTHING`, id, hide)
			return err
		})
		if err != nil {
			if errors.Is(err, badCriteria) || errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, badCriteria.Error(), 400)
			} else {
				s.fail(w, r, err)
			}
			return
		}
		http.Redirect(w, r, "/admin/saved", 303)
		return
	}
	rows, err := s.Pool.Query(ctx, `SELECT id,revision,name,keyword,paused,criteria->>'cat',criteria->>'provider',criteria->>'check',criteria->>'tag',criteria->>'genre',criteria->>'region',criteria->>'year',criteria->>'fmt' FROM saved_searches WHERE owner=$1 ORDER BY id DESC`, a.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (savedRow, error) {
		var v savedRow
		err := row.Scan(&v.ID, &v.Revision, &v.Name, &v.Q, &v.Paused, &v.Cat, &v.Provider, &v.Check, &v.Tag, &v.Genre, &v.Region, &v.Year, &v.Format)
		return v, err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i := range list {
		v := &list[i]
		base := ` FROM saved_matches m JOIN saved_searches s ON s.id=m.subscription AND s.revision=m.revision JOIN resources r ON r.id=m.resource_id JOIN categories c ON c.slug=r.category ` + linkSummary + ` WHERE s.owner=$1 AND s.id=$2 AND m.notified AND saved_visible(r,s.criteria,$3)`
		if err = s.Pool.QueryRow(ctx, "SELECT count(*) filter(where m.unread),coalesce(max(m.receipt),0)"+base, a.UserID, v.ID, hide).Scan(&v.Unread, &v.Boundary); err != nil {
			s.fail(w, r, err)
			return
		}
		rows, e := s.Pool.Query(ctx, "SELECT "+cardCols+base+" AND m.receipt<=$4 ORDER BY m.unread DESC,m.receipt DESC LIMIT 50", a.UserID, v.ID, hide, v.Boundary)
		if e != nil {
			s.fail(w, r, e)
			return
		}
		v.Cards, e = scanCards(rows)
		if e != nil {
			s.fail(w, r, e)
			return
		}
	}
	s.render(w, r, "admin_saved", "保存的搜索", list)
}

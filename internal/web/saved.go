package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/jackc/pgx/v5"
)

type savedRow struct {
	ID, Revision, Boundary                                          int64
	Name, Q, Cat, Provider, Check, Tag, Genre, Region, Year, Format string
	Paused                                                          bool
	Unread                                                          int
	Cards                                                           []Card
}

var criteria = search.Criteria
var badCriteria = search.ErrCriteria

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
		err := search.Save(ctx, s.Pool, hide, search.SavedChange{Admin: a.UserID, ID: id, Action: action, Name: name, Filter: f, Revision: r.PostFormValue("revision"), Through: r.PostFormValue("through")})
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

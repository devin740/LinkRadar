package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/jackc/pgx/v5"
)

type savedForm struct {
	ID, Revision int64
	Name         string
	Filter       Filter
}

type savedRow struct {
	savedForm
	Boundary        int64
	Paused, Invalid bool
	Unread, Total   int
	LastMatch       *time.Time
	Cards           []Card
}

type savedPage struct {
	Form            savedForm
	Options         search.SavedOptions
	Rows            []savedRow
	Preview         bool
	Matches         int
	Invalid         bool
	JobState        string
	JobUpdated      *time.Time
	UnknownLanguage bool
}

var validSavedOrigin = search.ValidSavedOrigin
var validSavedLevel = search.ValidSavedLevel

func canSaveSearch(f Filter) bool {
	if f.NativeDHT || f.Engine != "" || !search.SafeKeyword(f.Query) {
		return false
	}
	_, exact := search.LinkQuery(f.Query)
	return !exact
}

// The saved form uses the same names as /search. Parse raw values strictly:
// a typo must never fall back to an unlimited time range or all languages.
func savedFilter(v url.Values) (Filter, error) {
	f := filterFromQuery(v)
	for k, values := range v {
		if len(values) != 1 || len(values[0]) > 1024 {
			return f, search.ErrCriteria
		}
		switch k {
		case "csrf", "name", "through", "id", "revision", "action", "q", "cat", "provider", "check", "days", "origin", "resource_lang", "language", "tag", "level", "genre", "region", "year", "fmt":
		default:
			return f, search.ErrCriteria
		}
	}
	if value := v.Get("days"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 3650 {
			return f, search.ErrCriteria
		}
		f.Days = n
	}
	f.OriginSource = v.Get("origin")
	f.ResourceLanguage = v.Get("resource_lang")
	if lang := v.Get("language"); lang != "" {
		if f.ResourceLanguage != "" && lang != f.ResourceLanguage {
			return f, search.ErrCriteria
		}
		f.ResourceLanguage = lang
	}
	if f.ResourceLanguage == "all" {
		f.ResourceLanguage = ""
	}
	return f, nil
}

func (s *Server) adminSaved(w http.ResponseWriter, r *http.Request) {
	a := r.Context().Value(adminKey{}).(*adminCtx)
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	st := s.st(ctx)
	hide := st.HideAdult
	var page savedPage
	var err error
	bad := func() {
		lang, _ := s.uiLanguage(r)
		http.Error(w, i18n.T(lang, search.ErrCriteria.Error()), http.StatusBadRequest)
	}
	idText := r.URL.Query().Get("edit")
	post := r.Method == http.MethodPost
	if post {
		idText = r.PostFormValue("id")
	}
	if idText != "" {
		if page.Form.ID, err = strconv.ParseInt(idText, 10, 64); err != nil || page.Form.ID <= 0 {
			bad()
			return
		}
	}
	if post {
		action := r.PostFormValue("action")
		if action == "create" || action == "edit" || action == "preview" || action == "resume" {
			if !s.allow(ctx, "saved:"+strconv.Itoa(a.UserID), st.LocalSearchPerMinute, time.Minute) {
				lang, _ := s.uiLanguage(r)
				w.Header().Set("Retry-After", "60")
				http.Error(w, i18n.T(lang, "搜索过于频繁，请稍后再试。"), http.StatusTooManyRequests)
				return
			}
		}
		page.Form.Name = strings.TrimSpace(r.PostFormValue("name"))
		page.Form.Filter, err = savedFilter(r.PostForm)
		if err != nil {
			bad()
			return
		}
		page.Form.Filter.Language = s.displayLanguage(r)
		if action != "preview" {
			err = search.Save(ctx, s.Pool, hide, search.SavedChange{Admin: a.UserID, ID: page.Form.ID,
				Action: action, Name: page.Form.Name, Filter: page.Form.Filter,
				Revision: r.PostFormValue("revision"), Through: r.PostFormValue("through")})
			if err == nil {
				http.Redirect(w, r, "/admin/saved", http.StatusSeeOther)
				return
			}
			if errors.Is(err, pgx.ErrNoRows) {
				bad()
				return
			}
			if !errors.Is(err, search.ErrCriteria) {
				s.fail(w, r, err)
				return
			}
			if action != "create" && action != "edit" {
				bad()
				return
			}
			page.Invalid = true
		}
	}
	page.Options, err = search.LoadSavedOptions(ctx, s.Pool, hide)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page.Rows, err = s.savedRows(ctx, a.UserID, hide, page.Options)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if page.Form.ID != 0 {
		for _, row := range page.Rows {
			if row.ID == page.Form.ID {
				if post {
					if strconv.FormatInt(row.Revision, 10) != r.PostFormValue("revision") {
						bad()
						return
					}
					page.Form.Revision = row.Revision
				} else {
					page.Form = row.savedForm
				}
				break
			}
		}
		if page.Form.Revision == 0 {
			bad()
			return
		}
	}
	if post && !page.Invalid {
		page.Form.Filter, page.Matches, err = search.PreviewSaved(ctx, s.Pool, hide, page.Options, page.Form.Filter)
		if err != nil && !errors.Is(err, search.ErrCriteria) {
			s.fail(w, r, err)
			return
		}
		page.Preview, page.Invalid = err == nil, err != nil
	}
	if len(page.Rows) != 0 {
		err = s.Pool.QueryRow(ctx, `SELECT state,updated_at FROM jobs WHERE kind='saved_matches' ORDER BY id DESC LIMIT 1`).Scan(&page.JobState, &page.JobUpdated)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			s.fail(w, r, err)
			return
		}
	}
	lang := page.Form.Filter.ResourceLanguage
	page.UnknownLanguage = lang != "und" && !search.ValidLanguage(lang)
	if page.Invalid {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
	}
	s.render(w, r, "admin_saved", "保存的搜索", page)
}

func (s *Server) savedRows(ctx context.Context, owner int, hide bool, opts search.SavedOptions) ([]savedRow, error) {
	rows, err := s.Pool.Query(ctx, `SELECT s.id,s.revision,s.name,s.keyword,s.paused,
 coalesce(criteria->>'cat',''),coalesce(criteria->>'provider',''),coalesce(criteria->>'check',''),
 coalesce(criteria->>'origin',''),coalesce(criteria->>'language',''),coalesce((criteria->>'days')::int,0),
 coalesce(criteria->>'tag',''),coalesce(criteria->>'level',''),coalesce(criteria->>'genre',''),
 coalesce(criteria->>'region',''),coalesce(criteria->>'year',''),coalesce(criteria->>'fmt',''),
 stats.total,stats.unread,stats.boundary,stats.latest
 FROM saved_searches s CROSS JOIN LATERAL (
  SELECT count(*) total,count(*) FILTER (WHERE m.notified AND m.unread) unread,
    coalesce(max(m.receipt) FILTER (WHERE m.notified),0) boundary,max(m.matched_at) latest
  FROM saved_matches m JOIN resources r ON r.id=m.resource_id
  WHERE m.subscription=s.id AND m.revision=s.revision AND saved_visible(r,s.criteria,$2)
 ) stats WHERE s.owner=$1 ORDER BY s.id DESC`, owner, hide)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (savedRow, error) {
		var v savedRow
		f := &v.Filter
		err := row.Scan(&v.ID, &v.Revision, &v.Name, &f.Query, &v.Paused, &f.Category, &f.Provider, &f.Check,
			&f.OriginSource, &f.ResourceLanguage, &f.Days, &f.Tag, &f.Level, &f.Genre, &f.Region, &f.Year, &f.Format,
			&v.Total, &v.Unread, &v.Boundary, &v.LastMatch)
		// Surface old malformed rules for correction instead of implying that
		// they are active or silently rerunning a broader query.
		canonical, invalid := opts.Normalize(*f)
		v.Invalid = invalid != nil || canonical.Category != f.Category || canonical.Provider != f.Provider ||
			canonical.Check != f.Check || canonical.OriginSource != f.OriginSource || canonical.ResourceLanguage != f.ResourceLanguage
		return v, err
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		v := &list[i]
		if v.Boundary == 0 {
			continue
		}
		rows, err := s.Pool.Query(ctx, "SELECT "+cardCols+` FROM saved_matches m
 JOIN saved_searches s ON s.id=m.subscription AND s.revision=m.revision
 JOIN resources r ON r.id=m.resource_id JOIN categories c ON c.slug=r.category `+linkSummary+`
 WHERE s.owner=$1 AND s.id=$2 AND m.notified AND saved_visible(r,s.criteria,$3) AND m.receipt<=$4
 ORDER BY m.unread DESC,m.receipt DESC LIMIT 50`, owner, v.ID, hide, v.Boundary)
		if err != nil {
			return nil, err
		}
		v.Cards, err = scanCards(rows)
		if err != nil {
			return nil, err
		}
	}
	return list, nil
}

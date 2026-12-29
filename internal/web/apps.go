package web

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/devin740/LinkRadar/internal/app/store"
	"github.com/devin740/LinkRadar/internal/shop"
)

func (s *Server) storeCatalog(ctx context.Context) ([]shop.App, error) {
	return store.Load(ctx, s.Pool)
}

func (s *Server) availableApps(ctx context.Context) []shop.App {
	apps := cached(s, "shop", 2*time.Minute, s.storeCatalog)
	if apps == nil {
		apps = shop.Bundled
	}
	return apps
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	apps := s.availableApps(ctx)
	if owner := r.PathValue("owner"); owner != "" {
		card := store.Detail(apps, owner+"/"+r.PathValue("repo"))
		if card == nil {
			s.notFound(w, r)
			return
		}
		var present bool
		_ = s.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM repos WHERE lower(full_name)=lower($1) AND NOT is_fork)", card.Repo).Scan(&present)
		s.render(w, r, "apps", card.Name, store.Page{Detail: card, HasRepository: present, Search: r.URL.Query().Get("q")})
		return
	}
	q := r.URL.Query()
	lang, _ := s.uiLanguage(r)
	v := store.Browse(apps, lang, q.Get("os"), q.Get("cat"), q.Get("q"), atoiDefault(q.Get("page"), 1), pageSize(r, 24))
	if v.Total == 0 && safeKeyword(v.Search) && s.allow(ctx, "local:"+s.clientIP(r), s.st(ctx).LocalSearchPerMinute, time.Minute) {
		budget, cancel := context.WithTimeout(ctx, 850*time.Millisecond)
		defer cancel()
		count := func(cat string) string {
			results, err := s.list(budget, Filter{Public: true, Category: cat, Query: v.Search, Language: lang, PerPage: 1})
			if err != nil {
				return ""
			}
			n := strconv.Itoa(results.Total)
			if results.Capped {
				n += "+"
			}
			return n
		}
		v.SoftwareMatches = count("software")
		v.AllMatches = count("")
	}
	s.render(w, r, "apps", "开源软件商店", v)
}

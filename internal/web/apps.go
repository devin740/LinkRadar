package web

import (
	"context"
	"github.com/devin740/LinkRadar/internal/app/store"
	"github.com/devin740/LinkRadar/internal/shop"
	"net/http"
	"time"
)

func (s *Server) storeCatalog(ctx context.Context) ([]shop.App, error) {
	return store.Load(ctx, s.Pool)
}
func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	apps := cached(s, "shop", 2*time.Minute, s.storeCatalog)
	if apps == nil {
		apps = shop.Bundled
	}
	if owner := r.PathValue("owner"); owner != "" {
		card := store.Detail(apps, owner+"/"+r.PathValue("repo"))
		if card == nil {
			s.notFound(w, r)
			return
		}
		s.render(w, r, "apps", card.Name, store.Page{Detail: card})
		return
	}
	q := r.URL.Query()
	lang, _ := s.uiLanguage(r)
	v := store.Browse(apps, lang, q.Get("os"), q.Get("cat"), q.Get("q"), atoiDefault(q.Get("page"), 1), pageSize(r, 24))
	s.render(w, r, "apps", "开源软件商店", v)
}

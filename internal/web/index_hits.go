package web

import (
	"context"
	"github.com/devin740/LinkRadar/internal/app/search"
	"time"
)

type indexHits = search.IndexHits

func (s *Server) indexed(ctx context.Context, f Filter, before time.Time, refPage int, hideAdult, autoPublish, resources bool) *indexHits {
	return search.Indexed(ctx, s.Pool, f, before, refPage, hideAdult, autoPublish, resources)
}

package web

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
)

type desktopReader struct{}

// LocalReadOnly is mounted only by a user-started, loopback-only desktop session.
// There is no fallback to the public router or to browser cookies.
func (s *Server) LocalReadOnly(addr, token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", s.handleMCP)
	mux.HandleFunc("GET /api/v1/search", s.apiSearchV1)
	mux.HandleFunc("GET /api/v1/resources", s.apiResources)
	mux.HandleFunc("GET /api/v1/resources/{id}", s.apiResourceV1)
	mux.HandleFunc("GET /api/v1/categories", s.apiCategoriesV1)
	mux.HandleFunc("GET /feed.xml", s.handleFeed)
	mux.HandleFunc("GET /api/status", s.handleStatusAPI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != addr || r.Header.Get("Origin") != "" || r.Method == "OPTIONS" || r.URL.Query().Has("token") || r.URL.IsAbs() {
			http.Error(w, "forbidden", 403)
			return
		}
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || len(token) < 32 || subtle.ConstantTimeCompare([]byte(key), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", 401)
			return
		}
		req := r.WithContext(context.WithValue(r.Context(), desktopReader{}, true))
		req.Header = http.Header{"Accept-Language": r.Header.Values("Accept-Language")}
		mux.ServeHTTP(w, req)
	})
}

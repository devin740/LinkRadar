package web

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/devin740/LinkRadar/internal/settings"
)

var pageSizes = settings.PageSizes

func pageSize(r *http.Request, fallback int) int {
	raw := r.URL.Query().Get("per_page")
	if raw == "" {
		if c, e := r.Cookie("lr-per-page"); e == nil {
			raw = c.Value
		}
	}
	n, err := strconv.Atoi(raw)
	if err == nil && slices.Contains(pageSizes, n) {
		return n
	}
	if slices.Contains(pageSizes, fallback) {
		return fallback
	}
	return 24
}

func perOptions(_ int) []int { return pageSizes }

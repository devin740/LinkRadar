package web

import (
	"net/http"
	"slices"
	"strconv"
)

var pageSizes = []int{12, 20, 24, 30, 50, 100}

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
	return fallback
}

func perOptions(current int) []int {
	if slices.Contains(pageSizes, current) {
		return pageSizes
	}
	options := append(slices.Clone(pageSizes), current)
	slices.Sort(options)
	return options
}

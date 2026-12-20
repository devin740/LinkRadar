package web

import (
	"net/http"
	"strings"
)

type workspacePaging struct {
	Query, State             string
	Page, Pages, Total, Size int
}

func workbenchPaging(r *http.Request) *workspacePaging {
	if r.Context().Value(workbenchDevice{}) == nil {
		return nil
	}
	q := r.URL.Query()
	state := q.Get("state")
	if state != "enabled" && state != "disabled" {
		state = ""
	}
	return &workspacePaging{Query: strings.TrimSpace(q.Get("q")), State: state, Page: max(1, atoiDefault(q.Get("page"), 1)), Size: pageSize(r, 48)}
}
func (p *workspacePaging) bounds(total int) (int, int) {
	p.Total = total
	p.Pages = max(1, (total+p.Size-1)/p.Size)
	p.Page = min(p.Pages, p.Page)
	first := (p.Page - 1) * p.Size
	return first, min(first+p.Size, total)
}
func (p *workspacePaging) matches(enabled bool, text string) bool {
	return (p.State == "" || enabled == (p.State == "enabled")) && strings.Contains(strings.ToLower(text), strings.ToLower(p.Query))
}

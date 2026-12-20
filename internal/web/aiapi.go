package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/version"
)

// AI access: an MCP server (Model Context Protocol, Streamable HTTP transport, JSON responses)
// at /mcp and plain JSON endpoints under /api/v1, so assistants (Claude, ChatGPT connectors,
// Cursor, scripts) can search the library directly. Read-only, public data only, rate limited
// per client; an optional token (admin setting) restricts access.

type aiResource struct {
	ID          int64       `json:"id"`
	Title       string      `json:"title"`
	Category    string      `json:"category"`
	CategoryNm  string      `json:"category_name"`
	Tags        []string    `json:"tags,omitempty"`
	Size        int64       `json:"size_bytes,omitempty"`
	FirstSeen   time.Time   `json:"first_seen"`
	Updated     time.Time   `json:"updated"`
	Providers   []string    `json:"providers,omitempty"`
	ValidLinks  int         `json:"valid_links"`
	Page        string      `json:"page"`
	Description string      `json:"description,omitempty"`
	Links       []aiLink    `json:"links,omitempty"`
	Sources     []aiSource  `json:"sources,omitempty"`
	Meta        interface{} `json:"meta,omitempty"`
}

type aiLink struct {
	Platform  string     `json:"platform"`
	URL       string     `json:"url"`
	Code      string     `json:"code,omitempty"`
	Check     string     `json:"check_state"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
}

type aiSource struct {
	Name string `json:"name"`
	Page string `json:"page,omitempty"`
}

func (s *Server) publicURL(r *http.Request, path string) string {
	if r.Context().Value(desktopReader{}) == true {
		if id, ok := strings.CutPrefix(path, "/r/"); ok {
			path = "/api/v1/resources/" + id
		}
		return "http://" + r.Host + path
	}
	if s.Cfg.PublicURL != "" {
		return strings.TrimRight(s.Cfg.PublicURL, "/") + path
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host + path
}

func (s *Server) aiAllowed(w http.ResponseWriter, r *http.Request) bool {
	st := s.st(r.Context())
	local := r.Context().Value(desktopReader{}) == true
	if !local && !st.AIEnabled {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "AI access is disabled on this instance"})
		return false
	}
	if !local && st.AIToken != "" {
		tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			tok = r.URL.Query().Get("token")
		}
		if strings.TrimSpace(tok) != st.AIToken {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "token required"})
			return false
		}
	}
	if !s.allow(r.Context(), "ai:"+s.clientIP(r), 120, time.Minute) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate limited (120 requests per minute)"})
		return false
	}
	return true
}

func (s *Server) aiSearch(ctx context.Context, r *http.Request, query, category, provider string, days, limit int) ([]aiResource, int, error) {
	lang := s.displayLanguage(r)
	f := Filter{Language: lang, Query: query, Category: category, Provider: provider, Days: days, PerPage: max(1, min(limit, 50)), Page: 1, Public: true}
	if query == "" {
		f.Sort = "new"
	}
	l, err := s.list(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	out := make([]aiResource, 0, len(l.Cards))
	for _, c := range l.Cards {
		out = append(out, aiResource{ID: c.ID, Title: c.Title, Category: c.Category, CategoryNm: c.CategoryName, Tags: c.Tags, Size: c.Size,
			FirstSeen: c.FirstSeen, Updated: c.Updated, Providers: c.Providers, ValidLinks: c.Valid, Page: s.publicURL(r, fmt.Sprintf("/r/%d", c.ID))})
	}
	return out, l.Total, nil
}

func (s *Server) aiResourceDetail(ctx context.Context, r *http.Request, id int64) (*aiResource, error) {
	v, err := s.loadResource(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.Status != "published" || (v.Category == "adult" && s.st(ctx).HideAdult) {
		return nil, pgx.ErrNoRows
	}
	a := &aiResource{ID: v.ID, Title: v.Title, Category: v.Category, CategoryNm: v.CategoryName, Tags: v.Tags, Size: v.Meta.Size,
		FirstSeen: v.FirstSeen, Updated: v.Updated, Page: s.publicURL(r, fmt.Sprintf("/r/%d", v.ID)), Description: v.Description}
	if v.Meta.Year > 0 || v.Meta.FilesCount > 0 {
		a.Meta = map[string]int{"year": v.Meta.Year, "files": v.Meta.FilesCount}
	}
	for _, l := range v.Links {
		if l.Status != "active" {
			continue
		}
		a.Links = append(a.Links, aiLink{Platform: linkid.ProviderNames[l.Provider], URL: l.URL, Code: l.Code, Check: l.CheckState, CheckedAt: l.CheckedAt})
		if l.CheckState == "valid" {
			a.ValidLinks++
		}
	}
	v.publicOccurrences()
	for _, o := range v.Occurrences {
		src := aiSource{Name: o.SourceName}
		if o.PageIsWeb {
			src.Page = o.PageURL
		}
		a.Sources = append(a.Sources, src)
	}
	return a, nil
}

// ---------------- JSON endpoints ----------------

func (s *Server) apiSearchV1(w http.ResponseWriter, r *http.Request) {
	if !s.aiAllowed(w, r) {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	days, _ := strconv.Atoi(q.Get("days"))
	items, total, err := s.aiSearch(r.Context(), r, strings.TrimSpace(q.Get("q")), q.Get("category"), q.Get("provider"), days, cmpInt(limit, 20))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "query failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": items})
}

func (s *Server) apiResourceV1(w http.ResponseWriter, r *http.Request) {
	if !s.aiAllowed(w, r) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	a, err := s.aiResourceDetail(r.Context(), r, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) apiCategoriesV1(w http.ResponseWriter, r *http.Request) {
	if !s.aiAllowed(w, r) {
		return
	}
	cats, _ := s.publicCategories(r.Context())
	writeJSON(w, http.StatusOK, cats)
}

func cmpInt(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

// ---------------- MCP ----------------

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var mcpTools = []map[string]any{
	{"name": "search_resources", "title": "Search resources",
		"description": "Search the LinkRadar library of netdisk shares (Baidu, Quark, Aliyun, …), magnet links, ed2k and direct downloads by keyword. " +
			"Returns titles, categories, platforms and whether links were verified. Leave query empty to list the newest resources. " +
			"Use get_resource for the actual links and extraction codes.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"query":    map[string]any{"type": "string", "description": "Keywords, e.g. a movie, software or course name (Chinese or English)."},
			"category": map[string]any{"type": "string", "description": "Optional category slug from list_categories, e.g. movie, tv, software, windows, course, book."},
			"provider": map[string]any{"type": "string", "description": "Optional platform: baidu, quark, aliyun, xunlei, uc, tianyi, 115, 123, lanzou, magnet, ed2k, direct."},
			"days":     map[string]any{"type": "integer", "description": "Only resources updated within this many days."},
			"limit":    map[string]any{"type": "integer", "description": "Results to return (1-50, default 10)."},
		}}},
	{"name": "get_resource", "title": "Get resource links",
		"description": "Get one resource with all its share links, extraction codes, link-check results and the pages they were found on.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"id"}, "properties": map[string]any{
			"id": map[string]any{"type": "integer", "description": "Resource id from search_resources."}}}},
	{"name": "list_categories", "title": "List categories",
		"description": "List resource categories (two levels) with how many resources each holds.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}},
	{"name": "search_sites", "title": "Search websites",
		"description": "Search the directory of websites the crawler has found and classified (resource sites, tools, forums, …).",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"query":          map[string]any{"type": "string", "description": "Name, domain or topic."},
			"resources_only": map[string]any{"type": "boolean", "description": "Only websites where netdisk/magnet links were found."},
			"limit":          map[string]any{"type": "integer", "description": "1-50, default 10."},
		}}},
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "this MCP server answers POST requests (Streamable HTTP, JSON responses)"})
		return
	}
	if !s.aiAllowed(w, r) {
		return
	}
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&raw); err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{-32700, "parse error"}})
		return
	}
	var reqs []rpcReq
	batch := len(raw) > 0 && raw[0] == '['
	if batch {
		if json.Unmarshal(raw, &reqs) != nil {
			writeJSON(w, http.StatusBadRequest, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{-32600, "invalid request"}})
			return
		}
	} else {
		var one rpcReq
		if json.Unmarshal(raw, &one) != nil {
			writeJSON(w, http.StatusBadRequest, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{-32600, "invalid request"}})
			return
		}
		reqs = []rpcReq{one}
	}
	var out []rpcResp
	for _, q := range reqs {
		if len(q.ID) == 0 { // notification (e.g. notifications/initialized): no response
			continue
		}
		res, e := s.mcpCall(r, q)
		resp := rpcResp{JSONRPC: "2.0", ID: q.ID, Result: res, Error: e}
		out = append(out, resp)
	}
	if len(out) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if batch {
		writeJSON(w, http.StatusOK, out)
		return
	}
	writeJSON(w, http.StatusOK, out[0])
}

func (s *Server) mcpCall(r *http.Request, q rpcReq) (any, *rpcErr) {
	ctx := r.Context()
	switch q.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(q.Params, &p)
		pv := p.ProtocolVersion
		if pv == "" {
			pv = "2025-06-18"
		}
		return map[string]any{
			"protocolVersion": pv,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "LinkRadar", "title": s.st(ctx).SiteName, "version": version.Version},
			"instructions": "LinkRadar indexes public netdisk share links, magnet/ed2k links and direct downloads collected from the web. " +
				"Search with search_resources, then call get_resource for links and extraction codes. Link checks are facts with a time, not guarantees.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpTools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(q.Params, &p) != nil {
			return nil, &rpcErr{-32602, "invalid params"}
		}
		data, err := s.mcpTool(ctx, r, p.Name, p.Arguments)
		if errors.Is(err, errUnknownTool) {
			return nil, &rpcErr{-32602, "unknown tool: " + p.Name}
		}
		if err != nil {
			return map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": err.Error()}}}, nil
		}
		b, _ := json.MarshalIndent(data, "", " ")
		return map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}, "structuredContent": map[string]any{"result": data}}, nil
	}
	return nil, &rpcErr{-32601, "method not found: " + q.Method}
}

var errUnknownTool = errors.New("unknown tool")

func (s *Server) mcpTool(ctx context.Context, r *http.Request, name string, args json.RawMessage) (any, error) {
	var a struct {
		Query         string `json:"query"`
		Category      string `json:"category"`
		Provider      string `json:"provider"`
		Days          int    `json:"days"`
		Limit         int    `json:"limit"`
		ID            int64  `json:"id"`
		ResourcesOnly bool   `json:"resources_only"`
	}
	_ = json.Unmarshal(args, &a)
	switch name {
	case "search_resources":
		items, total, err := s.aiSearch(ctx, r, strings.TrimSpace(a.Query), a.Category, a.Provider, a.Days, cmpInt(a.Limit, 10))
		if err != nil {
			return nil, errors.New("search failed")
		}
		return map[string]any{"total": total, "items": items, "note": "Results come from this instance's library; the website also searches netdisk engines live."}, nil
	case "get_resource":
		v, err := s.aiResourceDetail(ctx, r, a.ID)
		if err != nil {
			return nil, fmt.Errorf("resource %d not found", a.ID)
		}
		return v, nil
	case "list_categories":
		cats, err := s.publicCategories(ctx)
		return cats, err
	case "search_sites":
		l, err := s.siteList(ctx, SiteFilter{Query: strings.TrimSpace(a.Query), Resource: a.ResourcesOnly, Page: 1, Public: true})
		if err != nil {
			return nil, errors.New("search failed")
		}
		type site struct {
			Name, URL, Category, Description string
			ResourceLinks                    int
		}
		var out []site
		for i, c := range l.Cards {
			if i >= max(1, min(cmpInt(a.Limit, 10), 50)) {
				break
			}
			out = append(out, site{c.Title, c.URL, c.CategoryName, c.Description, c.ResourceLinks})
		}
		return map[string]any{"total": l.Total, "sites": out}, nil
	}
	return nil, errUnknownTool
}

func (s *Server) handleAIPage(w http.ResponseWriter, r *http.Request) {
	st := s.st(r.Context())
	s.render(w, r, "ai", "AI 接入", map[string]any{"Enabled": st.AIEnabled, "NeedToken": st.AIToken != "",
		"MCP": s.publicURL(r, "/mcp"), "API": s.publicURL(r, "/api/v1/search"), "Name": st.SiteName})
}

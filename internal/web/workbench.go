package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/devin740/LinkRadar/internal/clientapi"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/sources"
)

// A private dispatcher, not an HTTP listener. Each controller is explicitly
// selected. Browser login, cookies, service APIs and internal ingestion are
// never delegated. Device authentication and permission checks precede dispatch.
type workbenchDevice struct{}
type nativeInstance struct{}

func isNative(ctx context.Context) bool { return ctx.Value(nativeInstance{}) == true }

type workspaceResponse struct {
	header   http.Header
	body     bytes.Buffer
	status   int
	rejected string
}

// Keep the submitted form on validation errors. Plain browser submissions
// retain their redirect and flash message.
func rejectFlash(w http.ResponseWriter, r *http.Request, back, msg string) {
	if res, ok := w.(*workspaceResponse); ok {
		res.status = 422
		res.rejected = msg
		return
	}
	if r.Header.Get("X-LinkRadar-Settings") == "section" && (r.URL.Path == "/admin/collect" || r.URL.Path == "/admin/settings") {
		http.Error(w, msg, http.StatusUnprocessableEntity)
		return
	}
	redirectFlash(w, r, back, msg)
}

func (w *workspaceResponse) Header() http.Header  { return w.header }
func (w *workspaceResponse) WriteHeader(code int) { w.status = code }
func (w *workspaceResponse) Write(data []byte) (int, error) {
	if w.body.Len()+len(data) > 6<<20 {
		w.status = 413
		return 0, io.ErrShortBuffer
	}
	return w.body.Write(data)
}

func workspaceURL(route string) (*url.URL, bool) {
	if len(route) > 8192 || !strings.HasPrefix(route, "/") || strings.HasPrefix(route, "//") {
		return nil, false
	}
	u, e := url.Parse(route)
	if e != nil || u.IsAbs() || u.Host != "" || u.User != nil || path.Clean(u.Path) != u.Path || strings.ContainsAny(u.Path, "\\%\x00\r\n") || strings.Contains(strings.ToLower(u.RawPath), "%2f") {
		return nil, false
	}
	return u, true
}

func (s *Server) Workbench(local bool) clientapi.Workbench {
	if local && s.Pool != nil {
		s.restoreDashboard(context.Background())
		go s.warm()
	}
	mux := http.NewServeMux()
	views := map[string]http.HandlerFunc{
		"/icon/{kind}/{id}": s.handleIcon, "/sites": s.handleSites, "/sites/{id}": s.handleSite, "/code": s.handleCode, "/code/rank": s.handleCode, "/code/{owner}/{repo}": s.handleRepo,
		"/r/{id}": s.handleResource, "/c/{slug}": s.handleCategory, "/status": s.handleStatusPage,
		"/admin": s.adminDashboard, "/admin/resources": s.adminResources, "/admin/resources/{id}": s.adminResource,
		"/admin/categories": s.adminCategories, "/admin/sites": s.adminSites, "/admin/collect": s.adminCollect, "/admin/add-site": s.addSite,
		"/admin/registry": s.adminRegistry, "/admin/sources": s.adminSources, "/admin/sources/{id}": s.adminSource, "/admin/jobs": s.adminJobs,
		"/admin/runs/{id}": s.adminRun, "/admin/integrations": s.adminIntegrations, "/admin/events": s.adminEvents,
		"/admin/settings": s.adminSettings, "/admin/backups": s.adminBackups,
	}
	if !local {
		views["/ai"] = s.handleAIPage
	}
	for p, h := range views {
		mux.HandleFunc("GET "+p, h)
	}
	writes := map[string]http.HandlerFunc{
		"/r/{id}/feedback":      s.resourceFeedback,
		"/admin/resources/{id}": s.adminResourceUpdate, "/admin/resources/{id}/split": s.adminResourceSplit,
		"/admin/resources/bulk": s.adminResourcesBulk, "/admin/links/{id}": s.adminLinkUpdate,
		"/admin/categories": s.adminCategoriesUpdate, "/admin/sites": s.adminSitesUpdate,
		"/admin/collect": s.adminCollectUpdate, "/admin/add-site": s.addSite, "/admin/sources": s.adminSourceCreate,
		"/admin/sources/{id}": s.workspaceSourceUpdate, "/admin/sources/{id}/action": s.adminSourceAction,
		"/admin/jobs/{id}/action": s.adminJobAction, "/admin/staged/retry": s.adminStagedRetry,
		"/admin/settings": s.adminSettingsUpdate,
		"/admin/backups":  s.adminBackupsUpdate, "/admin/preferences": s.workspacePreference,
	}
	for p, h := range writes {
		mux.HandleFunc("POST "+p, h)
	}
	return func(ctx context.Context, c wire.Command, apply, full bool, device, host string) (wire.Page, int) {
		fail := func(code int, msg string) (wire.Page, int) { return wire.Page{Message: msg}, code }
		if device == "" || apply && !full {
			return fail(403, "需要管理权限")
		}
		target, ok := workspaceURL(c.Route)
		if !ok || len(c.Fields) > 1024 || !apply && len(c.Fields) > 0 || apply && target.RawQuery != "" {
			return fail(400, "无效操作")
		}
		values := url.Values{}
		for _, field := range c.Fields {
			if field.Key == "" || len(field.Key) > 128 || field.Key == "csrf" || strings.ContainsRune(field.Value, 0) {
				return fail(400, "无效字段")
			}
			values.Add(field.Key, field.Value)
		}
		ctx = context.WithValue(ctx, nativeInstance{}, local)
		ctx = context.WithValue(ctx, workbenchDevice{}, device)
		section := values.Get("section")
		if local && apply && target.Path == "/admin/settings" && section == "ai" {
			return fail(403, "本机模式不提供对外服务")
		}
		if apply && target.Path == "/admin/registry" {
			return s.workspaceRegistry(ctx, values)
		}
		msg := ""
		for attempt := 0; attempt < 3; attempt++ {
			admin := target.Path == "/admin" || strings.HasPrefix(target.Path, "/admin/")
			if admin && !full {
				return fail(403, "需要工作台管理权限")
			}
			method := "GET"
			if apply {
				method = "POST"
			}
			req, err := http.NewRequestWithContext(ctx, method, target.RequestURI(), strings.NewReader(values.Encode()))
			if err != nil {
				return fail(400, "无效地址")
			}
			req.Host = host
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if i18n.Valid(c.Locale) {
				req.AddCookie(&http.Cookie{Name: "lr-lang", Value: c.Locale})
			}
			req.AddCookie(&http.Cookie{Name: "lr-guided", Value: "1"})
			if _, pattern := mux.Handler(req); pattern == "" {
				return fail(404, "当前实例不支持此操作")
			}
			res := &workspaceResponse{header: make(http.Header), status: 200}
			iconRequest := !apply && strings.HasPrefix(target.Path, "/icon/")
			if iconRequest && (s.icons == nil || local && s.st(ctx).DesktopNetworkPaused) {
				return wire.Page{}, 200
			}
			mux.ServeHTTP(res, req)
			if iconRequest {
				if res.status == 200 && strings.HasPrefix(res.header.Get("Content-Type"), "image/") && res.body.Len() <= 256<<10 {
					return wire.Page{Icon: "data:" + res.header.Get("Content-Type") + ";base64," + base64.StdEncoding.EncodeToString(res.body.Bytes())}, 200
				}
				return wire.Page{}, 200
			}
			if res.status == 422 && res.rejected != "" {
				return fail(422, res.rejected)
			}
			if apply {
				s.invalidate("")
				s.Settings.Invalidate()
			}
			if res.status >= 300 && res.status < 400 {
				next, ok := workspaceURL(res.Header().Get("Location"))
				if !ok {
					return fail(400, "无效的返回路径")
				}
				q := next.Query()
				if m := q.Get("flash"); m != "" {
					msg = m
				}
				q.Del("flash")
				if apply && (next.Path == "/admin/categories" || next.Path == "/admin/collect") {
					if back, ok := workspaceURL(values.Get("_view")); ok && back.Path == next.Path {
						for _, k := range []string{"q", "page", "per_page", "state"} {
							if v := back.Query().Get(k); v != "" {
								q.Set(k, v)
							}
						}
					}
				}
				next.RawQuery = q.Encode()
				target, apply, values = next, false, nil
				continue
			}
			if res.status != 200 {
				if res.status == 404 {
					return fail(404, "记录不存在或功能未启用")
				}
				if res.status == 413 {
					return fail(413, "内容过大，请缩小筛选范围")
				}
				return fail(res.status, "操作未完成，请检查输入与当前状态")
			}
			controls, err := workspaceControls(&res.body, target, local, full)
			if err != nil {
				return fail(503, "无法读取工作台数据")
			}
			if !local && target.Path == "/admin/settings" {
				saved := s.st(ctx).UILanguage
				if i18n.Valid(saved) {
					for i, c := range controls {
						if c.Role == "option" && c.Parent >= 0 && controls[c.Parent].Name == "ui" {
							controls[i].Checked = c.Value == saved
						}
					}
				}
			}
			return wire.Page{Route: target.String(), Message: msg, Controls: controls}, 200
		}
		return fail(409, "页面已变化，请重新打开")
	}
}

func (s *Server) workspacePreference(w http.ResponseWriter, r *http.Request) {
	if r.PostFormValue("discovery_only") == "1" {
		change := r.PostFormValue("guide_dht")
		if isNative(r.Context()) || s.Cfg.DemoMode || !sources.NativeDHTEnabled() || (change != "on" && change != "off") {
			http.Error(w, "DHT unavailable", http.StatusForbidden)
			return
		}
		if s.setDiscoveryDHT(w, r, change, adminName(r)) {
			redirectFlash(w, r, "/admin/settings#collection", "已保存")
		}
		return
	}
	display := r.FormValue("display")
	if !validLanguage(display) {
		http.Error(w, "invalid language", 400)
		return
	}
	st := s.Settings.Get(r.Context())
	fields := []string{"resource_language", "collection_language", "guided"}
	if !isNative(r.Context()) && r.PostForm.Has("ui") {
		fields = append(fields, "ui_language")
		ui := r.FormValue("ui")
		if !i18n.Valid(ui) {
			rejectFlash(w, r, "/admin/settings#preferences", "无效的界面语言")
			return
		}
		st.UILanguage = ui
	}
	st.ResourceLanguage, st.CollectionLanguage, st.Guided = display, display, true
	if _, err := s.Settings.SaveFields(r.Context(), st, fields...); err != nil {
		http.Error(w, "save", 500)
		return
	}
	redirectFlash(w, r, "/admin/settings#preferences", "已保存")
}

// Only non-secret adapter options can be edited as JSON. In particular a
// token, proxy credential or external search grant never makes this round trip.
var adapterKeys = map[string]bool{
	"category_hint": true, "title_selector": true, "content_selector": true, "url_pattern": true,
	"max_depth": true, "site_pages": true, "queue_cap": true, "run_minutes": true,
	"resource_site_pages": true, "resource_max_depth": true, "candidate_pages": true, "candidate_max_depth": true,
	"recrawl_hours": true, "resource_recrawl_hours": true, "new_hosts_per_page": true,
	"no_render": true, "topics_per_run": true, "topic_language": true,
	"max_pages": true, "max_items": true, "language": true, "category": true, "host": true,
}

func safeOptions(raw string) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &m) != nil || m == nil {
		return nil, false
	}
	for k, v := range m {
		if !adapterKeys[k] || len(v) == 0 || v[0] == '{' || v[0] == '[' {
			delete(m, k)
		}
	}
	return m, true
}
func (s *Server) workspaceSourceUpdate(w http.ResponseWriter, r *http.Request) {
	raw := r.FormValue("config")
	allowed, ok := safeOptions(raw)
	var fields map[string]json.RawMessage
	if !ok || json.Unmarshal([]byte(raw), &fields) != nil || len(fields) != len(allowed) {
		http.Error(w, "invalid options", 400)
		return
	}
	s.adminSourceUpdate(w, r)
}

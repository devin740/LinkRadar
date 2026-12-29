package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/jackc/pgx/v5"
)

func (l LinkView) DOI() string {
	u, err := url.Parse(l.URL)
	if err == nil && (strings.EqualFold(u.Hostname(), "doi.org") || strings.EqualFold(u.Hostname(), "dx.doi.org")) && strings.HasPrefix(u.Path, "/10.") && strings.Count(u.Path, "/") >= 2 {
		return strings.TrimPrefix(u.Path, "/")
	}
	return ""
}

func (l LinkView) FlathubPage() string {
	if l.Provider != linkid.Direct {
		return ""
	}
	return linkid.FlathubPage(l.URL)
}

func (v ResourceView) HasFileSizes() bool {
	for _, f := range v.Meta.Files {
		if f.Size > 0 {
			return true
		}
	}
	return false
}

func (l LinkView) Action(category string) string {
	if l.Provider == "steam" {
		return "访问网站"
	}
	if l.Provider != linkid.Direct && !linkid.IsLandingPage(l.Provider) && linkid.ProviderNames[l.Provider] != "" && l.DOI() == "" {
		return "打开分享页"
	}
	u, err := url.Parse(l.URL)
	if err == nil {
		switch strings.ToLower(u.Hostname()) {
		case "flathub.org", "www.flathub.org", "snapcraft.io":
			return "查看安装方式"
		case "github.com", "gitlab.com", "codeberg.org":
			if len(strings.Split(strings.Trim(u.Path, "/"), "/")) == 2 {
				return "查看代码仓库"
			}
		}
	}
	switch category {
	case "paper", "thesis":
		return "查看论文原文"
	case "course", "tutorial", "lecture", "mooc":
		return "访问课程"
	case "software", "os-image", "app", "driver":
		return "查看下载"
	case "ebook", "book", "techbook", "novel":
		return "查看电子书"
	}
	return "访问原始页面"
}

func (v ResourceView) ActionCategory() string {
	switch v.ParentCategory {
	case "course", "software", "book":
		return v.ParentCategory
	}
	return v.Category
}

func (v ResourceView) CopyLinks() string {
	var links []string
	for _, l := range v.Links {
		if l.CheckState != "invalid" && l.URL != "" {
			links = append(links, l.URL)
		}
	}
	if len(links) < 2 {
		return ""
	}
	return strings.Join(links, "\n")
}

func (v ResourceView) Similar() string {
	words := strings.Fields(v.Title)
	if len(words) == 0 {
		return ""
	}
	key := strings.Join(words[:min(len(words), 3)], " ")
	if first, _, found := strings.Cut(v.Title, " · "); found && strings.TrimSpace(first) != "" {
		key = strings.TrimSpace(first)
	}
	if chars := []rune(key); len(chars) > 20 {
		key = string(chars[:20])
	}
	if safeKeyword(key) && !localOnly(key) {
		return key
	}
	return ""
}

// Reports are untrusted, never an instruction to change the resource. Only
// accept fixed reasons and keep the existing moderation and event history.
func (s *Server) resourceFeedback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !sameOrigin(r) || s.Cfg.DemoMode {
		http.Error(w, "Forbidden", 403)
		return
	}
	if !s.allow(ctx, "feedback:"+s.clientIP(r), 8, time.Minute) {
		w.WriteHeader(429)
		s.render(w, r, "error", "请求过于频繁", map[string]string{"Message": "请求过于频繁，请稍后再试。"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	reasons := map[string]string{"category": "分类错误", "invalid": "链接失效", "quality": "内容质量", "sensitive": "敏感内容"}
	reason := r.PostFormValue("reason")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || reasons[reason] == "" {
		http.Error(w, "Invalid report", 400)
		return
	}
	v, err := s.loadResource(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (v.Status != "published" || v.hiddenFromPublic(s.st(ctx).HideAdult)) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO events(level,kind,message,data) VALUES ('info','resource_feedback',$1,jsonb_build_object('resource_id',$2::bigint,'reason',$3::text))`, reasons[reason], id, reason)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/r/%d?reported=1#feedback", id), http.StatusSeeOther)
}

// Only identifiers are kept on the device. Check current publication and
// visibility rules before displaying a bookmark or recent visit on Home.
func (s *Server) personalTitles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	if !sameOrigin(r) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !s.allow(ctx, "personal:"+s.clientIP(r), 60, time.Minute) {
		w.WriteHeader(429)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.ParseForm() != nil || len(r.PostForm["id"]) > 100 {
		w.WriteHeader(400)
		return
	}
	ids := make([]int64, 0, len(r.PostForm["id"]))
	for _, raw := range r.PostForm["id"] {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	rows, err := s.Pool.Query(ctx, `SELECT r.id::text,r.title FROM resources r WHERE id=ANY($1) AND r.status='published' AND resource_content_visible(r,true)`, ids)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer rows.Close()
	titles := map[string]string{}
	for rows.Next() {
		var key, title string
		if rows.Scan(&key, &title) != nil {
			w.WriteHeader(503)
			return
		}
		if classify.TitleRating(title) == "" {
			titles[key] = title
		}
	}
	if rows.Err() != nil {
		w.WriteHeader(503)
		return
	}
	writeJSON(w, 200, titles)
}

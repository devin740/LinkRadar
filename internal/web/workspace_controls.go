package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"

	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"golang.org/x/net/html"
)

// Project only first-party, locally rendered templates to native controls.
// There is deliberately no generic tag, CSS, markup, image, script, or URL
// fetch operation in the wire model. All user data stays text.
func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}
func present(n *html.Node, k string) bool {
	for _, a := range n.Attr {
		if a.Key == k {
			return true
		}
	}
	return false
}
func words(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	if n.Type != html.ElementNode || n.Data == "svg" || n.Data == "script" || n.Data == "style" {
		return ""
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(words(c))
	}
	return b.String()
}

func semanticStyle(n *html.Node) string {
	classes := strings.Fields(attr(n, "class"))
	if n.Data == "a" && attr(n, "aria-current") != "" && attr(n, "aria-current") != "false" {
		return "active"
	}
	// Keep structural roles even when a meter or badge has a severity class.
	for _, k := range classes {
		if k == "gauge" || k == "live-badge" || k == "disk-alert" {
			return k
		}
	}
	for _, k := range classes {
		switch k {
		case "active", "primary", "btn-primary", "danger", "bad", "warn", "ok", "ok-badge":
			return k
		}
	}
	for _, k := range classes {
		switch k {
		case "seed-grid", "seed-filters", "seed-head", "seed-line", "seed-positive", "seed-label", "seed-pages", "seed-search", "seed-note", "seed-stage", "pref-state", "pref-fold", "pref-head", "pref-tools", "pref-warning", "pref-progress", "detail-tools":
			return k
		case "console", "console-main", "console-head", "console-rate", "console-cols", "console-col", "console-side", "live-badge", "feed", "feed-text", "feed-sub", "run", "spinner", "gauges-row", "gauge", "gauge-ring", "gauge-label", "gauge-sub", "side-facts", "sf", "sf-ico", "disk-alert":
			return k
		case "kv", "lr-breakdown", "overall", "o-title", "o-sub", "hc-kpis", "hc-kpi", "hc-kl", "hc-cols", "hc-x", "hbars", "hb-label", "hb-value", "kpis", "kpi", "k-label", "k-value", "k-foot", "panel", "panel-head", "panel-body", "hint", "muted", "small", "faint", "sub", "switch-row", "switch", "actions", "stack", "grid-form", "form-grid", "inline", "inline-row", "wide", "filters", "tabs", "bulk-bar", "row", "page-head", "section-head", "badge", "tag", "num", "banner", "board-tabs", "rank-list", "board-project", "board-row", "facet-row", "facet-chips", "dir-side", "dir-layout", "code-switch", "dir-main", "sort-tabs", "project-tags", "history-axis", "chip", "code-activity", "grid-3", "grid-2", "table-wrap", "empty", "section", "facts", "check-inline", "slug", "pager", "page-size", "tags", "uri", "pre", "page-links", "link-head", "grid-main-side", "detail-title", "source-health", "info-list", "kpi-label", "kpi-value", "kpi-sub", "rank", "repo-metrics", "check", "catalog-head", "mini-sites", "site-head", "notice":
			return k
		}
	}
	return ""
}

func workspaceControls(body io.Reader, base *url.URL, local, full bool) ([]wire.Control, error) {
	doc, err := html.ParseWithOptions(body, html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, err
	}
	var main *html.Node
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.Data == "main" {
			main = n
			break
		}
	}
	if main == nil {
		return nil, errors.New("missing view")
	}
	const max = 44000
	out := make([]wire.Control, 0, 256)
	add := func(c wire.Control) int { out = append(out, c); return len(out) - 1 }
	var walk func(*html.Node, int, int)
	walk = func(n *html.Node, parent, depth int) {
		if len(out) >= max || depth > 56 {
			return
		}
		if n.Type == html.TextNode {
			if text := strings.Join(strings.Fields(n.Data), " "); text != "" {
				add(wire.Control{Parent: parent, Role: "text", Text: text})
			}
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		if present(n, "data-pref-finder") || n.Data == "span" && present(n, "data-paused") && present(n, "hidden") {
			return
		}
		// Web toggles these hidden series with app.js. Send the already
		// localized labels and aggregate counts, never the page script.
		if n.Data == "section" && strings.Contains(" "+attr(n, "class")+" ", " lr-times ") {
			box := add(wire.Control{Role: "series", Parent: parent})
			for child := range n.Descendants() {
				switch child.Data {
				case "h2":
					out[box].Text = words(child)
				case "option":
					add(wire.Control{Parent: box, Role: "points", Name: attr(child, "value"), Text: words(child), Value: attr(child, "data-hours"), Hint: attr(child, "data-days")})
				case "ol":
					var labels []string
					for t := range child.Descendants() {
						if t.Data == "time" {
							labels = append(labels, words(t))
						}
					}
					add(wire.Control{Parent: box, Role: "axis", Name: attr(child, "data-window"), Value: strings.Join(labels, "|")})
				}
			}
			return
		}
		if n.Data == "span" && strings.Contains(" "+attr(n, "class")+" ", " lr-avatar ") {
			for child := range n.Descendants() {
				if child.Data == "img" {
					src := attr(child, "src")
					if strings.HasPrefix(src, "/icon/site/") || strings.HasPrefix(src, "/icon/repo/") {
						add(wire.Control{Parent: parent, Role: "avatar", Text: words(n), Target: src})
						return
					}
				}
			}
		}
		id := attr(n, "id")
		if local && base.Path == "/admin/backups" && n.Data == "section" && strings.Contains(words(n), "scripts/restore.sh") {
			return
		}
		if local && base.Path == "/admin/settings" && n.Data == "label" {
			for t := range n.Descendants() {
				if t.Data == "select" && attr(t, "name") == "ui" {
					return
				}
			}
		}
		switch attr(n, "class") {
		case "hc-y", "hc-grid", "hc-tip":
			return
		case "spark":
			for t := range n.Descendants() {
				if t.Data == "polyline" {
					add(wire.Control{Role: "trend", Parent: parent, Value: attr(t, "points"), Text: attr(n, "aria-label")})
					return
				}
			}
		case "hb-fill":
			add(wire.Control{Role: "meter", Parent: parent, Value: strings.TrimSuffix(strings.TrimPrefix(attr(n, "style"), "width:"), "%")})
			return
		}
		if tip := attr(n, "data-tip"); tip != "" && strings.HasPrefix(attr(n, "class"), "hc-col") {
			add(wire.Control{Role: "hour", Parent: parent, Text: tip})
			return
		}
		if local && base.Path == "/admin/settings" && id == "ai" {
			return
		}
		c := wire.Control{Parent: parent, Style: semanticStyle(n), Hint: attr(n, "title"), Confirm: attr(n, "data-confirm")}
		name := attr(n, "name")
		if c.Hint == "" {
			c.Hint = attr(n, "aria-label")
		}
		switch n.Data {
		case "script", "style", "svg", "img", "iframe", "link", "object", "embed", "video", "audio", "meta", "template", "canvas":
			return
		case "form":
			c.Role = "form"
			if strings.EqualFold(attr(n, "method"), "post") {
				c.Value = "apply"
			}
			c.Target = attr(n, "action")
			if c.Target == "" {
				c.Target = base.Path
			}
			if _, ok := workspaceURL(c.Target); !ok || c.Value != "" && !full {
				return
			}
		case "input", "textarea", "select":
			if name == "csrf" || (name == "" && attr(n, "data-select-all") == "") {
				return
			}
			c.Role = n.Data
			c.Name = name
			c.Value = attr(n, "value")
			c.Required = present(n, "required")
			c.Disabled = present(n, "disabled")
			c.Checked = present(n, "checked")
			c.Min = attr(n, "min")
			c.Max = attr(n, "max")
			c.Step = attr(n, "step")
			if v := attr(n, "pattern"); v == "[a-z][a-z0-9_-]{1,30}" {
				c.Pattern = `[a-z][a-z0-9_\-]{1,30}`
			}
			if local && (base.Path == "/admin/collect" || base.Path == "/admin/sources/webcrawl") {
				switch name {
				case "max_concurrency", "concurrency":
					c.Min, c.Max = "1", "32"
				case "pages_per_run", "page_budget":
					c.Min, c.Max = "1", "3000"
				}
			}
			c.Text = attr(n, "placeholder")
			if n.Data == "textarea" {
				c.Value = words(n)
				if name == "config" {
					opts, ok := safeOptions(c.Value)
					if !ok {
						c.Disabled = true
						c.Value = ""
					} else {
						v, _ := json.MarshalIndent(opts, "", "  ")
						c.Value = string(v)
					}
				}
			}
			if n.Data == "input" {
				switch k := attr(n, "type"); k {
				case "checkbox", "number", "hidden", "radio", "password", "url", "search", "date", "text", "email":
					c.Style = k
				default:
					c.Style = "text"
				}
				if c.Style == "checkbox" || c.Style == "radio" {
					if !present(n, "value") {
						c.Value = "on"
					}
					c.Target = attr(n, "data-select-all")
				}
				if c.Style == "password" || name == "ai_token" || name == "token" || name == "proxy_url" {
					c.Style = "password"
					if name == "ai_token" && c.Value != "" {
						c.Text = "已设置，留空保留"
					}
					c.Value = ""
				}
			}
		case "option":
			c.Role = "option"
			c.Text = strings.TrimSpace(words(n))
			c.Value = attr(n, "value")
			if !present(n, "value") {
				c.Value = c.Text
			}
			c.Checked = present(n, "selected")
			c.Disabled = present(n, "disabled")
		case "button":
			c.Name = name
			c.Value = attr(n, "value")
			c.Text = strings.TrimSpace(words(n))
			c.Disabled = present(n, "disabled")
			if c.Text == "" {
				c.Text = c.Hint
			}
			if present(n, "data-copy") {
				c.Role = "copy"
				c.Value = attr(n, "data-copy")
			} else if attr(n, "type") != "button" {
				c.Role = "submit"
			} else {
				return
			}
		case "a":
			href := attr(n, "href")
			u, e := url.Parse(href)
			if e == nil && u.User == nil && href != "" {
				if u.IsAbs() && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" {
					c.Role = "external"
					c.Target = u.String()
				} else if !u.IsAbs() && u.Host == "" {
					next := base.ResolveReference(u)
					if _, ok := workspaceURL(next.String()); ok && (!strings.HasPrefix(next.Path, "/admin") || full) {
						c.Target = next.String()
						if strings.HasPrefix(href, "#") {
							c.Target = href
						}
						c.Role = "link"
					}
				}
			}
			if c.Role == "" {
				c.Role = "inline"
			}
		case "h1", "h2", "h3", "h4", "h5":
			c.Role = "heading"
			c.Value = n.Data
		case "table":
			c.Role = "table"
		case "tr":
			c.Role = "record"
		case "td", "th":
			c.Role = "cell"
			c.Checked = n.Data == "th"
			c.Max = attr(n, "colspan")
		case "label":
			c.Role = "label"
			if present(n, "data-sitemap-only") {
				c.Style = "sitemap-only"
			}
			if attr(n, "class") == "live-dot" {
				return
			}
		case "details":
			c.Role = "details"
			c.Checked = present(n, "open")
		case "summary":
			c.Role = "summary"
		case "pre":
			c.Role = "code"
			c.Text = words(n)
		case "br", "hr":
			c.Role = "break"
		case "b", "strong":
			c.Role = "bold"
		case "span", "small", "em", "time", "code", "i", "mark", "kbd", "abbr":
			c.Role = "inline"
			if n.Data == "small" && c.Style == "" {
				c.Style = "small"
			}
		case "p", "ul", "ol", "li", "dl", "dt", "dd", "article", "section", "nav", "div", "footer", "header", "aside", "fieldset", "figure", "figcaption":
			c.Role = "group"
		}
		if c.Style == "gauge" {
			c.Value = strings.TrimPrefix(attr(n, "style"), "--p:")
		}
		if c.Style == "gauge" || c.Style == "live-badge" {
			for _, k := range strings.Fields(attr(n, "class")) {
				switch k {
				case "good", "warn", "bad", "idle":
					c.Name = k
				}
			}
		}
		if id != "" && c.Role == "group" {
			c.Name = id
		}

		if c.Role != "" {
			parent = add(c)
			if c.Role == "submit" || c.Role == "copy" || c.Role == "code" || c.Role == "textarea" || c.Role == "option" || c.Role == "input" {
				return
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, parent, depth+1)
		}
	}
	for child := main.FirstChild; child != nil; child = child.NextSibling {
		walk(child, -1, 0)
	}
	if len(out) >= max {
		return nil, errors.New("view too large")
	}
	return out, nil
}

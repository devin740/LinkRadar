package crawler

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// Catalog pages often only render an ItemList on the client. Read declared
// list members, never arbitrary script strings, contexts, affiliate or @id
// references. Pass every member through the ordinary frontier limits.
func catalogTargets(base *url.URL, doc *goquery.Document) *goquery.Selection {
	links := &goquery.Selection{}
	if base == nil {
		return links
	}
	nodes, budget := 0, 256<<10
	seen := make(map[string]bool)
	emit := func(raw string) {
		if len(raw) > 2048 || len(seen) >= 60 || strings.HasPrefix(raw, "#") {
			return
		}
		dest := Normalize(base, raw)
		u, e := url.Parse(dest)
		if e != nil || u.User != nil || dest == "" || dest == base.String() || !strings.EqualFold(u.Host, base.Host) || u.Scheme != base.Scheme || seen[dest] {
			return
		}
		for key := range u.Query() {
			switch strings.ToLower(key) {
			case "session", "token", "key", "signature", "sid", "filter", "sort", "order", "calendar", "redirect", "return", "next":
				return
			}
		}
		seen[dest] = true
		a := &html.Node{Type: html.ElementNode, Data: "link", Attr: []html.Attribute{{Key: "href", Val: dest}, {Key: "rel", Val: "item"}}}
		links.Nodes = append(links.Nodes, a)
	}
	var walk func(any, int, bool)
	walk = func(v any, depth int, item bool) {
		if nodes >= 384 || depth > 7 || len(seen) >= 60 {
			return
		}
		nodes++
		switch obj := v.(type) {
		case []any:
			for _, child := range obj {
				walk(child, depth+1, item)
				if nodes >= 384 || len(seen) >= 60 {
					break
				}
			}
		case map[string]any:
			if item {
				if raw, ok := obj["url"].(string); ok {
					emit(raw)
				}
				if child, ok := obj["item"]; ok {
					walk(child, depth+1, true)
				}
			}
			for _, key := range []string{"@graph", "mainEntity", "itemListElement", "hasPart"} {
				if child, ok := obj[key]; ok {
					walk(child, depth+1, key == "itemListElement" || key == "hasPart")
				}
			}
		case string:
			if item {
				emit(obj)
			}
		}
	}
	doc.Find(`script[type="application/ld+json"]`).EachWithBreak(func(i int, x *goquery.Selection) bool {
		if i >= 12 || nodes >= 384 || len(seen) >= 60 {
			return false
		}
		raw := x.Text()
		budget -= len(raw)
		if budget < 0 {
			return false
		}
		var obj any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			walk(obj, 0, false)
		}
		return true
	})
	return links
}

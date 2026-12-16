package crawler

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// Some open data and software catalogues expose the actual files only in
// schema.org JSON-LD. Never execute scripts, fetch contexts or follow @id.
func addDistributions(found []linkid.Found, base *url.URL, doc *goquery.Document, probes ...attachmentProbe) []linkid.Found {
	scripts := doc.Find("script[type='application/ld+json']")
	if scripts.Length() == 0 || base == nil {
		return found
	}
	seen := make(map[string]bool, len(found))
	for _, f := range found {
		seen[f.Link.Provider+"|"+f.Link.Identity] = true
	}
	budget, nodes, added := 512<<10, 0, 0
	var visit func(any, string, int)
	visit = func(v any, title string, depth int) {
		nodes++
		if depth > 8 || nodes > 512 || added >= 60 {
			return
		}
		switch x := v.(type) {
		case []any:
			for _, entry := range x {
				if nodes >= 512 || added >= 60 {
					break
				}
				visit(entry, title, depth+1)
			}
		case map[string]any:
			if name, ok := x["name"].(string); ok && strings.TrimSpace(name) != "" && len(name) <= 600 {
				title = squash(name)
			}
			for _, key := range []string{"contentUrl", "downloadUrl", "downloadURL"} {
				raw, _ := x[key].(string)
				raw = strings.TrimSpace(raw)
				if raw == "" || len(raw) > 4096 || strings.HasPrefix(raw, "#") || added >= 60 {
					continue
				}
				u, err := base.Parse(raw)
				if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
					continue
				}
				evidence := "jsonld_distribution"
				l, err := linkid.Parse(u.String())
				if err != nil && len(probes) > 0 {
					if att, ok := verifiedAttachment(base, u, title, probes[0]); ok {
						l, err = att, nil
						evidence = "verified_distribution"
					}
				}
				if err != nil {
					continue
				}
				id := l.Provider + "|" + l.Identity
				if seen[id] {
					continue
				}
				seen[id] = true
				added++
				found = append(found, linkid.Found{Link: l, Row: -added, RowTitle: title, Label: title, Evidence: evidence})
			}
			for _, key := range []string{"@graph", "mainEntity", "distribution", "encoding", "associatedMedia", "hasPart", "itemListElement", "item"} {
				if child, ok := x[key]; ok {
					visit(child, title, depth+1)
				}
			}
		}
	}
	scripts.EachWithBreak(func(i int, script *goquery.Selection) bool {
		if i >= 16 || nodes >= 512 || added >= 60 {
			return false
		}
		raw := script.Text()
		budget -= len(raw)
		if budget < 0 {
			return false
		}
		var root any
		if json.Unmarshal([]byte(raw), &root) == nil {
			visit(root, "", 0)
		}
		return true
	})
	return found
}

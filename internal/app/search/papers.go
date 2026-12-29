package search

import "fmt"

// The initial sort reads only the source identifier and timestamp. Keeping
// peer-to-peer discoveries behind publisher records also protects the first
// window during a large DHT import. Explicit date sorts retain strict dates.
func paperBrowse(f Filter) bool {
	return f.Public && f.BrowseCategory && f.Category == "paper" && f.Query == "" &&
		f.TaskID == "" && (f.Sort == "" || f.Sort == "language" || f.Sort == "relevance")
}

// Use verified link identities, not a free-text mention of DOI or arXiv.
// This expression runs on a bounded set, never on an entire catalogue.
const paperEvidence = `CASE
 WHEN EXISTS (SELECT FROM resource_links a WHERE a.resource_id=r.id AND a.status='active'
   AND a.check_state<>'invalid' AND a.provider IN ('doi','arxiv','hal','acl','jmlr','pmlr','europepmc')) THEN 3
 WHEN r.meta->>'upstream_type' IN ('release:paper','arxiv') THEN 2
 WHEN char_length(trim(r.title))<6 OR lower(r.title) ~ '^(update[0-9]*|untitled|unknown|[a-f0-9]{16,})$' THEN 0
 ELSE 1 END DESC, `

func paperWindow(f Filter, page int, where string, arg func(any) string) string {
	pages := max(1, 600/f.PerPage)
	offset := (page - 1) / pages * pages * f.PerPage
	within := (page - 1) % pages * f.PerPage
	recent := `SELECT r.id FROM resources r WHERE ` + where + `
 ORDER BY (r.origin_source IN ('dht','native-dht')),r.created_at DESC,r.id DESC` + fmt.Sprintf(" LIMIT %d OFFSET %d", pages*f.PerPage, offset)
	lang := f.ResourceLanguage
	if lang == "" {
		lang = f.Language
	}
	priority := paperEvidence
	if lang != "" && lang != "und" {
		// For example, a Chinese title is immediately legible to a visitor
		// even if both it and an English title have a Chinese journal hint.
		priority += titleLanguageOrder(lang, arg)
		if f.ResourceLanguage == "" {
			priority += languageOrder("", lang, arg)
		}
	}
	priority += "r.created_at DESC,r.id DESC"
	return "SELECT r.id,row_number() over (ORDER BY " + priority + ") pos FROM (" + recent +
		") ids JOIN resources r ON r.id=ids.id ORDER BY " + priority + fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, within)
}

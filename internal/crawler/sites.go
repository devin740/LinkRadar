package crawler

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// SiteClassifier classifies websites with the rule engine and the site_rules table.
type SiteClassifier struct {
	mu  sync.RWMutex
	eng *classify.Engine
}

// Load (re)reads the website rules.
func (sc *SiteClassifier) Load(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `SELECT id, category, kind, pattern, weight FROM site_rules WHERE enabled`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var rules []classify.Rule
	for rows.Next() {
		var r classify.Rule
		var w float32
		if err := rows.Scan(&r.ID, &r.Category, &r.Kind, &r.Pattern, &w); err != nil {
			return err
		}
		r.Weight = float64(w)
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	tree := map[string]string{}
	trows, err := pool.Query(ctx, `SELECT slug, parent FROM site_categories WHERE parent IS NOT NULL`)
	if err != nil {
		return err
	}
	for trows.Next() {
		var c, p string
		if trows.Scan(&c, &p) == nil {
			tree[c] = p
		}
	}
	trows.Close()
	sc.mu.Lock()
	sc.eng = classify.NewSiteEngine(rules, tree)
	sc.mu.Unlock()
	return nil
}

// Version is the current rule-set version (stored with each classification).
func (sc *SiteClassifier) Version() string {
	sc.mu.RLock()
	defer sc.mu.RUnlock()
	if sc.eng == nil {
		return ""
	}
	return sc.eng.Version()
}

// Classify returns the category, confidence and evidence for a website.
func (sc *SiteClassifier) Classify(title, desc, keywords, host string, hints []string) (string, float64, []byte) {
	sc.mu.RLock()
	eng := sc.eng
	sc.mu.RUnlock()
	if eng == nil {
		return classify.Uncategorized, 0, []byte("{}")
	}
	r := eng.Classify(classify.Input{Title: title, Description: strings.TrimSpace(desc + " " + keywords + " " + host), SourceHints: hints})
	ev, _ := json.Marshal(map[string]any{"scores": r.Scores, "matches": r.Evidence, "best_guess": r.BestGuess, "version": r.Version})
	return r.Category, r.Confidence, ev
}

// ensureSite returns the website row of u, creating it when new.
func (c *Crawler) ensureSite(ctx context.Context, u *url.URL, from string) (int64, bool, error) {
	host := HostKey(u)
	var id int64
	err := c.Pool.QueryRow(ctx, `INSERT INTO sites (host, url, discovered_from) VALUES ($1,$2,$3) ON CONFLICT (host) DO NOTHING RETURNING id`,
		host, HomeURL(u), from).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if err != pgx.ErrNoRows {
		return 0, false, err
	}
	err = c.Pool.QueryRow(ctx, `SELECT id FROM sites WHERE host=$1`, host).Scan(&id)
	return id, false, err
}

func (c *Crawler) siteByID(ctx context.Context, id int64) (siteInfo, error) {
	s := siteInfo{ID: id}
	// sites.pages_queued is a lifetime statistic. Charge the current window for
	// outstanding work and recently admitted URLs, including failed ones.
	err := c.Pool.QueryRow(ctx, `SELECT category, resource_pages, (
		SELECT count(*) FROM crawl_frontier f WHERE f.host=s.host AND f.site_id=s.id AND NOT f.is_home
		AND (f.state IN ('queued','running') OR f.created_at>now() -
			(CASE WHEN s.resource_pages>0 THEN $2::int ELSE $3::int END)::int * interval '1 hour')
		), manual_locks,coalesce(lang,'') FROM sites s WHERE id=$1`, id, max(c.Cfg.ResourceRecrawlHours, 1), max(c.Cfg.RecrawlHours, 1)).
		Scan(&s.Category, &s.ResourcePages, &s.PagesQueued, &s.Locks, &s.Lang)
	return s, err
}

func locked(locks []string, f string) bool {
	for _, l := range locks {
		if l == f {
			return true
		}
	}
	return false
}

// reclassifySite classifies a website again from what is stored (e.g. once it is known to
// publish resource links).
func (c *Crawler) reclassifySite(ctx context.Context, id int64, host string) {
	if c.Classify == nil {
		return
	}
	var title, desc, kw string
	var resPages int
	var locks []string
	if err := c.Pool.QueryRow(ctx, `SELECT title, description, keywords, resource_pages, manual_locks FROM sites WHERE id=$1`, id).
		Scan(&title, &desc, &kw, &resPages, &locks); err != nil || locked(locks, "category") || title == "" {
		return
	}
	hints := TLDHints(host)
	if resPages > 0 {
		hints = append(hints, "has_resource_links")
	}
	cat, conf, ev := c.Classify.Classify(title, desc, kw, host, hints)
	if cat == classify.Uncategorized {
		// no rule decides: the websites it links to and that link to it usually share its
		// kind (resource sites link to resource sites); portals are left out (they link to
		// everything)
		if gc, share := c.graphCategory(ctx, id); gc != "" {
			cat, conf = gc, 0.3*share
			ev, _ = json.Marshal(map[string]any{"link_graph": gc, "share": share, "version": c.Classify.Version()})
		}
	}
	_, _ = c.Pool.Exec(ctx, `UPDATE sites SET category=$2, category_confidence=$3, category_evidence=$4, tags=$5, updated_at=now()
		WHERE id=$1 AND NOT ('category' = ANY(manual_locks))`, id, cat, conf, ev, siteTags(kw, title))
}

// graphCategory returns the top-level category shared by most classified neighbours of a
// website (at least 3 neighbours, at least 60% agreeing).
func (c *Crawler) graphCategory(ctx context.Context, id int64) (string, float64) {
	rows, err := c.Pool.Query(ctx, `SELECT coalesce(sc.parent, n.category), count(*) FROM site_links l
		JOIN sites n ON n.id = CASE WHEN l.from_site=$1 THEN l.to_site ELSE l.from_site END
		LEFT JOIN site_categories sc ON sc.slug = n.category
		WHERE (l.from_site=$1 OR l.to_site=$1) AND n.status='ok' AND n.category NOT IN ('uncategorized','portal')
		AND coalesce(n.category_evidence->>'link_graph','') = ''
		GROUP BY 1 ORDER BY 2 DESC`, id)
	if err != nil {
		return "", 0
	}
	defer rows.Close()
	best, total, top := "", 0, 0
	for rows.Next() {
		var cat string
		var n int
		if rows.Scan(&cat, &n) != nil {
			continue
		}
		if best == "" {
			best, top = cat, n
		}
		total += n
	}
	if total < 3 || float64(top)/float64(total) < 0.6 {
		return "", 0
	}
	return best, float64(top) / float64(total)
}

var genericSiteTags = map[string]bool{"of": true, "or": true, "to": true, "on": true, "in": true, "the": true, "and": true, "for": true, "by": true, "with": true, "from": true, "com": true, "www": true, "http": true, "https": true, "en": true}

// siteTags turns a site's meta keywords into a few short tags.
func siteTags(keywords, title string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, k := range strings.FieldsFunc(keywords, func(r rune) bool {
		return r == ',' || r == '，' || r == '|' || r == '、' || r == ';' || r == '；' || r == ' ' || r == '/'
	}) {
		k = strings.TrimSpace(k)
		n := len([]rune(k))
		if n < 2 || n > 12 || genericSiteTags[strings.ToLower(k)] || seen[strings.ToLower(k)] || strings.EqualFold(k, title) {
			continue
		}
		seen[strings.ToLower(k)] = true
		out = append(out, k)
		if len(out) == 6 {
			break
		}
	}
	return out
}

// updateSite stores what the home page says about the website and classifies it.
func (c *Crawler) updateSite(ctx context.Context, s *siteInfo, it item, m pageMeta, status int) error {
	title := m.SiteName
	if title == "" || len([]rune(m.Title)) <= 40 && m.Title != "" {
		title = m.Title
	}
	title = cut(title, 120)
	desc := m.Description
	if desc == "" {
		desc = cut(m.Text, 200)
	}
	desc = cut(desc, 400)
	hints := TLDHints(it.Host)
	if s.ResourcePages > 0 {
		hints = append(hints, "has_resource_links")
	}
	cat, conf := s.Category, 0.0
	ev := []byte("{}")
	if c.Classify != nil && !locked(s.Locks, "category") {
		cat, conf, ev = c.Classify.Classify(title, desc, m.Keywords, it.Host, hints)
		s.Category = cat
	}
	recrawl := time.Duration(c.Cfg.RecrawlHours) * time.Hour
	if s.ResourcePages > 0 {
		recrawl = time.Duration(c.Cfg.ResourceRecrawlHours) * time.Hour
	}
	tt := textsearch.DocTokens(title + " " + it.Host + " " + m.Keywords)
	dt := textsearch.DocTokens(desc)
	if tt == nil {
		tt = []string{}
	}
	if dt == nil {
		dt = []string{}
	}
	_, err := c.Pool.Exec(ctx, `UPDATE sites SET title=$2, description=$3, icon_url=$14, keywords=$4, lang=$5, tags=$13,
			category = CASE WHEN 'category' = ANY(manual_locks) THEN category ELSE $6 END,
			category_confidence = CASE WHEN 'category' = ANY(manual_locks) THEN category_confidence ELSE $7 END,
			category_evidence = $8,
			status = CASE WHEN 'status' = ANY(manual_locks) THEN status ELSE 'ok' END,
			http_status=$9, error='', next_crawl_at = now() + $10 * interval '1 second', updated_at=now(),
			search_tsv = setweight(array_to_tsvector($11::text[]), 'A') || setweight(array_to_tsvector($12::text[]), 'B')
		WHERE id=$1`, s.ID, title, desc, cut(m.Keywords, 300), cut(m.Lang, 20), cat, conf, ev, status, int(recrawl.Seconds()), tt, dt, siteTags(m.Keywords, title), cut(m.Icon, 1000))
	return err
}

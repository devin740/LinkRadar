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

// Classify a bounded batch using a consistent set of source fields.
// Check updated_at at write time so an intervening crawl or manual change wins.
func (c *Crawler) reclassifySites(ctx context.Context, ids []int64) error {
	if c.Classify == nil || len(ids) == 0 {
		return nil
	}
	type input struct {
		id                          int64
		host, title, desc, keywords string
		pages                       int
		updated                     time.Time
		category                    string
		confidence                  float64
		evidence                    []byte
	}
	rows, err := c.Pool.Query(ctx, `SELECT id,host,title,description,keywords,resource_pages,updated_at
 FROM sites WHERE id=ANY($1) AND title<>'' AND NOT ('category'=ANY(manual_locks)) ORDER BY id`, ids)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*input, error) {
		v := new(input)
		err := row.Scan(&v.id, &v.host, &v.title, &v.desc, &v.keywords, &v.pages, &v.updated)
		return v, err
	})
	if err != nil {
		return err
	}
	unresolved := map[int64]*input{}
	var pending []int64
	for _, v := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		hints := TLDHints(v.host)
		if v.pages > 0 {
			hints = append(hints, "has_resource_links")
		}
		v.category, v.confidence, v.evidence = c.Classify.Classify(v.title, v.desc, v.keywords, v.host, hints)
		if v.category == classify.Uncategorized {
			unresolved[v.id] = v
			pending = append(pending, v.id)
		}
	}
	if len(pending) > 0 {
		// Reciprocal links count as a single neighbour. Never propagate a
		// propagated or portal category. At least three votes and 60% agreement.
		rows, err := c.Pool.Query(ctx, `WITH edges AS (
       SELECT from_site AS id,to_site AS neighbour FROM site_links WHERE from_site=ANY($1)
       UNION SELECT to_site,from_site FROM site_links WHERE to_site=ANY($1)
    ), votes AS (
       SELECT e.id,coalesce(sc.parent,n.category) AS category,
              count(*)::float8/sum(count(*)) OVER (PARTITION BY e.id) AS share,
              sum(count(*)) OVER (PARTITION BY e.id) AS total
       FROM edges e JOIN sites n ON n.id=e.neighbour
       LEFT JOIN site_categories sc ON sc.slug=n.category
       WHERE n.id<>e.id AND n.status='ok' AND n.category NOT IN ('uncategorized','portal')
         AND coalesce(n.category_evidence->>'link_graph','')=''
       GROUP BY 1,2
    ) SELECT id,category,share FROM votes WHERE total>=3 AND share>=0.6`, pending)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var category string
			var share float64
			if err := rows.Scan(&id, &category, &share); err != nil {
				rows.Close()
				return err
			}
			v := unresolved[id]
			v.category, v.confidence = category, 0.3*share
			v.evidence, _ = json.Marshal(map[string]any{"link_graph": category, "share": share, "version": c.Classify.Version()})
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	batch := &pgx.Batch{}
	for _, v := range items {
		// Older crawls accepted default server pages and domain parking
		// adverts as normal sites. Let a future successful crawl restore
		// them. Keep evidence-bearing sites and manual decisions intact.
		if kind := placeholderKind(v.title); kind != "" && v.pages == 0 {
			batch.Queue(`UPDATE sites SET status=$2,error=$3,updated_at=now()
               WHERE id=$1 AND updated_at=$4 AND status='ok' AND resource_links=0
               AND NOT (manual_locks && ARRAY['category','status'])`, v.id, kind, "placeholder: "+kind, v.updated)
			continue
		}
		batch.Queue(`UPDATE sites SET category=$2,category_confidence=$3,category_evidence=$4,tags=$5,updated_at=now()
       WHERE id=$1 AND updated_at=$6 AND NOT ('category'=ANY(manual_locks))`, v.id, v.category, v.confidence, v.evidence, siteTags(v.keywords, v.title), v.updated)
	}
	if batch.Len() == 0 {
		return nil
	}
	return c.Pool.SendBatch(ctx, batch).Close()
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

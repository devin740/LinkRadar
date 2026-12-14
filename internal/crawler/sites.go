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
	sc.mu.Lock()
	sc.eng = classify.NewEngine(rules)
	sc.mu.Unlock()
	return nil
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
	err := c.Pool.QueryRow(ctx, `SELECT category, resource_pages, pages_queued, manual_locks FROM sites WHERE id=$1`, id).
		Scan(&s.Category, &s.ResourcePages, &s.PagesQueued, &s.Locks)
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
	_, _ = c.Pool.Exec(ctx, `UPDATE sites SET category=$2, category_confidence=$3, category_evidence=$4, updated_at=now()
		WHERE id=$1 AND NOT ('category' = ANY(manual_locks))`, id, cat, conf, ev)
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
	_, err := c.Pool.Exec(ctx, `UPDATE sites SET title=$2, description=$3, keywords=$4, lang=$5,
			category = CASE WHEN 'category' = ANY(manual_locks) THEN category ELSE $6 END,
			category_confidence = CASE WHEN 'category' = ANY(manual_locks) THEN category_confidence ELSE $7 END,
			category_evidence = $8,
			status = CASE WHEN 'status' = ANY(manual_locks) THEN status ELSE 'ok' END,
			http_status=$9, error='', next_crawl_at = now() + $10 * interval '1 second', updated_at=now(),
			search_tsv = setweight(array_to_tsvector($11::text[]), 'A') || setweight(array_to_tsvector($12::text[]), 'B')
		WHERE id=$1`, s.ID, title, desc, cut(m.Keywords, 300), cut(m.Lang, 20), cat, conf, ev, status, int(recrawl.Seconds()), tt, dt)
	return err
}

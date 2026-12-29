package search

import (
	"context"
	"crypto/sha256"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
)

var placeholder = regexp.MustCompile(`(?i)^(?:old|sleep|new folder|unknown|untitled|sample|update[ ._-]*[0-9]*|未命名(?:资源|文件夹)?|新建文件夹|[a-f0-9]{16,})(?:[.](?:zip|rar|torrent))?$`)

func readableTitle(title string) bool {
	t := strings.TrimSpace(title)
	if t == "" || placeholder.MatchString(t) || strings.HasPrefix(t, "magnet:") || strings.Contains(t, "://") {
		return false
	}
	letters, run, maxRun := 0, 0, 0
	var previous rune
	for _, r := range t {
		if unicode.IsLetter(r) {
			letters++
		}
		if r != previous {
			run = 0
			previous = r
		}
		run++
		maxRun = max(maxRun, run)
	}
	return letters >= 2 && maxRun < 12
}

type preview struct {
	id            int64
	source        string
	quality, turn int
}

// The curated collector uses one source ID for many unrelated publishers.
// Preserve that distinction without exposing origin URLs in public HTML.
func previewSource(source, key, provider string) string {
	if u, err := url.Parse(key); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
		return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	}
	if source != "" {
		return source
	}
	return provider
}

// The live feed and both home lists often classify the same hundreds of
// titles and descriptions within seconds. Reuse only the deterministic text
// check. Status, visibility, link state and language come from the current
// transaction every time. Keep a bounded set of digests, never the text.
type previewDigest [4][sha256.Size]byte
type previewCheck struct {
	sync.Mutex
	key     previewDigest
	allowed bool
}

var previewChecks [2048]previewCheck

func previewTextAllowed(id int64, title, kind, filename, summary string) bool {
	key := previewDigest{sha256.Sum256([]byte(title)), sha256.Sum256([]byte(kind)),
		sha256.Sum256([]byte(filename)), sha256.Sum256([]byte(summary))}
	slot := &previewChecks[uint64(id)%uint64(len(previewChecks))]
	slot.Lock()
	defer slot.Unlock()
	if slot.key != key {
		slot.allowed = readableTitle(title) && cardRating(title, kind, filename) == "" && classify.TitleRating(summary) == ""
		slot.key = key
	}
	return slot.allowed
}

// Always opt in to the stricter recommendation policy, even if explicit
// adult searches are allowed. Never scan the entire library when a DHT burst
// fills the recent window. The per-topic fallback uses resources_browse_recent.
func (l *Listing) homeIDs(ctx context.Context, tx pgx.Tx) ([]int64, error) {
	f := l.Filter
	date := "created_at"
	if f.Sort == "updated" {
		date = "content_updated_at"
	}
	lang := textsearch.PreferredLanguage("", f.Language)
	rows, err := tx.Query(ctx, `WITH recent AS MATERIALIZED (
 SELECT id, origin_source, `+date+` AS stamp FROM resources
 WHERE status='published' ORDER BY `+date+` DESC LIMIT 2400
), candidate AS (
 (SELECT id FROM recent WHERE origin_source NOT IN ('dht','native-dht') ORDER BY stamp DESC,id DESC LIMIT 300)
 UNION
 SELECT t.id FROM categories c CROSS JOIN LATERAL (
  -- Expose the fixed ceiling to the planner. A computed LIMIT alone
  -- can make PostgreSQL scan all resources and languages for a preview.
  SELECT id FROM (
   SELECT id, created_at FROM resources WHERE category=c.slug AND status='published' AND created_at > now()-interval '7 days'
   ORDER BY created_at DESC, id DESC LIMIT 32
  ) topic ORDER BY created_at DESC, id DESC LIMIT (SELECT CASE WHEN count(*) < 30 THEN 32 ELSE 8 END
    FROM recent WHERE origin_source NOT IN ('native-dht','dht'))
 ) t WHERE c.slug <> 'adult'
)
 SELECT r.id, r.title, r.category, r.origin_source, r.origin_key, left(r.description,400),
 coalesce(r.meta->>'upstream_type',''),coalesce(r.meta->>'upstream',''),
 coalesce(nullif(r.meta->'file_profile'->>'representative',''),r.meta->'files'->0->>'path',''),
 coalesce(m.provider,''), coalesce(m.verified,false), coalesce(m.magnet_only,false),
 coalesce(rl.codes @> ARRAY[$1::text],false)
 FROM candidate t JOIN resources r ON r.id=t.id
 LEFT JOIN resource_languages rl ON rl.resource_id=r.id
 CROSS JOIN LATERAL (
  SELECT min(provider) provider, bool_or(check_state='valid') verified,
         bool_and(provider='magnet') magnet_only, bool_and(check_state='invalid') dead
  FROM resource_links WHERE resource_id=r.id AND status='active'
 ) m
 WHERE r.category <> 'adult' AND r.origin_source NOT IN ('dht','native-dht')
 AND NOT EXISTS(SELECT FROM resource_content_flags x WHERE x.resource_id=r.id)
 AND NOT coalesce(m.dead,false)
 ORDER BY r.`+date+` DESC,r.id DESC`, lang)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []preview
	for rows.Next() {
		var id int64
		var title, category, source, key, summary, kind, upstream, filename, provider string
		var verified, magnetOnly, local bool
		if err := rows.Scan(&id, &title, &category, &source, &key, &summary, &kind, &upstream, &filename, &provider, &verified, &magnetOnly, &local); err != nil {
			return nil, err
		}
		// A verified torrent dictionary alone does not establish a reliable
		// publisher or safe contents. It remains available via normal search.
		if magnetOnly || upstream == "native-dht" || !previewTextAllowed(id, title, kind, filename, summary) {
			continue
		}
		quality := 0
		if strings.HasPrefix(kind, "release:") || scholarlyProvider(provider) {
			quality += 4
		}
		if verified {
			quality += 2
		}
		if local {
			quality++
		}
		if category == "uncategorized" || provider == "" {
			quality--
		}
		candidates = append(candidates, preview{id: id, source: previewSource(source, key, provider), quality: quality})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Rank within each publisher first. Interleave their first selections,
	// then seconds and so on. A small single-source library still fills.
	slices.SortStableFunc(candidates, func(a, b preview) int { return b.quality - a.quality })
	counts := map[string]int{}
	for i := range candidates {
		c := &candidates[i]
		c.turn = counts[c.source]
		counts[c.source]++
	}
	slices.SortStableFunc(candidates, func(a, b preview) int { return a.turn - b.turn })
	ids := make([]int64, 0, len(candidates))
	for _, c := range candidates {
		ids = append(ids, c.id)
	}
	return ids, nil
}

func scholarlyProvider(provider string) bool {
	switch provider {
	case "doi", "arxiv", "europepmc", "acl", "hal", "pmlr", "jmlr":
		return true
	}
	return false
}

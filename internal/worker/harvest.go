package worker

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Keyword harvesting: the "netsearch" source searches a few keywords per run on all enabled
// aggregate-search engines and files every
// result through the normal ingest pipeline. Keywords come from three places, each with its
// own revisit interval:
//
//	hot    users' searches (search_queries), revisited every 6 hours while popular
//	title  names of works recently collected from the crawled sites, searched once a week
//	       to find the same work on other netdisks
//	seed   built-in topic words (and operator-added "manual" ones), revisited daily

//go:embed topics.json
var topicPack []byte

type topicSpec struct{ language, category string }

var topics, packVersion = loadPack(topicPack)

func loadPack(b []byte) (map[string]topicSpec, int) {
	var pack struct {
		Version   int
		Languages map[string]map[string][]string
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pack); err != nil || pack.Version < 1 || !json.Valid(b) {
		panic("invalid embedded topic pack")
	}
	out := map[string]topicSpec{}
	keys := map[string]bool{}
	for lang, groups := range pack.Languages {
		if !slices.Contains(strings.Fields("global en ja zh de ko es fr it pt ru th"), lang) {
			panic("invalid topic language")
		}
		for cat, words := range groups {
			if !slices.Contains(strings.Fields("all video software game course music dataset book code document"), cat) {
				panic("invalid topic category")
			}
			for _, kw := range words {
				key := topicKey(kw)
				if key == "" || len(kw) > 160 || keys[key] || textsearch.SensitiveKeyword(kw) {
					panic("invalid or duplicate topic")
				}
				keys[key] = true
				out[kw] = topicSpec{lang, cat}
			}
		}
	}
	return out, pack.Version
}

func (rt *Runtime) seedHarvestTopics(ctx context.Context) {
	for _, kw := range slices.Sorted(maps.Keys(topics)) {
		t := topics[kw]
		_, err := rt.Pool.Exec(ctx, `INSERT INTO harvest_topics(query_key,keyword,origin,pack_version,lang,category)
 VALUES ($1,$2,'seed',$3,$4,$5) ON CONFLICT(query_key) DO UPDATE SET
 pack_version=excluded.pack_version,lang=excluded.lang,category=excluded.category
 WHERE (harvest_topics.origin='seed' OR harvest_topics.prior_origin='seed') AND harvest_topics.pack_version<excluded.pack_version`, topicKey(kw), kw, packVersion, t.language, t.category)
		if err != nil {
			slog.Warn("seed topic pack", "err", err)
			return
		}
	}
}

func topicKey(kw string) string { return strings.Join(strings.Fields(textsearch.Normalize(kw)), " ") }

// refreshHarvestTopics adds new hot searches and names of newly collected works.
func (rt *Runtime) refreshHarvestTopics(ctx context.Context, manual []string) {
	var keys = []string{}
	for _, kw := range manual {
		keys = append(keys, topicKey(kw))
	}
	_, _ = rt.Pool.Exec(ctx, `DELETE FROM harvest_topics WHERE origin='manual' AND prior_origin IS NULL AND NOT(query_key=ANY($1))`, keys)
	_, _ = rt.Pool.Exec(ctx, `UPDATE harvest_topics SET origin=prior_origin,prior_origin=null WHERE origin='manual' AND prior_origin IS NOT NULL AND NOT(query_key=ANY($1))`, keys)
	for _, kw := range manual {
		_, _ = rt.Pool.Exec(ctx, `INSERT INTO harvest_topics (query_key, keyword, origin) VALUES ($1,$2,'manual')
			ON CONFLICT (query_key) DO UPDATE SET prior_origin=case when harvest_topics.origin='manual' then harvest_topics.prior_origin else harvest_topics.origin end,origin='manual', enabled=true`, topicKey(kw), kw)
	}
	st := rt.Settings.Get(ctx)
	if st.ReuseSearches && st.ShowHotSearches {
		_, _ = rt.Pool.Exec(ctx, `INSERT INTO harvest_topics(query_key,keyword,origin) SELECT query_key,keyword,'hot' FROM recent_hot ORDER BY uses DESC,last_seen DESC LIMIT 100 ON CONFLICT DO NOTHING`)
	}
	rows, err := rt.Pool.Query(ctx, `WITH recent AS (
        SELECT title,origin_source,created_at,id FROM resources WHERE created_at > now() - interval '3 days' AND status='published'
		AND origin_source NOT LIKE 'search-%' AND origin_source NOT IN ('dht','native-dht')
		AND category IN (SELECT slug FROM categories WHERE coalesce(parent,slug) IN ('video','software','course','book','game','music','comic','dataset'))
		ORDER BY created_at DESC,id DESC LIMIT 1800)
        SELECT title,coalesce(l.codes[1],'und') FROM recent r LEFT JOIN resource_languages l ON l.resource_id=r.id
        ORDER BY row_number() OVER(PARTITION BY origin_source ORDER BY created_at DESC,id DESC),created_at DESC,id DESC LIMIT 300`)
	if err != nil {
		slog.Warn("harvest titles", "err", err)
		return
	}
	var names, keysByTitle, languages []string
	seen := map[string]bool{}
	for rows.Next() {
		var t, lang string
		if rows.Scan(&t, &lang) == nil {
			if n := topicFromTitle(t); n != "" {
				key := topicKey(n)
				if seen[key] {
					continue
				}
				seen[key] = true
				names = append(names, n)
				keysByTitle = append(keysByTitle, key)
				languages = append(languages, lang)
			}
		}
	}
	rows.Close()
	if len(names) == 0 {
		return
	}
	// Write the new topics in one transaction. Preserve curated and manual labels.
	_, err = rt.Pool.Exec(ctx, `INSERT INTO harvest_topics AS h (query_key,keyword,origin,lang)
        SELECT k,kw,'title',lang FROM unnest($1::text[],$2::text[],$3::text[]) AS t(k,kw,lang)
        ON CONFLICT (query_key) DO UPDATE SET lang=excluded.lang
        WHERE h.origin='title' AND h.lang='und' AND excluded.lang<>'und'`, keysByTitle, names, languages)
	if err != nil {
		slog.Warn("harvest topic batch", "err", err)
	}
}

// pickHarvestTopics returns up to n due keywords, mixing origins so that no kind starves:
// about a third hot searches, half work names, the rest seed/manual topics.
func (rt *Runtime) pickHarvestTopics(ctx context.Context, n int, manual []string) ([]string, error) {
	rt.refreshHarvestTopics(ctx, manual)
	quota := []struct {
		origins []string
		due     string
		n       int
	}{
		{[]string{"hot"}, "6 hours", (n + 2) / 3},
		{[]string{"title"}, "7 days", (n + 1) / 2},
		{[]string{"manual", "seed"}, "24 hours", n},
	}
	var out []string
	seen := map[string]bool{}
	st := rt.Settings.Get(ctx)
	var preference string
	if err := rt.Pool.QueryRow(ctx, `SELECT coalesce((SELECT config->>'topic_language' FROM sources WHERE id='netsearch'),'')`).Scan(&preference); err != nil {
		return nil, err
	}
	if preference == "" {
		preference = st.CollectionLanguage
	}
	for _, q := range quota {
		if q.origins[0] == "hot" && (!st.ShowHotSearches || !st.ReuseSearches) {
			continue
		}
		want := min(q.n, n-len(out))
		if want <= 0 {
			break
		}
		// Interleave writing systems within the existing budget. Include recent
		// runs in last_used so that a one-slot batch also rotates over time.
		rows, err := rt.Pool.Query(ctx, `WITH topics AS (
            SELECT query_key,keyword,origin,claimed_until,last_at,created_at,
              CASE WHEN lang<>'und' THEN lang WHEN keyword COLLATE "C" ~ '[ぁ-ヿ]' THEN 'kana'
                   WHEN keyword COLLATE "C" ~ '[가-힣]' THEN 'hangul'
                   WHEN keyword COLLATE "C" ~ '[一-鿿]' THEN 'han'
                   WHEN keyword COLLATE "C" ~ '[А-Яа-яЁё]' THEN 'cyrillic'
                   WHEN keyword COLLATE "C" ~ '[ก-๛]' THEN 'thai'
                   WHEN keyword COLLATE "C" ~ '[A-Za-zÀ-ÖØ-öø-ÿ]' THEN 'latin' ELSE 'other' END AS script
            FROM harvest_topics WHERE enabled AND origin = ANY($1)
            AND (origin<>'seed' OR pack_version=$4)
            AND (origin<>'hot' OR query_key IN (SELECT query_key FROM recent_hot))
        ), history AS (
            SELECT *,max(last_at) OVER(PARTITION BY origin,script) last_used FROM topics
        ), due AS (
            SELECT *, (script=$5 OR ($5='zh' AND script='han') OR ($5='ja' AND script='kana')
              OR ($5='ko' AND script='hangul') OR ($5='ru' AND script='cyrillic')
              OR ($5='th' AND script='thai') OR ($5='en' AND script='latin')) preferred,
              row_number() OVER(PARTITION BY origin,script ORDER BY last_at NULLS FIRST,created_at DESC,query_key) pos
            FROM history WHERE (claimed_until IS NULL OR claimed_until<now()) AND (last_at IS NULL OR last_at < now()-$3::text::interval)
        ), ranked AS (
            SELECT *, row_number() OVER(PARTITION BY origin,preferred ORDER BY pos,last_used NULLS FIRST,(script='en') DESC,created_at DESC,query_key)-1 idx
            FROM due
        )
        SELECT query_key,keyword FROM ranked
        ORDER BY (origin='manual') DESC,
            idx/(CASE WHEN preferred THEN 2 ELSE 1 END), preferred DESC, idx LIMIT $2`, q.origins, want, q.due, packVersion, preference)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k, kw string
			if rows.Scan(&k, &kw) == nil && !seen[k] && !textsearch.SensitiveKeyword(kw) && !isHash(kw) {
				seen[k] = true
				out = append(out, kw)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	var claimed []string
	for _, kw := range out {
		tag, e := rt.Pool.Exec(ctx, `UPDATE harvest_topics SET claimed_until=now()+interval '15 minutes' WHERE query_key=$1 AND (claimed_until IS NULL OR claimed_until<now())`, topicKey(kw))
		if e != nil {
			return nil, e
		}
		if tag.RowsAffected() == 1 {
			claimed = append(claimed, kw)
		}
	}
	return claimed, nil
}

func (rt *Runtime) harvestDone(ctx context.Context, kw string, found int) {
	_, _ = rt.Pool.Exec(ctx, `UPDATE harvest_topics SET claimed_until=null,runs=runs+1,last_at=now(),last_found=$2, total_found=total_found+$2 WHERE query_key=$1`, topicKey(kw), found)
}

func isHash(s string) bool { _, ok := linkid.NormalizeBTIH(strings.TrimSpace(s)); return ok }

// Select at most five eligible engines. Rotate a ten-slot schedule across
// small runs. Missing pools lend slots to other applicable engines.
func (rt *Runtime) backgroundEngines(ctx context.Context, pool []netsearch.Engine, lang string) []netsearch.Engine {
	if len(pool) <= 1 {
		return pool
	}
	rows, err := rt.Pool.Query(ctx, `WITH week_range AS (
 SELECT date_trunc('week',now() AT TIME ZONE 'UTC')::date AS stop
 ), yields AS (
 SELECT l.harvest_engine AS source,
 count(*) FILTER(WHERE l.check_state='valid') AS good,
 count(*) FILTER(WHERE l.check_state='invalid') AS bad
 FROM resource_links l JOIN resources r ON r.id=l.resource_id CROSS JOIN week_range
 WHERE harvest_engine IS NOT NULL AND harvest_lang=$1 AND l.status='active'
 AND NOT r.is_test_data AND r.status='published'
 AND l.created_at >= ((stop-7)::timestamp AT TIME ZONE 'UTC')
 AND l.created_at < (stop::timestamp AT TIME ZONE 'UTC') GROUP BY 1
 )
 SELECT d.source,
 (coalesce(max(y.good),0)-coalesce(max(y.bad),0)*0.5+sum(added)*0.05)::float8
 /greatest(1,sum(requests)) / (1+sum(elapsed_ms)::float8/greatest(1,sum(requests))/5000)
 / (1+greatest(0,sum(parsed)-sum(added))::float8/greatest(1,sum(parsed)))
 FROM discovery_daily d CROSS JOIN week_range LEFT JOIN yields y ON d.source=y.source
 WHERE phase='collect' AND NOT sample AND day>=stop-7 AND day<stop AND lang=$1 GROUP BY d.source`, lang)
	scores := map[string]float64{}
	if err != nil {
		slog.Warn("harvest yield", "err", err)
	} else {
		for rows.Next() {
			var id string
			var score float64
			if rows.Scan(&id, &score) == nil {
				scores[id] = score
			}
		}
		rows.Close()
	}
	var run int64
	_ = rt.Pool.QueryRow(ctx, "SELECT coalesce(sum(runs),0) FROM harvest_topics").Scan(&run)
	return selectEngines(pool, scores, run)
}

// Keep the five-engine budget. The pool has already passed authorization,
// cooldown, category and query checks. Missing families release their slots.
func selectEngines(pool []netsearch.Engine, scores map[string]float64, run int64) []netsearch.Engine {
	matches := func(e netsearch.Engine, slot rune) bool {
		switch slot {
		case 'g':
			return netsearch.International(e.ID())
		case 'm':
			return slices.Contains([]string{"hashdetail", "hashcards", "hashrows", "webtorrent", "ubuntu"}, e.ID())
		case 'c':
			return slices.Contains([]string{"diskjson", "sharejson", "threadjson", "pathcards", "mediajson", "postcards", "modulecards", "blogcards", "formlist"}, e.ID())
		}
		return true
	}
	var chosen []netsearch.Engine
	pool = slices.Clone(pool)
	for _, slot := range "sgmce" {
		if len(pool) == 0 {
			break
		}
		if slices.ContainsFunc(chosen, func(e netsearch.Engine) bool { return matches(e, slot) }) && slot != 'e' {
			slot = 's'
		}
		best, fallback := -1, 0
		for i, e := range pool {
			if scores[e.ID()] > scores[pool[fallback].ID()] {
				fallback = i
			}
			if matches(e, slot) && (best < 0 || scores[e.ID()] > scores[pool[best].ID()]) {
				best = i
			}
		}
		if slot == 'e' {
			best = int(run % int64(len(pool)))
		}
		if best < 0 {
			best = fallback
		}
		chosen = append(chosen, pool[best])
		pool = slices.Delete(pool, best, best+1)
	}
	return chosen
}

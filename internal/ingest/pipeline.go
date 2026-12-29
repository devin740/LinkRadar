package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

type Options struct {
	AutoPublish bool
	HideAdult   bool
}

type Pipeline struct {
	pool *pgxpool.Pool
	opt  Options
	mu   sync.RWMutex
	eng  *classify.Engine
	// OnUncertain is called (outside the transaction) for resources the rules left
	// uncategorized, so an optional model classifier can be queued.
	OnUncertain func(ctx context.Context, resourceID int64)
}

// SetOptions updates publication options at runtime (admin settings).
func (p *Pipeline) SetOptions(o Options) {
	p.mu.Lock()
	p.opt = o
	p.mu.Unlock()
}

func (p *Pipeline) options() Options {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.opt
}

func New(pool *pgxpool.Pool, opt Options) *Pipeline {
	return &Pipeline{pool: pool, opt: opt, eng: classify.NewEngine(nil)}
}

// ReloadRules loads the classifier rule set from the database.
func (p *Pipeline) ReloadRules(ctx context.Context) error {
	rules, err := classify.LoadRules(ctx, p.pool)
	if err != nil {
		return err
	}
	tree, err := classify.LoadTree(ctx, p.pool)
	if err != nil {
		return err
	}
	e := classify.NewEngineWithTree(rules, tree)
	p.mu.Lock()
	p.eng = e
	p.mu.Unlock()
	return nil
}

func (p *Pipeline) Engine() *classify.Engine {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.eng
}

const (
	maxTitle = 300
	maxDesc  = 4000
)

func truncate(s string, n int) string {
	s = strings.ToValidUTF8(strings.TrimSpace(s), "")
	s = strings.Map(func(r rune) rune {
		if r == 0 || (r < 0x20 && r != '\n' && r != '\t') {
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

type parsedLink struct {
	l  linkid.Link
	cl CandidateLink
}

// IngestBatch ingests candidates independently; one failure does not affect the others.
func (p *Pipeline) IngestBatch(ctx context.Context, cands []Candidate) []ItemResult {
	out := make([]ItemResult, len(cands))
	for i, c := range cands {
		r, err := p.Ingest(ctx, c)
		if err != nil {
			r.ItemKey = c.ItemKey
			r.Status = "failed"
			r.Error = err.Error()
		}
		out[i] = r
	}
	return out
}

// Ingest writes one candidate atomically. It is idempotent: re-ingesting the same candidate
// only refreshes last_seen timestamps.
func (p *Pipeline) Ingest(ctx context.Context, c Candidate) (ItemResult, error) {
	var out ItemResult
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		var err error
		out, err = p.IngestTx(ctx, tx, c)
		return err
	})
	if err != nil {
		return ItemResult{ItemKey: c.ItemKey}, err
	}
	p.AfterCommit(ctx, out)
	return out, nil
}

func (p *Pipeline) AfterCommit(ctx context.Context, res ItemResult) {
	if res.Uncertain && p.OnUncertain != nil && res.ResourceID > 0 {
		p.OnUncertain(ctx, res.ResourceID)
	}
}

// IngestTx keeps the candidate and its receipt under the caller's commit boundary.
func (p *Pipeline) IngestTx(ctx context.Context, tx pgx.Tx, c Candidate) (ItemResult, error) {
	res := ItemResult{ItemKey: c.ItemKey}
	if c.SourceID == "" || c.ItemKey == "" {
		return res, errors.New("source_id and item_key are required")
	}
	c.Title = truncate(c.Title, maxTitle)
	c.Description = truncate(c.Description, maxDesc)
	if c.PageURL == "" {
		c.PageURL = c.SourceID + ":" + c.ItemKey
	}
	var links []parsedLink
	seen := map[string]bool{}
	for _, cl := range c.Links {
		l, err := linkid.Parse(cl.URI)
		if err != nil && cl.VerifiedAttachment {
			if att, ok := linkid.AttachmentIdentity(cl.URI); ok {
				l, err = att, nil
			}
		}
		if err != nil {
			res.RejectedLinks = append(res.RejectedLinks, truncate(cl.URI, 200))
			continue
		}
		key := l.Provider + "|" + l.Identity
		if seen[key] {
			continue
		}
		seen[key] = true
		if cl.Code == "" && l.URLCode != "" {
			cl.Code, cl.CodeEvidence = l.URLCode, "url_param"
		}
		cl.Code = strings.TrimSpace(cl.Code)
		if len(cl.Code) > 16 {
			cl.Code = ""
		}
		links = append(links, parsedLink{l: l, cl: cl})
	}
	if len(links) == 0 {
		res.Status = "rejected"
		res.Reason = "no_valid_links"
		return res, nil
	}
	if c.Title == "" {
		if links[0].l.Magnet != nil && links[0].l.Magnet.DisplayName != "" {
			c.Title = truncate(links[0].l.Magnet.DisplayName, maxTitle)
		} else if links[0].cl.Label != "" {
			c.Title = truncate(links[0].cl.Label, maxTitle)
		} else {
			c.Title = "未命名资源"
		}
	}
	// Never trust a profile supplied via import JSON.
	c.Meta.Profile = c.VerifiedProfile
	c.Meta.ExtraNames = c.VerifiedNames
	inferFileMetadata(&c.Meta, links)
	sort.Slice(links, func(i, j int) bool {
		return links[i].l.Provider+links[i].l.Identity < links[j].l.Provider+links[j].l.Identity
	})
	var err error
	res.Uncertain, err = p.ingestTx(ctx, tx, p.Engine(), p.options(), c, links, &res)
	return res, err
}

// ItemKey is nonempty by contract. Keep the partial index predicate explicit
// so a prepared lookup can use resources_origin_idx even with a generic plan.
const lookupOrigin = `SELECT id FROM resources WHERE origin_source=$1 AND origin_key=$2 AND origin_key<>''`

func (p *Pipeline) ingestTx(ctx context.Context, tx pgx.Tx, eng *classify.Engine, opt Options, c Candidate, links []parsedLink, res *ItemResult) (bool, error) {
	// Apply current moderation even to work staged before a settings change.
	review := false
	if c.SourceID == "webcrawl" || strings.HasPrefix(c.SourceID, "web:") {
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sources WHERE id='webcrawl' AND config @> '{"review_first":true}')
 OR ($1::boolean AND NOT EXISTS(SELECT FROM sources WHERE id='webcrawl' AND enabled AND config @> '{"auto_crawl":true,"auto_publish":true}'))`, c.Automatic).Scan(&review); err != nil {
			return false, err
		}
		if c.Automatic && !opt.AutoPublish {
			review = true
		}
		if review {
			opt.AutoPublish = false
		}
	}
	// Serialise concurrent writers touching the same page or the same links. Locks are taken
	// in a deterministic order to avoid deadlocks.
	keys := []string{"origin|" + c.SourceID + "|" + c.ItemKey}
	for _, pl := range links {
		keys = append(keys, "link|"+pl.l.Provider+"|"+pl.l.Identity)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, k); err != nil {
			return false, err
		}
	}

	// Existing links.
	type existing struct {
		id, resourceID int64
	}
	known := map[string]existing{}
	for _, pl := range links {
		var e existing
		err := tx.QueryRow(ctx, `SELECT id, resource_id FROM resource_links WHERE provider=$1 AND identity=$2`, pl.l.Provider, pl.l.Identity).Scan(&e.id, &e.resourceID)
		if err == nil {
			known[pl.l.Provider+"|"+pl.l.Identity] = e
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}
	// Suppressions.
	suppressed := map[string]bool{}
	for _, pl := range links {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM suppressions WHERE provider=$1 AND identity=$2`, pl.l.Provider, pl.l.Identity).Scan(&one)
		if err == nil {
			suppressed[pl.l.Provider+"|"+pl.l.Identity] = true
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}

	// Resolve target resource: same page first, then a resource already owning one of the links.
	var resourceID int64
	err := tx.QueryRow(ctx, lookupOrigin, c.SourceID, c.ItemKey).Scan(&resourceID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	ownPage := resourceID != 0
	conflict := false
	var first int64
	for _, e := range known {
		if first != 0 && first != e.resourceID {
			conflict = true
		}
		first = e.resourceID
	}
	if conflict {
		c.Meta = Meta{}
		c.SourceCategory = ""
		c.PublishedAt = nil
	}
	if resourceID == 0 {
		var ids []int64
		for _, e := range known {
			// A link already seen on many pages of this same source is boilerplate (promo /
			// site-wide share); it must not glue this page to an unrelated resource.
			var pages int
			if err := tx.QueryRow(ctx, `SELECT count(DISTINCT page_url) FROM link_occurrences WHERE link_id=$1 AND source_id=$2`, e.id, c.SourceID).Scan(&pages); err != nil {
				return false, err
			}
			if pages >= 5 {
				continue
			}
			ids = append(ids, e.resourceID)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		if conflict && len(known) < len(links) {
			resourceID = 0
		} else if len(ids) > 0 {
			resourceID = ids[0]
		} else if len(known) > 0 && len(known) == len(links) {
			// A page containing only repeated boilerplate adds occurrences, but
			// owns no new links. Do not publish an empty resource or import its hints.
			for _, e := range known {
				if resourceID == 0 || e.resourceID < resourceID {
					resourceID = e.resourceID
				}
			}
			c.Meta = Meta{}
			c.SourceCategory = ""
			c.PublishedAt = nil
		}
	}
	if resourceID != 0 {
		resourceID, err = followMerged(ctx, tx, resourceID)
		if err != nil {
			return false, err
		}
	}

	// Do not redetect on every duplicate or replace the language with
	// a mirror's description when the displayed text will not change.
	if resourceID == 0 || (ownPage && c.UpdateExisting) {
		c.Meta.TextLanguage = textsearch.ProseLanguage(truncate(c.Title+" "+c.Description, 700))
	}
	c.Meta.languageHints(c.Title)
	metaJSON, _ := json.Marshal(c.Meta)
	created := false
	if resourceID == 0 {
		status, reason := "published", ""
		if conflict {
			status, reason = "pending", "ambiguous_link_owners"
		} else if !opt.AutoPublish {
			status, reason = "pending", "awaiting_review"
		}
		for _, pl := range links {
			if suppressed[pl.l.Provider+"|"+pl.l.Identity] {
				status, reason = "hidden", "suppressed_link"
				break
			}
		}
		err = tx.QueryRow(ctx, `INSERT INTO resources (title, description, meta, status, status_reason, origin_source, origin_key,
				is_test_data, source_published_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			c.Title, c.Description, metaJSON, status, reason, c.SourceID, c.ItemKey, c.IsTest, c.PublishedAt).Scan(&resourceID)
		if err != nil {
			return false, fmt.Errorf("insert resource: %w", err)
		}
		created = true
		res.Hidden = status != "published"
		res.Reason = reason
	}
	res.ResourceID = resourceID

	// Load current state for updates and classification.
	var title, desc, status string
	var locks, tags []string
	var curMeta Meta
	var rawMeta []byte
	err = tx.QueryRow(ctx, `SELECT title, description, status, manual_locks, tags, meta FROM resources WHERE id=$1 FOR UPDATE`, resourceID).
		Scan(&title, &desc, &status, &locks, &tags, &rawMeta)
	if err != nil {
		return false, err
	}
	_ = json.Unmarshal(rawMeta, &curMeta)
	locked := func(f string) bool {
		for _, l := range locks {
			if l == f {
				return true
			}
		}
		return false
	}
	changed := false
	if !created {
		newMeta := mergeMeta(curMeta, c.Meta, ownPage && c.UpdateExisting)
		if locked("meta") {
			newMeta = curMeta
		}
		if locked("language") || locked("languages") || locked("title") {
			newMeta.TextLanguage, newMeta.PageLanguage, newMeta.TitleLanguage, newMeta.Languages = curMeta.TextLanguage, curMeta.PageLanguage, curMeta.TitleLanguage, curMeta.Languages
		}
		nm, _ := json.Marshal(newMeta)
		// Compare canonical Go encodings (jsonb reorders keys/whitespace, so raw bytes differ).
		om, _ := json.Marshal(curMeta)
		if !metaEquivalent(om, nm) {
			if _, err := tx.Exec(ctx, `UPDATE resources SET meta=$2 WHERE id=$1`, resourceID, nm); err != nil {
				return false, err
			}
			changed = true
			curMeta = newMeta
		}
		if ownPage && c.UpdateExisting {
			if !locked("title") && c.Title != "" && c.Title != title && c.Title != "未命名资源" {
				title = c.Title
				changed = true
			}
			if !locked("description") && c.Description != "" && c.Description != desc {
				desc = c.Description
				changed = true
			}
			if changed {
				if _, err := tx.Exec(ctx, `UPDATE resources SET title=$2, description=$3 WHERE id=$1`, resourceID, title, desc); err != nil {
					return false, err
				}
			}
		}
		if c.PublishedAt != nil {
			if _, err := tx.Exec(ctx, `UPDATE resources SET source_published_at=$2 WHERE id=$1 AND (source_published_at IS NULL OR source_published_at>$2)`, resourceID, c.PublishedAt); err != nil {
				return false, err
			}
		}
	}

	// Links, occurrences, codes.
	for _, pl := range links {
		k := pl.l.Provider + "|" + pl.l.Identity
		var linkID int64
		if e, ok := known[k]; ok {
			linkID = e.id
			res.KnownLinks++
			if _, err := tx.Exec(ctx, `UPDATE resource_links SET last_seen_at=now() WHERE id=$1`, linkID); err != nil {
				return false, err
			}
		} else {
			var magnetJSON []byte
			if pl.l.Magnet != nil {
				magnetJSON, _ = json.Marshal(pl.l.Magnet)
			}
			linkStatus := "active"
			if suppressed[k] || (review && !created) {
				linkStatus = "hidden"
			}
			checkState := "unchecked"
			if pl.l.Provider == linkid.Magnet || linkid.IsLandingPage(pl.l.Provider) {
				checkState = "unsupported" // Never crawl individual ebook pages or check magnets over HTTP.
			}
			var inserted bool
			err := tx.QueryRow(ctx, `INSERT INTO resource_links (resource_id, provider, identity, canonical_url, raw_uri, magnet, status, check_state,harvest_engine,harvest_lang)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''),nullif($10,''))
 ON CONFLICT (provider, identity) DO UPDATE SET last_seen_at=now() RETURNING id,(xmax=0)`,
				resourceID, pl.l.Provider, pl.l.Identity, pl.l.Canonical, truncate(pl.l.Raw, 4000), nullJSON(magnetJSON), linkStatus, checkState, c.HarvestEngine, c.HarvestLanguage).Scan(&linkID, &inserted)
			if err != nil {
				return false, fmt.Errorf("upsert link: %w", err)
			}
			if inserted {
				res.NewLinks++
				changed = true
			} else {
				res.KnownLinks++
			}
		}
		if pl.l.Provider == linkid.Magnet && c.Meta.Upstream != "" {
			ts := map[string]any{"source": c.Meta.Upstream}
			if c.Meta.MetadataFetchedAt != nil {
				ts["metadata_fetched_at"] = c.Meta.MetadataFetchedAt
			}
			if c.Meta.PeersObservedAt != nil {
				ts["peers_observed_at"] = c.Meta.PeersObservedAt
				ts["seeders"] = c.Meta.Seeders
				ts["leechers"] = c.Meta.Leechers
			}
			tsj, _ := json.Marshal(ts)
			if _, err := tx.Exec(ctx, `UPDATE resource_links SET torrent_state=coalesce(torrent_state,'{}'::jsonb) || $2::jsonb, updated_at=now() WHERE id=$1`, linkID, tsj); err != nil {
				return false, err
			}
		}
		res.LinkIDs = append(res.LinkIDs, linkID)
		_, err := tx.Exec(ctx, `INSERT INTO link_occurrences (link_id, source_id, page_url, source_item_id, raw_title, raw_uri, raw_code, evidence, source_category, source_published_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT (link_id, source_id, page_url) DO UPDATE SET last_seen_at=now(), seen_count=link_occurrences.seen_count+1,
				raw_title=EXCLUDED.raw_title, raw_code=EXCLUDED.raw_code, source_category=EXCLUDED.source_category,
				source_published_at=COALESCE(link_occurrences.source_published_at, EXCLUDED.source_published_at)`,
			linkID, c.SourceID, truncate(c.PageURL, 2000), c.ItemKey, c.Title, truncate(pl.cl.URI, 4000), pl.cl.Code,
			joinNonEmpty(pl.cl.Evidence, pl.cl.CodeEvidence), truncate(c.SourceCategory, 100), c.PublishedAt)
		if err != nil {
			return false, fmt.Errorf("upsert occurrence: %w", err)
		}
		if pl.cl.Code != "" {
			if err := upsertCode(ctx, tx, linkID, pl.cl.Code, pl.cl.CodeEvidence, c.SourceID); err != nil {
				return false, err
			}
		}
	}

	// Classification (rules); manual category lock wins.
	uncertain := false
	// A second source can add a category hint even when the link is already
	// known. ApplyClassification skips duplicate evidence using the input hash.
	if created || changed || c.SourceCategory != "" {
		hints := []string{}
		if c.SourceCategory != "" {
			hints = append(hints, c.SourceCategory)
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT o.source_category FROM link_occurrences o JOIN resource_links l ON l.id=o.link_id
		WHERE l.resource_id=$1 AND o.source_category <> '' ORDER BY o.source_category LIMIT 10`, resourceID)
		if err != nil {
			return false, err
		}
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err != nil {
				rows.Close()
				return false, err
			}
			hints = append(hints, h)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return false, err
		}
		sort.Strings(hints)
		hints = uniq(hints)
		in := classify.Input{Title: title, Description: desc, SourceHints: hints, UpstreamType: curMeta.UpstreamType, Files: curMeta.Files, Profile: curMeta.Profile, NativeDHT: curMeta.Upstream == "native-dht" || c.SourceID == "native-dht" || c.SourceID == "dht"}
		uncertain, err = ApplyClassification(ctx, tx, eng, resourceID, in, locked("category"), locked("tags"), false)
		if err != nil {
			return false, err
		}
		if err := UpdateSearchVector(ctx, tx, resourceID); err != nil {
			return false, err
		}
		if created || changed {
			if _, err := tx.Exec(ctx, `UPDATE resources SET updated_at=now(), content_updated_at=CASE WHEN $2 THEN content_updated_at ELSE now() END WHERE id=$1`, resourceID, created); err != nil {
				return false, err
			}
		}
	}
	switch {
	case created:
		res.Status = "created"
	case changed:
		res.Status = "updated"
	default:
		res.Status = "unchanged"
	}
	if status == "hidden" || status == "deleted" || status == "pending" {
		res.Hidden = true
	}
	return uncertain, nil
}

func followMerged(ctx context.Context, tx pgx.Tx, id int64) (int64, error) {
	for i := 0; i < 10; i++ {
		var into *int64
		var status string
		if err := tx.QueryRow(ctx, `SELECT status, merged_into FROM resources WHERE id=$1`, id).Scan(&status, &into); err != nil {
			return 0, err
		}
		if status != "merged" || into == nil {
			return id, nil
		}
		id = *into
	}
	return id, nil
}

func nullJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

func joinNonEmpty(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

func uniq(s []string) []string {
	var out []string
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// mergeMeta fills unknown fields; authoritative (own page + UpdateExisting) replaces them.
func mergeMeta(cur, in Meta, authoritative bool) Meta {
	// The advertised size and display name on a web page are only hints. Keep
	// hash-verified file evidence across subsequent page refreshes.
	verified := func(m Meta) bool {
		return m.Upstream == "native-dht" && m.MetadataFetchedAt != nil && len(m.Files) > 0
	}
	useFiles := func(dst *Meta, src Meta) {
		dst.Files, dst.FilesCount, dst.FilesStatus, dst.Size = src.Files, src.FilesCount, src.FilesStatus, src.Size
		dst.Profile = src.Profile
		dst.ExtraNames = src.ExtraNames
		dst.Upstream, dst.MetadataFetchedAt = src.Upstream, src.MetadataFetchedAt
	}
	if verified(in) {
		useFiles(&cur, in)
	} else if authoritative && verified(cur) {
		useFiles(&in, cur)
	}
	// A refreshed OPDS record supersedes its earlier language list only.
	opds := func(e LanguageEvidence) bool { return e.Source == "opds_language" }
	if slices.ContainsFunc(in.Languages, opds) {
		cur.Languages = slices.DeleteFunc(slices.Clone(cur.Languages), opds)
	}
	for _, e := range in.Languages {
		cur.Languages = addLanguage(cur.Languages, e)
	}
	if authoritative {
		out := in
		out.Languages = cur.Languages
		if out.PageLanguage == "" {
			out.PageLanguage = cur.PageLanguage
		}
		if out.Cover == "" {
			out.Cover = cur.Cover
		}
		if len(out.Files) == 0 {
			out.Files = cur.Files
		}
		return out
	}
	if cur.PageLanguage == "" {
		cur.PageLanguage = in.PageLanguage
	}
	if cur.Size == 0 {
		cur.Size = in.Size
	}
	if (cur.FilesStatus == "" || cur.FilesStatus == "no_info") && in.FilesStatus != "" && len(in.Files) > 0 {
		cur.Files, cur.FilesCount = in.Files, in.FilesCount
	}
	if cur.FilesStatus == "" || cur.FilesStatus == "no_info" {
		if in.FilesStatus != "" {
			cur.FilesStatus = in.FilesStatus
		}
	}
	if cur.FilesCount == 0 {
		cur.FilesCount = in.FilesCount
	}
	if len(cur.Files) == 0 {
		cur.Files = in.Files
	}
	if cur.UpstreamType == "" || in.UpstreamType == "xxx" {
		cur.UpstreamType = in.UpstreamType
	}
	if cur.Cover == "" {
		cur.Cover = in.Cover
	}
	if cur.Year == 0 {
		cur.Year = in.Year
	}
	return cur
}

// upsertCode records an observed extraction code and recomputes the preferred code.
// Conflicting codes are all kept with their sources; a manually set code is never replaced.
func upsertCode(ctx context.Context, tx pgx.Tx, linkID int64, code, evidence, source string) error {
	_, err := tx.Exec(ctx, `INSERT INTO link_codes (link_id, code, evidence, sources) VALUES ($1,$2,$3,ARRAY[$4::text])
		ON CONFLICT (link_id, code) DO UPDATE SET seen_count=link_codes.seen_count+1, last_seen_at=now(),
			sources = CASE WHEN $4 = ANY(link_codes.sources) THEN link_codes.sources ELSE array_append(link_codes.sources, $4) END`,
		linkID, code, evidence, source)
	if err != nil {
		return err
	}
	var codeSource string
	if err := tx.QueryRow(ctx, `SELECT code_source FROM resource_links WHERE id=$1`, linkID).Scan(&codeSource); err != nil {
		return err
	}
	if codeSource == "manual" {
		return nil
	}
	var best string
	var n int
	err = tx.QueryRow(ctx, `SELECT code, count(*) OVER () FROM link_codes WHERE link_id=$1
		ORDER BY cardinality(sources) DESC, (evidence LIKE '%url_param%') DESC, seen_count DESC, first_seen_at ASC LIMIT 1`, linkID).Scan(&best, &n)
	if err != nil {
		return err
	}
	src := "single"
	if n > 1 {
		src = "consensus"
	}
	_, err = tx.Exec(ctx, `UPDATE resource_links SET share_code=$2, code_source=$3, updated_at=now() WHERE id=$1 AND (share_code <> $2 OR code_source <> $3)`, linkID, best, src)
	return err
}

// ApplyClassification runs the rules and stores the result with its evidence and version.
// When the same input+version was already classified it does nothing. Returns true when the
// result is uncategorized (candidate for model assistance).
func ApplyClassification(ctx context.Context, tx pgx.Tx, eng *classify.Engine, resourceID int64, in classify.Input, categoryLocked, tagsLocked, force bool) (bool, error) {
	if key := textsearch.NameKey(in.Title); key != "" {
		if _, err := tx.Exec(ctx, `UPDATE resources SET name_key=$2 WHERE id=$1 AND name_key<>$2`, resourceID, key); err != nil {
			return false, err
		}
		if in.LibraryCategory == "" && !in.NativeDHT {
			// Keep the partial index predicate explicit: a generic PostgreSQL
			// plan cannot infer a nonempty name_key from a bound parameter.
			err := tx.QueryRow(ctx, `SELECT category FROM (SELECT category, count(*) n, sum(count(*)) OVER () total FROM resources WHERE name_key=$1 AND name_key<>'' AND id<>$2 AND status='published'
				AND category NOT IN ('uncategorized','adult','other') AND origin_source NOT LIKE 'search-%' AND origin_source NOT IN ('dht','native-dht')
                GROUP BY category) votes WHERE 2*n > total`, key, resourceID).Scan(&in.LibraryCategory)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return false, err
			}
		}
	}
	// Avoid rescoring repeats, including overlapping maintenance passes.
	// An earlier locked result must be reconsidered once the lock is lifted.
	if !force {
		var lastHash, lastVer string
		var applied bool
		err := tx.QueryRow(ctx, `SELECT input_hash, version, applied FROM classifications WHERE resource_id=$1 AND method='rules' ORDER BY id DESC LIMIT 1`, resourceID).Scan(&lastHash, &lastVer, &applied)
		if err == nil && (applied || categoryLocked) && lastVer == eng.Version() && lastHash == classify.HashInput(in) {
			return false, nil
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}
	r := eng.Classify(in)
	ev, _ := json.Marshal(map[string]any{"scores": r.Scores, "matches": r.Evidence, "best_guess": r.BestGuess, "input": in})
	applied := !categoryLocked
	if _, err := tx.Exec(ctx, `INSERT INTO classifications (resource_id, category, tags, confidence, method, version, input_hash, evidence, applied)
		VALUES ($1,$2,$3,$4,'rules',$5,$6,$7,$8)`, resourceID, r.Category, r.Tags, r.Confidence, r.Version, r.InputHash, ev, applied); err != nil {
		return false, err
	}
	if applied {
		// Do not downgrade a model-assigned category to 未分类 when rules remain unsure.
		if _, err := tx.Exec(ctx, `UPDATE resources SET category=$2, category_confidence=$3
			WHERE id=$1 AND (category<>$2 OR category_confidence<>$3) AND NOT ($2 = 'uncategorized' AND EXISTS (
				SELECT 1 FROM classifications c WHERE c.resource_id=$1 AND c.method='model' AND c.applied AND c.category = resources.category))`,
			resourceID, r.Category, r.Confidence); err != nil {
			return false, err
		}
	}
	if !tagsLocked && len(r.Tags) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE resources SET tags = (SELECT coalesce(array_agg(DISTINCT t ORDER BY t), '{}') FROM unnest(tags || $2::text[]) t) WHERE id=$1 AND NOT tags @> $2::text[]`, resourceID, r.Tags); err != nil {
			return false, err
		}
	}
	return applied && r.Category == classify.Uncategorized, nil
}

// UpdateSearchVector rebuilds the CJK-bigram tsvector of a resource.
func UpdateSearchVector(ctx context.Context, tx pgx.Tx, resourceID int64) error {
	var title, desc string
	var tags []string
	var meta Meta
	if err := tx.QueryRow(ctx, `SELECT title, description, tags, meta FROM resources WHERE id=$1`, resourceID).Scan(&title, &desc, &tags, &meta); err != nil {
		return err
	}
	rating := meta.ContentRating(title)
	if rating == "" {
		if _, err := tx.Exec(ctx, "DELETE FROM resource_content_flags WHERE resource_id=$1", resourceID); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, `INSERT INTO resource_content_flags(resource_id,rating) VALUES($1,$2)
	ON CONFLICT(resource_id) DO UPDATE SET rating=excluded.rating
	WHERE resource_content_flags.rating IS DISTINCT FROM excluded.rating`, resourceID, string(rating)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO resource_languages(resource_id,codes) VALUES($1,$2)
	ON CONFLICT(resource_id) DO UPDATE SET codes=excluded.codes,revision=excluded.revision WHERE resource_languages.revision<4 OR resource_languages.codes IS DISTINCT FROM excluded.codes`, resourceID, languageCodes(title, meta)); err != nil {
		return err
	}
	tt := textsearch.DocTokens(title + " " + strings.Join(tags, " "))
	// File names are useful for searching collections, but must not swamp
	// the title, tags or the database's vector size limit.
	var b strings.Builder
	if meta.Profile != nil {
		b.WriteString(" " + meta.Profile.Representative + " ")
	}
	for _, f := range meta.Files {
		if b.Len() >= 12000 {
			break
		}
		b.WriteString(truncate(f.Path, 200))
		b.WriteByte(' ')
	}
	dt := textsearch.DocTokens(strings.Join(meta.ExtraNames, " ") + " " + b.String() + desc)
	if len(dt) > 3000 {
		dt = dt[:3000]
	}
	if tt == nil {
		tt = []string{}
	}
	if dt == nil {
		dt = []string{}
	}
	_, err := tx.Exec(ctx, `WITH v AS (SELECT setweight(array_to_tsvector($2::text[]), 'A') ||
		setweight(array_to_tsvector($3::text[]), 'B') AS tokens)
		UPDATE resources SET search_tsv=v.tokens FROM v WHERE id=$1 AND search_tsv IS DISTINCT FROM v.tokens`,
		resourceID, tt, dt)
	return err
}

// Logf is a tiny helper for structured warnings from callers.
func Logf(msg string, args ...any) { slog.Warn(msg, args...) }

var _ = time.Now

// RepairSearchVectors rebuilds missing search vectors (e.g. after upgrades). Returns count.
func RepairSearchVectors(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	n := 0
	for {
		rows, err := pool.Query(ctx, `SELECT id FROM resources WHERE search_tsv IS NULL LIMIT 500`)
		if err != nil {
			return n, err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			_ = rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		if len(ids) == 0 {
			return n, nil
		}
		for _, id := range ids {
			if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return UpdateSearchVector(ctx, tx, id) }); err != nil {
				return n, err
			}
			n++
		}
	}
}

// metaEquivalent compares two encoded Meta values ignoring observation timestamps that
// change on every sync without new information.
func metaEquivalent(a, b []byte) bool {
	var ma, mb map[string]any
	_ = json.Unmarshal(a, &ma)
	_ = json.Unmarshal(b, &mb)
	for _, m := range []map[string]any{ma, mb} {
		delete(m, "peers_observed_at")
	}
	x, _ := json.Marshal(ma)
	y, _ := json.Marshal(mb)
	return string(x) == string(y)
}

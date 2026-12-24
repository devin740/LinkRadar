package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/metadata"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/sysstat"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
)

type catalogAdapter struct {
	feed      metadata.Feed
	docs      []metadata.Document
	preferred string
}

func (a *catalogAdapter) Capabilities() []string { return []string{sources.CapSync} }

func (a *catalogAdapter) Discover(ctx context.Context, env *sources.Env, mode string, raw json.RawMessage) (*sources.Result, error) {
	var cur metadata.Cursor
	if len(raw) > 0 && json.Unmarshal(raw, &cur) != nil {
		return nil, errors.New("invalid metadata cursor")
	}
	if mode != "incremental" {
		return nil, errors.New("unsupported catalog mode")
	}
	var config struct {
		IDs []string `json:"repository_ids"`
	}
	if len(env.Source.Config) > 0 {
		if err := json.Unmarshal(env.Source.Config, &config); err != nil {
			return nil, err
		}
	}
	path, next, err := a.feed.RequestFor(cur, config.IDs)
	var lane metadata.PageLane
	if a.feed.HasDistributions() {
		path, next, lane, err = a.feed.DistributionRequest(cur, a.preferred, env.Source.ItemBudget)
		cur.ETag, cur.Modified = "", ""
	}
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(path)
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	if cur.ETag != "" {
		h.Set("If-None-Match", cur.ETag)
	}
	if cur.Modified != "" {
		h.Set("If-Modified-Since", cur.Modified)
	}
	limit := int64(5 << 20)
	if a.feed.Full {
		limit = 48 << 20
	}
	out := &sources.Result{}
	out.Stats.Requests = 1
	resp, err := env.Fetch.Do(ctx, path, fetch.Options{AllowedHosts: []string{u.Hostname()}, NoRedirect: true, MaxBytes: limit, Header: h, RequestInterval: env.Source.RequestInterval(), Timeout: env.Source.Timeout()})
	if err != nil {
		if a.feed.ID == "tvmaze" && cur.Page > 0 && resp != nil && resp.Status == 404 {
			out.Cursor = json.RawMessage("{}")
			out.ZeroReason = sources.ZeroNoUpdates
			return out, nil
		}
		return out, err
	}
	if resp.Status == 304 && (cur.ETag != "" || cur.Modified != "") {
		out.ZeroReason = sources.ZeroNoUpdates
		return out, nil
	}
	if resp.Status != 200 {
		return out, errors.New("catalog response must be HTTP 200")
	}
	if a.feed.HasDistributions() {
		return a.distributionPage(env, resp.Body, next, lane, out)
	}
	docs, err := a.feed.Parse(ctx, resp.Body)
	if err != nil {
		return out, err
	}
	out.Stats.ListPages = 1
	out.Stats.ListItems = len(docs)
	if a.feed.Full || a.feed.ID == "pypi" || a.feed.ID == "updatesfeed" || (a.feed.Optional() && path == a.feed.Endpoint) {
		next.ETag = resp.Header.Get("ETag")
		next.Modified = resp.Header.Get("Last-Modified")
	}
	out.Cursor, _ = json.Marshal(next)
	if a.feed.ID == "academic" || a.feed.ID == "hashquery" {
		// These records supply real infohashes. Route them through the
		// standard staging and moderation path, never the reference table.
		keys := make([]string, len(docs))
		for i, d := range docs {
			keys[i] = d.Key
		}
		limit := env.Source.ItemBudget
		if limit <= 0 || limit > 500 {
			limit = 500
		}
		known := env.KnownHashes(ctx, keys)
		for _, d := range docs {
			if known[d.Key] {
				out.Stats.Skipped++
				continue
			}
			if len(out.Candidates) >= limit {
				// Re-read this page without validators until every record
				// has crossed the same transaction fence as source_items.
				cur.ETag, cur.Modified = "", ""
				out.Cursor, _ = json.Marshal(cur)
				break
			}
			key := "btih:" + d.Key
			evidence, cat := "rss_infohash", d.Byline
			var m ingest.Meta
			if a.feed.ID == "hashquery" {
				evidence = "catalog_infohash"
				cat = ""
				m.Upstream = "hashquery"
				m.UpstreamType = d.Byline
			}
			out.Candidates = append(out.Candidates, ingest.Candidate{SourceID: env.Source.ID, ItemKey: key, Title: d.Title, PageURL: d.Page, SourceCategory: cat, Meta: m,
				Links: []ingest.CandidateLink{{URI: "magnet:?xt=urn:btih:" + d.Key + "&dn=" + url.QueryEscape(d.Title), Evidence: evidence}}})
			out.Items = append(out.Items, sources.ItemFetch{ItemKey: key, Title: d.Title, PageURL: d.Page, State: "ok"})
		}
		out.Stats.NewItems = len(out.Candidates)
		out.Stats.Candidates = len(out.Candidates)
		out.Stats.Links = len(out.Candidates)
	} else {
		a.docs = docs
	}
	if len(a.docs) == 0 && len(out.Candidates) == 0 {
		out.ZeroReason = sources.ZeroNoUpdates
	}
	return out, nil
}

// Preserve references in the local catalogue. Stage only explicit
// publisher-declared downloads. Never fetch the resource itself.
func (a *catalogAdapter) distributionPage(env *sources.Env, body []byte, next metadata.Cursor, lane metadata.PageLane, out *sources.Result) (*sources.Result, error) {
	records, err := a.feed.Distributions(body)
	if err != nil {
		return out, err
	}
	if n := env.Source.ItemBudget; n > 0 && len(records) > n {
		return out, errors.New("catalog page exceeds item budget")
	}
	out.Stats.ListPages = 1
	out.Stats.ListItems = len(records)
	if len(records) == 0 {
		next.Rewind(lane)
		out.ZeroReason = sources.ZeroNoUpdates
	}
	a.docs = nil
	for _, r := range records {
		a.docs = append(a.docs, r.Document)
		if r.Download == "" {
			continue
		}
		name := path.Base(r.Download)
		var m ingest.Meta
		for _, code := range r.Codes {
			m.Languages = append(m.Languages, ingest.LanguageEvidence{Aspect: r.Aspect, Language: code, Source: r.LanguageSource, Confidence: 95})
		}
		c := ingest.Candidate{SourceID: env.Source.ID, ItemKey: r.Key, PageURL: r.Page, Title: r.Title + r.Suffix, SourceCategory: r.Category, Description: name, Meta: m, UpdateExisting: true,
			Links: []ingest.CandidateLink{{URI: r.Download, Evidence: r.Evidence, Label: r.Label}}}
		out.Candidates = append(out.Candidates, c)
		out.Items = append(out.Items, sources.ItemFetch{ItemKey: r.Key, PageURL: r.Page, Title: r.Title, State: "ok"})
	}
	out.Stats.Candidates = len(out.Candidates)
	out.Stats.Links = len(out.Candidates)
	out.Cursor, err = json.Marshal(next)
	return out, err
}

// Store only changed descriptions. The final upsert, snapshot pruning and
// cursor update share the discovery transaction, including its lease fence.
func (a *catalogAdapter) store(ctx context.Context, tx pgx.Tx, engine *classify.Engine, res *sources.Result) error {
	source := "meta-" + a.feed.ID
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE incoming_metadata(
		key text PRIMARY KEY, title text, byline text, page text, lang text) ON COMMIT DROP`); err != nil {
		return err
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"incoming_metadata"}, []string{"key", "title", "byline", "page", "lang"}, pgx.CopyFromSlice(len(a.docs), func(i int) ([]any, error) {
		d := a.docs[i]
		return []any{d.Key, d.Title, d.Byline, d.Page, d.Language}, ctx.Err()
	}))
	if err != nil {
		return err
	}
	if a.feed.Full {
		var old int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM metadata_documents WHERE source_id=$1", source).Scan(&old); err != nil {
			return err
		}
		if len(a.docs)*10 < old*8 {
			return errors.New("catalog snapshot shrank unexpectedly")
		}
	}
	rows, err := tx.Query(ctx, `SELECT i.key,i.title,i.byline FROM incoming_metadata i LEFT JOIN metadata_documents d ON d.source_id=$1 AND d.doc_key=i.key
	WHERE d.doc_key IS NULL OR (i.title,i.byline,i.page,i.lang) IS DISTINCT FROM (d.title,d.byline,d.page,d.lang)`, source)
	if err != nil {
		return err
	}
	delta, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Key, Title, Byline string }])
	if err != nil {
		return err
	}
	if len(delta) > 0 {
		if _, err = tx.Exec(ctx, `CREATE TEMP TABLE metadata_terms(key text, adult boolean, tokens text[]) ON COMMIT DROP`); err != nil {
			return err
		}
		_, err = tx.CopyFrom(ctx, pgx.Identifier{"metadata_terms"}, []string{"key", "adult", "tokens"}, pgx.CopyFromSlice(len(delta), func(i int) ([]any, error) {
			d := delta[i]
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			adult := engine.ReferenceAdult(d.Title, d.Byline)
			tokens := textsearch.DocTokens(d.Title + " " + d.Byline)
			if tokens == nil {
				tokens = []string{}
			}
			return []any{d.Key, adult, tokens}, nil
		}))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO metadata_documents(source_id,doc_key,title,byline,page,lang,adult,search_tsv)
		SELECT $1,i.key,i.title,i.byline,i.page,i.lang,t.adult,array_to_tsvector(t.tokens) FROM incoming_metadata i JOIN metadata_terms t USING(key)
		ON CONFLICT(source_id,doc_key) DO UPDATE SET title=excluded.title,byline=excluded.byline,page=excluded.page,lang=excluded.lang,adult=excluded.adult,search_tsv=excluded.search_tsv,updated_at=now()`, source)
		if err != nil {
			return err
		}
	}
	if a.feed.Full {
		_, err = tx.Exec(ctx, `DELETE FROM metadata_documents d WHERE source_id=$1 AND NOT EXISTS(SELECT FROM incoming_metadata i WHERE i.key=d.doc_key)`, source)
	}
	res.Stats.NewItems = len(delta)
	res.Stats.Skipped = len(a.docs) - len(delta)
	if len(delta) == 0 && len(res.Candidates) == 0 {
		res.ZeroReason = sources.ZeroNoUpdates
	}
	return err
}

// ImportCatalog accepts a full publisher snapshot on stdin for installations
// without a route to that publisher. It never follows URLs in the snapshot.
func (rt *Runtime) ImportCatalog(ctx context.Context, source string, r io.Reader) (int, error) {
	return rt.ImportPartition(ctx, source, r, "")
}

// The caller verifies authenticity before splitting. Checksums protect the
// transfer. Retries are idempotent and never prune a neighbouring partition.
func (rt *Runtime) ImportPartition(ctx context.Context, source string, r io.Reader, digest string) (int, error) {
	f, err := metadata.Find(source)
	if err != nil || (!f.Full && digest == "") || f.ID == "academic" || f.ID == "hashquery" {
		return 0, errors.New("expected a reference snapshot source")
	}
	src, err := rt.LoadSource(ctx, source)
	if err != nil {
		return 0, err
	}
	if !src.Enabled || src.Kind != "metadata" {
		return 0, errors.New("catalog source disabled or not metadata")
	}
	checkWritable := func(ctx context.Context) error {
		st := rt.Settings.Get(ctx)
		if st.CollectionPaused {
			return errors.New("catalog collection paused")
		}
		if disk := sysstat.StorageSnapshot(ctx, rt.Pool, st, rt.lastDiskPause(ctx), false); disk.Paused {
			return errors.New("catalog storage protection: " + disk.Reason)
		}
		return nil
	}
	if err := checkWritable(ctx); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	go func() {
		check := time.NewTicker(5 * time.Second)
		defer check.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-check.C:
				if sysstat.StorageSnapshot(ctx, rt.Pool, rt.Settings.Get(ctx), rt.diskPaused.Load(), false).Paused || rt.Settings.Get(ctx).CollectionPaused {
					cancel()
					return
				}
			}
		}
	}()
	body, err := io.ReadAll(io.LimitReader(r, (48<<20)+1))
	if err != nil || len(body) > 48<<20 {
		return 0, errors.New("invalid catalog size")
	}
	var docs []metadata.Document
	var credits map[string]metadata.Credit
	if digest != "" {
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != digest {
			return 0, errors.New("catalog checksum mismatch")
		}
		docs, credits, err = f.ReadShard(ctx, bytes.NewReader(body))
		f.Full = false
	} else {
		docs, err = f.Parse(ctx, body)
	}
	if err != nil {
		return 0, err
	}
	if err = rt.Pipeline.ReloadRules(ctx); err != nil {
		return 0, err
	}
	holder := "snapshot:" + rt.Owner
	_, ok, err := rt.acquireCursor(ctx, source, "incremental", holder)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.New("catalog already syncing")
	}
	defer rt.releaseCursor(context.Background(), source, "incremental", holder)
	a := catalogAdapter{feed: f, docs: docs}
	var res sources.Result
	err = pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		var enabled bool
		if e := tx.QueryRow(ctx, "SELECT enabled FROM sources WHERE id=$1 AND kind='metadata' FOR SHARE", source).Scan(&enabled); e != nil {
			return e
		}
		if !enabled {
			return errors.New("catalog no longer writable")
		}
		if err := checkWritable(ctx); err != nil {
			return err
		}
		if err := a.store(ctx, tx, rt.Pipeline.Engine(), &res); err != nil {
			return err
		}
		if digest != "" {
			batch := &pgx.Batch{}
			for k, v := range credits {
				batch.Queue(`UPDATE metadata_documents SET repository=$3,rights=$4,attribution=$5 WHERE source_id=$1 AND doc_key=$2
 AND (repository,rights,attribution) IS DISTINCT FROM ($3,$4,$5)`, source, k, v.Repository, v.Rights, v.Attribution)
			}
			if err := tx.SendBatch(ctx, batch).Close(); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO metadata_partitions(source_id,digest,records) SELECT $1,$2,$3 WHERE EXISTS(SELECT FROM source_cursors WHERE source_id=$1 AND lane='incremental' AND lease_owner=$4 AND lease_until>now()) ON CONFLICT(source_id,digest) DO UPDATE SET records=excluded.records`, source, digest, len(docs), holder)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return errors.New("lost import lease")
			}
			return nil
		}
		// Invalidate network validators so a later refresh can supersede this file.
		tag, err := tx.Exec(ctx, "UPDATE source_cursors SET cursor='{}',updated_at=now() WHERE source_id=$1 AND lane='incremental' AND lease_owner=$2", source, holder)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("lost catalog lease")
		}
		return nil
	})
	return res.Stats.NewItems, err
}

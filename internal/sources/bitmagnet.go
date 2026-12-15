package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// This integration is a fixed operator-configured service, like the renderer.
// Do not accept a URL from source config or follow redirects to another service.
type bitmagnet struct{ endpoint string }

func NewBitmagnet(endpoint string) (Adapter, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/graphql") {
		return nil, errors.New("LR_BITMAGNET_URL must be a fixed HTTP(S) endpoint ending in /graphql")
	}
	return &bitmagnet{endpoint: u.String()}, nil
}

func (*bitmagnet) Capabilities() []string { return []string{CapSync, CapLatest, CapBackfill} }

const torrentQuery = `query Radar($input: TorrentContentSearchQueryInput!) {
  torrentContent {
    search(input: $input) {
      hasNextPage
      items {
        contentType publishedAt updatedAt
        torrent {
          infoHash name size filesCount filesStatus updatedAt
        }
      }
    }
  }
}`

type torrentRow struct {
	ContentType            string
	PublishedAt, UpdatedAt time.Time
	Torrent                struct {
		InfoHash, Name, FilesStatus string
		Size                        int64
		FilesCount                  int
		Files                       []classify.File
		UpdatedAt                   time.Time
	}
}
type torrentPage struct {
	HasNextPage *bool
	Items       []torrentRow
}

func (a *bitmagnet) page(ctx context.Context, offset, limit int, history bool) (*torrentPage, error) {
	order := []map[string]any{{"field": "info_hash", "descending": false}}
	if !history {
		order = append([]map[string]any{{"field": "updated_at", "descending": true}}, order...)
	}
	input := map[string]any{"offset": offset, "limit": limit, "hasNextPage": true, "totalCount": false, "orderBy": order, "cached": false}
	var envelope struct{ TorrentContent struct{ Search *torrentPage } }
	if err := a.query(ctx, torrentQuery, map[string]any{"input": input}, &envelope); err != nil {
		return nil, err
	}
	page := envelope.TorrentContent.Search
	if page == nil || page.Items == nil || len(page.Items) > limit || (len(page.Items) == 0 && page.HasNextPage != nil && *page.HasNextPage) {
		return nil, errors.New("bitmagnet: incomplete GraphQL response")
	}
	return page, nil
}

func (a *bitmagnet) query(ctx context.Context, query string, variables map[string]any, out any) error {
	b, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("bitmagnet HTTP %d", resp.StatusCode)
	}
	var envelope struct {
		Errors []json.RawMessage
		Data   json.RawMessage
	}
	const maxBytes = 12 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return err
	}
	if len(body) > maxBytes {
		return errors.New("bitmagnet response too large, reduce item_budget")
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("bitmagnet response: %w", err)
	}
	if len(envelope.Errors) > 0 || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return errors.New("bitmagnet: GraphQL request failed")
	}
	return json.Unmarshal(envelope.Data, out)
}

// In bitmagnet v0.10 search includes filesCount but does not hydrate
// torrent.files. Use one batched request with a per-hash limit: a single
// huge collection must not consume all other torrents' file budgets.
func (a *bitmagnet) loadFiles(ctx context.Context, rows []torrentRow, stats *Stats) error {
	var q strings.Builder
	q.WriteString("query Files { torrent {")
	ids := map[string]string{}
	var keys []string
	for _, r := range rows {
		if r.Torrent.FilesStatus != "multi" || len(r.Torrent.Files) > 0 {
			continue
		}
		hash, ok := linkid.NormalizeBTIH(r.Torrent.InfoHash)
		if !ok || ids[hash] != "" {
			continue
		}
		alias := fmt.Sprintf("t%d", len(keys))
		ids[hash] = alias
		keys = append(keys, hash)
		// hash is a validated hex string, never an arbitrary GraphQL fragment.
		fmt.Fprintf(&q, " %s: files(input:{infoHashes:[%q], limit:100, totalCount:false, orderBy:[{field:size,descending:true}]}) { items { path size } }", alias, hash)
	}
	if len(keys) == 0 {
		return nil
	}
	q.WriteString(" } }")
	var data struct {
		Torrent map[string]struct{ Items []classify.File }
	}
	stats.Requests++
	if err := a.query(ctx, q.String(), nil, &data); err != nil {
		return err
	}
	for _, hash := range keys {
		if data.Torrent[ids[hash]].Items == nil {
			return errors.New("bitmagnet: incomplete files response")
		}
	}
	for i := range rows {
		t := &rows[i].Torrent
		hash, _ := linkid.NormalizeBTIH(t.InfoHash)
		if alias := ids[hash]; alias != "" && len(t.Files) == 0 {
			t.Files = data.Torrent[alias].Items
		}
	}
	return nil
}

func (r torrentRow) candidate(src string) (ingest.Candidate, bool) {
	t := r.Torrent
	hash, ok := linkid.NormalizeBTIH(t.InfoHash)
	name := strings.TrimSpace(t.Name)
	if !ok || name == "" || t.Size < 0 || r.UpdatedAt.IsZero() {
		return ingest.Candidate{}, false
	}
	meta := ingest.Meta{Upstream: "bitmagnet", UpstreamType: r.ContentType, Size: t.Size, FilesCount: max(0, t.FilesCount), FilesStatus: t.FilesStatus, UpstreamUpdatedAt: &r.UpdatedAt}
	if !t.UpdatedAt.IsZero() {
		meta.MetadataFetchedAt = &t.UpdatedAt
	}
	for _, f := range t.Files {
		if f.Path == "" || f.Size < 0 || strings.ContainsRune(f.Path, 0) {
			continue
		}
		meta.Files = append(meta.Files, classify.File{Path: cutPath(f.Path), Size: f.Size})
		if len(meta.Files) >= 100 {
			break
		}
	}
	if t.FilesStatus == "single" && len(meta.Files) == 0 {
		meta.Files = []classify.File{{Path: cutPath(name), Size: t.Size}}
		meta.FilesCount = 1
	}
	m := linkid.MagnetInfo{BTIH: hash, DisplayName: name}
	c := ingest.Candidate{SourceID: src, ItemKey: "btih:" + hash, PageURL: "dht:" + hash, Title: name, UpdateExisting: true, Meta: meta,
		Links: []ingest.CandidateLink{{URI: m.Canonical(), Evidence: "bitmagnet_infohash"}}}
	// 1999-01-01 is the database default for an unknown publication time.
	if !r.PublishedAt.IsZero() && !r.PublishedAt.Equal(time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC)) {
		c.PublishedAt = &r.PublishedAt
	}
	return c, true
}

// The two scheduler lanes have separate cursors. Incremental walks newest
// changes to the last completed watermark (overlapping ties). History scans
// hashes in a stable order. The worker stages rows and cursor atomically.
type torrentCursor struct {
	Offset  int       `json:"offset"`
	Since   time.Time `json:"since"`
	Head    time.Time `json:"head"`
	AtSince []string  `json:"at_since,omitempty"`
	AtHead  []string  `json:"at_head,omitempty"`
}

func (a *bitmagnet) Discover(ctx context.Context, env *Env, mode string, raw json.RawMessage) (*Result, error) {
	var cur torrentCursor
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &cur); err != nil || cur.Offset < 0 {
			return nil, errors.New("invalid bitmagnet cursor")
		}
	}
	res := &Result{Cursor: raw}
	history := mode == "backfill"
	budget := min(500, max(1, env.Source.ItemBudget))
	seen := map[string]bool{}
	for i := 0; i < min(10, max(1, env.Source.PageBudget)) && budget > 0; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return res, ctx.Err()
			case <-time.After(env.Source.RequestInterval()):
			}
		}
		limit := min(50, budget)
		res.Stats.Requests++
		page, err := a.page(ctx, cur.Offset, limit, history)
		if err != nil {
			return res, err
		}
		res.Stats.ListPages++
		res.Stats.ListItems += len(page.Items)
		end := len(page.Items) < limit
		if page.HasNextPage != nil {
			end = !*page.HasNextPage
		}
		rows := page.Items
		if !history {
			rows = rows[:0]
			for _, row := range page.Items {
				if !row.UpdatedAt.IsZero() && row.UpdatedAt.Before(cur.Since) {
					end = true
					break
				}
				if row.UpdatedAt.Equal(cur.Since) && slices.Contains(cur.AtSince, row.Torrent.InfoHash) {
					res.Stats.Skipped++
					continue
				}
				rows = append(rows, row)
			}
		}
		if err := a.loadFiles(ctx, rows, &res.Stats); err != nil {
			return res, err
		}
		for _, row := range rows {
			c, ok := row.candidate(env.Source.ID)
			if !ok {
				res.Stats.DetailErrors++
				continue
			}
			if seen[c.ItemKey] {
				res.Stats.Skipped++
				continue
			}
			seen[c.ItemKey] = true
			if !history {
				// Tied timestamps can arrive across several pages. Bound
				// cursor size; surplus ties are safe to replay by identity.
				if row.UpdatedAt.After(cur.Head) {
					cur.Head = row.UpdatedAt
					cur.AtHead = nil
				}
				if row.UpdatedAt.Equal(cur.Since) && len(cur.AtSince) < 500 {
					cur.AtSince = append(cur.AtSince, row.Torrent.InfoHash)
				} else if row.UpdatedAt.Equal(cur.Head) && len(cur.AtHead) < 500 {
					cur.AtHead = append(cur.AtHead, row.Torrent.InfoHash)
				}
			}
			res.Candidates = append(res.Candidates, c)
			res.Stats.Candidates++
			res.Stats.Links++
		}
		cur.Offset += len(page.Items)
		budget -= len(page.Items)
		if !history && (end || cur.Since.IsZero()) {
			// At first startup history covers everything below the first page.
			if cur.Head.After(cur.Since) {
				cur.Since, cur.AtSince = cur.Head, cur.AtHead
			}
			cur.Head = time.Time{}
			cur.AtHead = nil
			cur.Offset = 0
			end = true
		}
		res.Done = history && end
		res.Cursor, _ = json.Marshal(cur)
		if end {
			break
		}
	}
	if len(res.Candidates) == 0 {
		res.ZeroReason = ZeroNoUpdates
		if res.Stats.DetailErrors > 0 {
			res.ZeroReason = ZeroParseError
			return res, errors.New("bitmagnet: no valid metadata")
		}
	}
	return res, nil
}

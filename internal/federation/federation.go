// Package federation lets LinkRadar instances share what they collect.
//
// One instance runs as the central server ("hub"): it accepts batches from instances that
// opted in to sharing, and serves its whole library to instances allowed to sync from it.
// Every instance can be a participant: it pushes the resources it collected itself and/or
// pulls the hub's library. Both directions use the ordinary ingest pipeline, so a resource
// seen by many instances is stored once (links are deduplicated by their identity).
//
// Wire format: JSON {"items": [ingest.Candidate...], "cursor": "...", "more": bool}.
// Authentication: "Authorization: Bearer <instance token>", issued by the hub admin.
package federation

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/ingest"
)

// Source kinds involved in federation. Resources known only through these are never pushed
// back to the hub (no echo between instances).
const (
	KindPush = "federation_push" // participant: share local results with the hub
	KindPull = "federation_pull" // participant: sync the hub's library
	KindPeer = "peer"            // hub: one per instance that pushes data
	MaxBatch = 500
)

// Batch is the request/response body of push and export.
type Batch struct {
	Items  []ingest.Candidate `json:"items"`
	Cursor string             `json:"cursor,omitempty"`
	More   bool               `json:"more,omitempty"`
}

// Config is stored in the participant sources' config.
type Config struct {
	HubURL string `json:"hub_url"`
	Token  string `json:"token"`
}

// NewToken returns a fresh instance token and its stored hash.
func NewToken() (token, hash string) {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	token = "lrf_" + hex.EncodeToString(b)
	return token, HashToken(token)
}

// HashToken is how tokens are stored and looked up (tokens are never stored in clear).
func HashToken(t string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(t)))
	return hex.EncodeToString(sum[:])
}

// cursor is (content_updated_at, id) of the last exported resource.
type cursor struct {
	at time.Time
	id int64
}

func parseCursor(s string) cursor {
	at, id, ok := strings.Cut(s, "|")
	if !ok {
		return cursor{}
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	n, err2 := strconv.ParseInt(id, 10, 64)
	if err != nil || err2 != nil {
		return cursor{}
	}
	return cursor{t, n}
}

func (c cursor) String() string {
	return c.at.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(c.id, 10)
}

// Export returns up to limit published resources changed after the cursor, oldest first, as
// candidates, with the cursor to continue from. onlyLocal skips resources that this instance
// only knows through federation (so participants never echo the hub's data back).
func Export(ctx context.Context, pool *pgxpool.Pool, after string, limit int, onlyLocal bool) (Batch, error) {
	limit = max(1, min(limit, MaxBatch))
	cur := parseCursor(after)
	rows, err := pool.Query(ctx, `
		SELECT r.id, r.title, r.description, coalesce((SELECT c.name FROM categories c WHERE c.slug = r.category AND r.category <> 'uncategorized'), ''), r.meta, r.source_published_at, r.content_updated_at
		FROM resources r
		WHERE r.status = 'published' AND NOT r.is_test_data
 AND (EXISTS (SELECT FROM sources WHERE id='webcrawl' AND config @> '{"allow_sharing":true}')
 OR (r.origin_source<>'webcrawl' AND r.origin_source NOT LIKE 'web:%' AND NOT EXISTS (SELECT FROM resource_links lx JOIN link_occurrences ox ON ox.link_id=lx.id WHERE lx.resource_id=r.id AND (ox.source_id='webcrawl' OR ox.source_id LIKE 'web:%')))) AND (r.content_updated_at, r.id) > ($1, $2)
		  AND (NOT $4 OR EXISTS (
			SELECT 1 FROM resource_links l JOIN link_occurrences o ON o.link_id = l.id JOIN sources s ON s.id = o.source_id
			WHERE l.resource_id = r.id AND s.kind NOT IN ('federation_pull', 'peer')))
		ORDER BY r.content_updated_at, r.id
		LIMIT $3`, cur.at, cur.id, limit+1, onlyLocal)
	if err != nil {
		return Batch{}, err
	}
	type res struct {
		c  ingest.Candidate
		id int64
		at time.Time
	}
	var list []res
	var ids []int64
	for rows.Next() {
		var x res
		var meta []byte
		if err := rows.Scan(&x.id, &x.c.Title, &x.c.Description, &x.c.SourceCategory, &meta, &x.c.PublishedAt, &x.at); err != nil {
			rows.Close()
			return Batch{}, err
		}
		_ = json.Unmarshal(meta, &x.c.Meta)
		x.c.Meta.Files = nil // listings stay local; size and counts travel
		x.c.ItemKey = "r" + strconv.FormatInt(x.id, 10)
		list = append(list, x)
		ids = append(ids, x.id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Batch{}, err
	}
	b := Batch{More: len(list) > limit}
	if b.More {
		list, ids = list[:limit], ids[:limit]
	}
	if len(list) == 0 {
		b.Cursor = after
		return b, nil
	}
	idx := map[int64]int{}
	for i, x := range list {
		idx[x.id] = i
	}
	lrows, err := pool.Query(ctx, `SELECT resource_id, raw_uri, share_code FROM resource_links
		WHERE resource_id = ANY($1) AND status = 'active' ORDER BY id`, ids)
	if err != nil {
		return Batch{}, err
	}
	for lrows.Next() {
		var id int64
		var l ingest.CandidateLink
		if err := lrows.Scan(&id, &l.URI, &l.Code); err != nil {
			lrows.Close()
			return Batch{}, err
		}
		if l.Code != "" {
			l.CodeEvidence = "federation"
		}
		list[idx[id]].c.Links = append(list[idx[id]].c.Links, l)
	}
	lrows.Close()
	prows, err := pool.Query(ctx, `SELECT DISTINCT ON (l.resource_id) l.resource_id, o.page_url
		FROM link_occurrences o JOIN resource_links l ON l.id = o.link_id
		WHERE l.resource_id = ANY($1) AND o.page_url LIKE 'http%'
		ORDER BY l.resource_id, o.first_seen_at`, ids)
	if err != nil {
		return Batch{}, err
	}
	for prows.Next() {
		var id int64
		var u string
		if prows.Scan(&id, &u) == nil {
			list[idx[id]].c.PageURL = u
		}
	}
	prows.Close()
	for _, x := range list {
		if len(x.c.Links) > 0 {
			b.Items = append(b.Items, x.c)
		}
	}
	last := list[len(list)-1]
	b.Cursor = cursor{last.at, last.id}.String()
	return b, nil
}

// Sanitize prepares a candidate received from another instance for local ingest under
// sourceID. Item keys are namespaced so they never collide with local ones.
func Sanitize(c ingest.Candidate, sourceID, prefix string) (ingest.Candidate, bool) {
	c.SourceID = sourceID
	c.ItemKey = prefix + truncate(strings.TrimSpace(c.ItemKey), 200)
	c.IsTest = false
	c.UpdateExisting = false
	c.Title = truncate(strings.TrimSpace(c.Title), 500)
	c.Description = truncate(c.Description, 20000)
	c.SourceCategory = truncate(c.SourceCategory, 100)
	if !strings.HasPrefix(c.PageURL, "http://") && !strings.HasPrefix(c.PageURL, "https://") {
		c.PageURL = ""
	}
	if len(c.Links) > 50 {
		c.Links = c.Links[:50]
	}
	if len(c.Meta.Files) > 0 {
		c.Meta.Files = nil
	}
	return c, c.Title != "" && len(c.Links) > 0 && c.ItemKey != prefix
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}

// Client talks to a hub.
type Client struct {
	Hub   *url.URL
	Token string
	HTTP  *http.Client
}

// NewClient validates the hub address.
func NewClient(cfg Config) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(cfg.HubURL), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("中心服务器地址无效")
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("缺少实例令牌")
	}
	return &Client{Hub: u, Token: strings.TrimSpace(cfg.Token), HTTP: &http.Client{Timeout: 90 * time.Second}}, nil
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Hub.String()+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "LinkRadar-federation/1")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = strings.TrimSpace(string(data[:min(len(data), 200)]))
		}
		return fmt.Errorf("中心服务器返回 HTTP %d：%s", resp.StatusCode, e.Error)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// Push sends a batch to the hub and returns how many items it accepted.
func (c *Client) Push(ctx context.Context, items []ingest.Candidate) (int, error) {
	var r struct {
		Accepted int `json:"accepted"`
	}
	err := c.do(ctx, http.MethodPost, "/api/federation/v1/push", Batch{Items: items}, &r)
	return r.Accepted, err
}

// Pull fetches the next batch of the hub's library after cursor.
func (c *Client) Pull(ctx context.Context, after string, limit int) (Batch, error) {
	var b Batch
	q := url.Values{"cursor": {after}, "limit": {strconv.Itoa(limit)}}
	err := c.do(ctx, http.MethodGet, "/api/federation/v1/export?"+q.Encode(), nil, &b)
	return b, err
}

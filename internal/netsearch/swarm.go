package netsearch

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/dht"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

type swarmEngine struct{}

func (swarmEngine) ID() string   { return "swarm" }
func (swarmEngine) Name() string { return capabilities["swarm"].Name }
func (swarmEngine) Home() string { return "" }

// Never forward submitted identifiers. Only re-resolve hashes independently
// discovered by this instance, over its already-enabled direct DHT transport.
func (swarmEngine) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	if c == nil || c.Pool == nil || c.Fetch == nil || c.Background || !sources.NativeDHTEnabled() || textsearch.SensitiveKeyword(kw) {
		return nil, nil
	}
	if proxy, _ := c.Fetch.ProxyInfo(); proxy != "" {
		return nil, nil
	}
	q := textsearch.ParseQuery(kw).TSQuery()
	if q == "" {
		return nil, nil
	}
	var limit, ms int
	var data []byte
	err := c.Pool.QueryRow(ctx, `SELECT least(s.item_budget,8),s.request_interval_ms,sc.cursor FROM sources s
	JOIN source_cursors sc ON sc.source_id=s.id AND sc.lane='incremental'
	WHERE s.id='native-dht' AND s.enabled AND s.item_budget>0 AND coalesce(s.cooldown_until<=now(),true)`).Scan(&limit, &ms, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cur dht.Cursor
	if err = json.Unmarshal(data, &cur); err != nil {
		return nil, err
	}
	if len(cur.Routes) == 0 {
		return nil, nil
	}
	rows, err := c.Pool.Query(ctx, `SELECT DISTINCT substr(l.identity,6) FROM
	(SELECT id FROM resources WHERE status='published' AND NOT is_test_data AND category<>'adult'
	  AND search_tsv @@ $1::tsquery LIMIT 256) r
	JOIN resource_links l ON l.resource_id=r.id WHERE l.status='active' AND l.provider='magnet'
	AND l.identity ~ '^btih:[0-9a-f]{40}$' AND EXISTS (SELECT FROM link_occurrences o
	WHERE o.link_id=l.id AND o.source_id='native-dht') LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	hashes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for i := range hashes {
		if !c.claim() {
			hashes = hashes[:i]
			break
		}
	}
	items, stats, err := dht.Refresh(ctx, cur, hashes, time.Duration(ms)*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if stats.Queries > 0 && stats.Replies == 0 {
		return nil, errors.New("dht_unreachable")
	}
	var hits []Hit
	for _, t := range items {
		a := sources.VerifiedTorrent(t)
		hits = append(hits, Hit{Key: a.ItemKey, Title: a.Title, PageURL: a.PageURL, Meta: a.Meta, Links: a.Links})
	}
	return hits, nil
}

package dht

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"strings"
	"time"
)

type Options struct {
	Bootstrap        string
	Samples, Lookups int
	Timeout, Spacing time.Duration
	Known            func(context.Context, string) bool
}
type pending struct {
	Hash     string         `json:"hash"`
	From     netip.AddrPort `json:"router"`
	Attempts int            `json:"attempts,omitempty"`
}

// Cursor holds a bounded queue and routing hints. Peer endpoints and the
// contents of torrent files are never persisted.
type Cursor struct {
	Queue    []pending        `json:"queue,omitempty"`
	Cooldown map[string]int64 `json:"cooldown,omitempty"`
	Routers  []netip.AddrPort `json:"routers,omitempty"`
}
type Stats struct {
	Queries, Datagrams, Replies, Samples, Hashes, Known, Lookups, Peers, Connections, Verified int
}

func Crawl(ctx context.Context, opts Options, cur *Cursor) ([]Metadata, Stats, error) {
	boot := routers
	if strings.TrimSpace(opts.Bootstrap) != "" {
		var roots []node
		seen := map[netip.Addr]bool{}
		for _, raw := range strings.Split(opts.Bootstrap, ",") {
			ap, err := netip.ParseAddrPort(strings.TrimSpace(raw))
			if err != nil || !public(ap) || len(roots) >= 8 {
				return nil, Stats{}, errors.New("DHT bootstrap must contain up to eight public IPv4 endpoints")
			}
			if !seen[ap.Addr()] {
				seen[ap.Addr()] = true
				roots = append(roots, node{addr: ap})
			}
		}
		boot = func(context.Context) []node { return roots }
	}
	return crawl(ctx, opts, cur, public, boot, 1200*time.Millisecond)
}

func crawl(ctx context.Context, opts Options, cur *Cursor, allow func(netip.AddrPort) bool, bootstrap func(context.Context) []node, wait time.Duration) ([]Metadata, Stats, error) {
	ctx, cancel := context.WithTimeout(ctx, min(max(opts.Timeout, 5*time.Second), 2*time.Minute))
	defer cancel()
	var stats Stats
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, stats, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	c := client{conn: conn, id: random(20), spacing: max(opts.Spacing, 80*time.Millisecond), wait: wait, allow: allow,
		nodes: map[netip.Addr]node{}, stats: &stats}
	var roots []node
	for _, ap := range cur.Routers {
		if allow(ap) {
			roots = append(roots, node{addr: ap})
		}
		if len(roots) == 5 {
			break
		}
	}
	var active []netip.AddrPort
	find := func(nodes []node) {
		for _, a := range c.round(ctx, "find_node", random(20), nodes) {
			active = append(active, a.addr)
		}
	}
	if len(roots) > 0 {
		find(roots)
	}
	if len(c.nodes) < 8 {
		boot := bootstrap(ctx)
		find(boot)
		// One retry for lossy UDP, with new transaction IDs and a fresh target.
		if len(boot) > 0 && stats.Replies == 0 && ctx.Err() == nil {
			c.wait = 2 * time.Second
			find(boot)
			c.wait = wait
		}
	}
	if stats.Replies == 0 {
		return nil, stats, nil
	}

	if cur.Cooldown == nil {
		cur.Cooldown = map[string]int64{}
	}
	for key, until := range cur.Cooldown {
		if until <= time.Now().Unix() {
			delete(cur.Cooldown, key)
		}
	}
	seen := map[string]bool{}
	if len(cur.Queue) > 256 {
		cur.Queue = cur.Queue[:256]
	}
	for _, task := range cur.Queue {
		seen[task.Hash] = true
	}
	// Drain the backlog before requesting more samples. One reply can
	// contain hundreds of hashes, many of which go stale in a long queue.
	if len(cur.Queue) < 2*min(max(opts.Lookups, 1), 12) {
		c.sample(ctx, min(max(opts.Samples, 1), 32), cur, seen, &active)
	}
	if len(active) > 0 {
		// Prefer new responsive nodes over repeatedly contacting bootstrap routers.
		cur.Routers = cur.Routers[:0]
		for i := len(active) - 1; i >= 0 && len(cur.Routers) < 8; i-- {
			cur.Routers = append(cur.Routers, active[i])
		}
	}
	var out []Metadata
	var retry []pending
	for len(cur.Queue) > 0 && stats.Lookups < min(max(opts.Lookups, 1), 12) && stats.Queries < 100 && ctx.Err() == nil {
		task := cur.Queue[0]
		cur.Queue = cur.Queue[1:]
		h, err := hex.DecodeString(task.Hash)
		if err != nil || len(h) != 20 {
			continue
		}
		if opts.Known != nil && opts.Known(ctx, task.Hash) {
			stats.Known++
			continue
		}
		stats.Lookups++
		peers := c.peers(ctx, string(h), task.From)
		meta, ok := c.fetchFromPeers(ctx, peers, string(h))
		if ok {
			stats.Verified++
			out = append(out, meta)
		}
		if !ok && task.Attempts < 1 {
			task.Attempts++
			retry = append(retry, task)
		}
	}
	cur.Queue = append(cur.Queue, retry...)
	return out, stats, nil
}

// At most two staggered connections per hash, four attempts in total.
// A stalled handshake need not consume the whole lookup budget. Always
// join both attempts before moving on and count only the winning metadata.
func (c *client) fetchFromPeers(ctx context.Context, peers []netip.AddrPort, hash string) (Metadata, bool) {
	peers = peers[:min(4, len(peers))]
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan Metadata, 2)
	var winner Metadata
	var next time.Time
	active := 0
	for active > 0 || (len(peers) > 0 && ctx.Err() == nil) {
		var launch <-chan time.Time
		if active < 2 && len(peers) > 0 && ctx.Err() == nil {
			launch = time.After(max(0, time.Until(next)))
		}
		if active == 0 && launch == nil {
			break
		}
		select {
		case <-launch:
			if ctx.Err() != nil {
				continue
			}
			peer := peers[0]
			peers = peers[1:]
			next = time.Now().Add(max(c.spacing, 250*time.Millisecond))
			active++
			c.stats.Connections++
			go func() {
				m, err := c.metadata(ctx, peer, hash)
				if err != nil {
					m = Metadata{}
				}
				results <- m
			}()
		case meta := <-results:
			active--
			if meta.Hash != "" && winner.Hash == "" {
				winner = meta
				cancel()
			}
		}
	}
	return winner, winner.Hash != ""
}

func routerKey(ip netip.Addr) string {
	sum := sha256.Sum256(ip.AsSlice())
	return hex.EncodeToString(sum[:12])
}

func (c *client) sample(ctx context.Context, budget int, cur *Cursor, seen map[string]bool, active *[]netip.AddrPort) {
	asked := map[netip.Addr]bool{}
	for ip := range c.nodes {
		if cur.Cooldown[routerKey(ip)] > time.Now().Unix() {
			asked[ip] = true
		}
	}
	for budget > 0 && ctx.Err() == nil && len(cur.Queue) < 48 && len(cur.Cooldown) < 4096 {
		target := random(20)
		batch := c.closest(target, asked)
		eligible := batch[:0]
		for _, n := range batch {
			ip := n.addr.Addr()
			asked[ip] = true
			if cur.Cooldown[routerKey(ip)] <= time.Now().Unix() && len(eligible) < budget {
				eligible = append(eligible, n)
			}
		}
		if len(batch) == 0 {
			break
		}
		if len(eligible) == 0 {
			continue
		}
		budget -= len(eligible)
		for _, a := range c.round(ctx, "sample_infohashes", target, eligible) {
			iv, ok := a.r["interval"].(int64)
			if !ok || iv < 0 || iv > 21600 {
				continue
			}
			cur.Cooldown[routerKey(a.addr.Addr())] = time.Now().Unix() + max(60, iv) + 1
			raw, ok := a.r["samples"].(string)
			if !ok || len(raw)%20 != 0 {
				continue
			}
			c.stats.Samples++
			*active = append(*active, a.addr)
			// Bound the influence of any one sampler and keep the next
			// round open to other routers.
			for n := 0; n < 12 && len(raw) > 0 && len(cur.Queue) < 64; n++ {
				hash := hex.EncodeToString([]byte(raw[:20]))
				raw = raw[20:]
				if seen[hash] {
					continue
				}
				c.stats.Hashes++
				seen[hash] = true
				cur.Queue = append(cur.Queue, pending{Hash: hash, From: a.addr})
			}
		}
	}
}

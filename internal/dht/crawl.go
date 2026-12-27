package dht

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"
)

// Larger batches require explicit source settings. Small installations and
// targeted refreshes keep the conservative clocks and in-flight limits.
const MaxLookups = 768
const MaxSamplers = 128
const MinSpacingMS = 10

func pacing(limit int, requested time.Duration) (udp, tcp time.Duration, workers int) {
	udp, tcp, workers = 35*time.Millisecond, 50*time.Millisecond, 12
	if limit > 128 && requested >= MinSpacingMS*time.Millisecond && requested < udp {
		udp, tcp = requested, requested
		workers = min(80, int(time.Second/requested))
	}
	return max(udp, requested), max(tcp, requested), min(limit, workers)
}

// CoolingBatch returns only router keys whose advertised interval has not
// elapsed. Workers checkpoint new cooldowns together with their cursor.
type CoolingBatch func(context.Context, []string) ([]string, error)

type Options struct {
	Cooling          CoolingBatch
	targets          []string
	Bootstrap        string
	Samples, Lookups int
	Timeout, Spacing time.Duration
	KnownBatch       func(context.Context, []string) map[string]bool
	Known            func(context.Context, string) bool
}
type pending struct {
	Hash     string         `json:"hash"`
	From     netip.AddrPort `json:"router"`
	Attempts int            `json:"attempts,omitempty"`
	HadPeers bool           `json:"had_peers,omitempty"`
}

type routeHint struct {
	ID         string         `json:"id"`
	Addr       netip.AddrPort `json:"addr"`
	Seen       int64          `json:"seen"`
	Sampler    bool           `json:"sampler,omitempty"`
	Productive bool           `json:"productive,omitempty"`
}

// Cursor holds a bounded queue and routing hints. Peer endpoints and the
// contents of torrent files are never persisted.
type Cursor struct {
	Yield    []lookupYield    `json:"lookup_yield,omitempty"`
	Routes   []routeHint      `json:"routes,omitempty"`
	Queue    []pending        `json:"queue,omitempty"`
	Cooldown map[string]int64 `json:"cooldown,omitempty"`
	Routers  []netip.AddrPort `json:"routers,omitempty"`
}
type Stats struct {
	RetryQueries, RetryVerified, RetryReserve    int
	BootstrapReplies, Sampled, HashMismatch      int
	Connected, Negotiated, Private, RetryLookups int
	Queries, SendErrors, Datagrams, Replies      int
	Samples, Hashes, Known, Lookups, WithPeers   int
	Peers, Connections, Verified, Expired        int
	TCPTimeouts, IOErrors, InvalidMetadata       int
	Timeouts, Reused, SamplerHits                int
}

// Refresh verifies known local routing hints using the same peer protocol as
// discovery. It never samples unrelated hashes or advances the crawler cursor.
func Refresh(ctx context.Context, cur Cursor, hashes []string, spacing time.Duration) ([]Metadata, Stats, error) {
	if len(hashes) == 0 || len(cur.Routes) == 0 {
		return nil, Stats{}, nil
	}
	opts := Options{targets: hashes, Lookups: min(len(hashes), 8), Spacing: spacing, Timeout: 7 * time.Second}
	return crawl(ctx, opts, &cur, public, nil, 1200*time.Millisecond)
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
	limit := min(max(opts.Lookups, 1), MaxLookups)
	queueLimit := max(256, 2*limit)
	udp, _, _ := pacing(limit, opts.Spacing)
	c := client{conn: conn, id: random(20), spacing: udp, wait: wait, allow: allow,
		nodes: map[netip.Addr]node{}, stats: &stats}

	c.budget = max(100, limit*4)
	c.routes = map[netip.Addr]routeHint{}
	now := time.Now().Unix()
	for _, hint := range cur.Routes {
		id, err := hex.DecodeString(hint.ID)
		if err != nil || len(id) != 20 || !allow(hint.Addr) || hint.Seen < now-routeLifetime(hint) || hint.Seen > now {
			continue
		}
		ip := hint.Addr.Addr()
		c.nodes[ip] = node{string(id), hint.Addr}
		c.routes[ip] = hint
		if len(c.nodes) >= 96 {
			break
		}
	}
	stats.Reused = len(c.nodes)
	if opts.targets != nil {
		if len(c.nodes) == 0 {
			return nil, stats, nil
		}
		cur.Queue = nil
		seen := map[string]bool{}
		for _, hash := range opts.targets {
			if len(hash) != 40 || seen[hash] || hash == strings.Repeat("0", 40) {
				continue
			}
			if _, err := hex.DecodeString(hash); err != nil {
				continue
			}
			seen[hash] = true
			cur.Queue = append(cur.Queue, pending{Hash: hash, Attempts: 1})
			if len(cur.Queue) >= limit {
				break
			}
		}
		c.budget = limit * 6
		items := c.resolve(ctx, cur, opts, limit)
		return items, stats, nil
	}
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
	if len(cur.Queue) > queueLimit {
		cur.Queue = ordered(cur.Queue, limit, cur.lowRetryYield())[:queueLimit]
	}
	fresh := 0
	for _, t := range cur.Queue {
		if t.Attempts == 0 && allow(t.From) {
			fresh++
		}
	}
	available := 0
	for ip := range c.nodes {
		if cur.Cooldown[routerKey(ip)] <= now {
			available++
		}
	}
	// At high volume many responsive nodes are still cooling down, or
	// cannot sample. Refresh referrals without resampling those nodes.
	// Persisted sampler cooldowns aren't in cur.Cooldown. A full routing
	// table can still have zero eligible nodes. Refresh referrals before
	// spending a batch querying only the previous round's responders.
	if (limit > 128 || (opts.Cooling != nil && limit >= 32)) && stats.Reused >= 8 && fresh < limit {
		find(c.nearest(random(20), nil, 8))
	} else if available < 4 && stats.Reused >= 8 && fresh < limit {
		near := c.closest(random(20), nil)
		find(near)
	}
	if len(roots) > 0 && len(c.nodes) < 8 && fresh < limit {
		find(roots)
	}
	if len(c.nodes) < 8 && fresh < limit {
		boot := bootstrap(ctx)
		priorReplies := stats.Replies
		find(boot)
		// One retry for lossy UDP, with new transaction IDs and a fresh target.
		if len(boot) > 0 && stats.Replies == 0 && ctx.Err() == nil {
			c.wait = 2 * time.Second
			find(boot)
			c.wait = wait
		}
		stats.BootstrapReplies += stats.Replies - priorReplies
	}
	if stats.Replies == 0 && len(c.nodes) == 0 && len(cur.Queue) == 0 {
		if stats.Queries == 0 {
			return nil, stats, errors.New("DHT bootstrap: no usable router addresses")
		}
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

	unique := cur.Queue[:0]
	for _, task := range cur.Queue {
		if seen[task.Hash] {
			continue
		}
		seen[task.Hash] = true
		unique = append(unique, task)
	}
	// A queue full of retries should not suppress fresh samples.
	cur.Queue = unique
	if fresh < limit && len(cur.Queue) < queueLimit {
		goal := min(queueLimit, len(cur.Queue)+limit-fresh+max(8, limit/10))
		if err := c.sample(ctx, min(max(opts.Samples, 1), MaxSamplers), cur, seen, &active, goal, opts.Cooling); err != nil && ctx.Err() == nil {
			return nil, stats, err
		}
	}
	if len(active) > 0 {
		// Prefer new responsive nodes over repeatedly contacting bootstrap routers.
		cur.Routers = cur.Routers[:0]
		for i := len(active) - 1; i >= 0 && len(cur.Routers) < 8; i-- {
			cur.Routers = append(cur.Routers, active[i])
		}
	}
	if opts.KnownBatch != nil && len(cur.Queue) > 0 {
		hashes := make([]string, 0, len(cur.Queue))
		for _, t := range cur.Queue {
			hashes = append(hashes, t.Hash)
		}
		if known := opts.KnownBatch(ctx, hashes); known != nil {
			opts.Known = func(_ context.Context, h string) bool { return known[h] }
		}
	}
	c.shortRetry = limit >= 32 && cur.lowRetryYield()
	out := c.resolve(ctx, cur, opts, limit)
	if ctx.Err() == nil && stats.Replies > 0 && stats.Lookups > 0 {
		cur.recordYield(stats)
	}
	// Only carry confirmed KRPC responders, never third-party referrals.
	cur.retainRoutes(c.routes)
	if stats.Replies == 0 && stats.Queries > 0 && stats.Reused > 0 && ctx.Err() == nil {
		// A dead routing table must not prevent fresh bootstrapping.
		cur.Routes = nil
		before := stats.Replies
		find(bootstrap(ctx))
		stats.BootstrapReplies += stats.Replies - before
	}
	return out, stats, nil
}

// A 30-minute sample interval plus the guard second used to outlive
// the route itself. Give verified samplers a short reuse window.
func routeLifetime(h routeHint) int64 {
	if h.Sampler && h.Productive {
		return 2100
	}
	return 1800
}

// Save up to a quarter of the routing table for productive samplers
// that will be eligible again within the hint lifetime. Otherwise
// get_peers traffic can evict them before their BEP 51 interval expires.
func (cur *Cursor) retainRoutes(routes map[netip.Addr]routeHint) {
	var proven, recent []routeHint
	for ip, h := range routes {
		if h.Sampler && h.Productive && cur.Cooldown[routerKey(ip)] <= h.Seen+routeLifetime(h) {
			proven = append(proven, h)
		} else {
			recent = append(recent, h)
		}
	}
	newest := func(h []routeHint) { sort.Slice(h, func(i, j int) bool { return h[i].Seen > h[j].Seen }) }
	newest(proven)
	n := min(len(proven), 24)
	recent = append(recent, proven[n:]...)
	newest(recent)
	cur.Routes = append(proven[:n:n], recent[:min(len(recent), 96-n)]...)
}

// Reserve part of each run for retries without delaying new samples behind
// every unreachable swarm from the previous run. Preserve FIFO within each group.
func interleave(tasks []pending) []pending {
	byIP := make(map[netip.Addr][]pending)
	var order []netip.Addr
	for _, t := range tasks {
		ip := t.From.Addr()
		if len(byIP[ip]) == 0 {
			order = append(order, ip)
		}
		byIP[ip] = append(byIP[ip], t)
	}
	out := make([]pending, 0, len(tasks))
	for len(out) < len(tasks) {
		for _, ip := range order {
			if q := byIP[ip]; len(q) > 0 {
				out = append(out, q[0])
				byIP[ip] = q[1:]
			}
		}
	}
	return out
}

// Keep only aggregate counts over eight complete discovery runs. A fresh
// sample uses one direct get_peers. Account for the actual fan-out on retry.
// No per-peer history, metadata, or refresh/search traffic enters the window.
type lookupYield struct {
	Fresh, FreshVerified, RetryQueries, RetryVerified uint16
}

func (c *Cursor) recordYield(s Stats) {
	if n := len(c.Yield); n >= 8 {
		c.Yield = c.Yield[n-7:]
	}
	c.Yield = append(c.Yield, lookupYield{
		Fresh: uint16(s.Lookups - s.RetryLookups), FreshVerified: uint16(s.Verified - s.RetryVerified),
		RetryQueries: uint16(s.RetryQueries), RetryVerified: uint16(s.RetryVerified),
	})
}

func (c *Cursor) lowRetryYield() bool {
	if len(c.Yield) > 8 {
		return false
	}
	var fresh, verified, retries, hits int64
	for _, r := range c.Yield {
		fresh += int64(r.Fresh)
		verified += int64(r.FreshVerified)
		retries += int64(r.RetryQueries)
		hits += int64(r.RetryVerified)
	}
	return fresh >= 96 && verified >= 4 && retries >= 32 && 2*hits*fresh < verified*retries
}

func retryReserve(limit int, limited bool) int {
	if limit < 4 {
		return 0
	}
	if limited {
		return (limit + 31) / 32
	}
	return (limit + 7) / 8
}

func ordered(queue []pending, limit int, limited bool) []pending {
	var fresh, retry, silent []pending
	for _, t := range queue {
		if t.Attempts == 0 {
			fresh = append(fresh, t)
		} else if t.HadPeers {
			retry = append(retry, t)
		} else {
			silent = append(silent, t)
		}
	}
	// BEP 51 returns hashes in blocks from a single router. Round-robin
	// across the blocks to avoid hammering one router or spending an entire
	// run on a stale sample. Give each pending hash at most one retry.
	fresh = interleave(fresh)
	// Fresh queries go directly to a sampler. One retry can take four
	// datagrams. Prefer retrying live swarms, while keeping a slot for
	// silent hashes and allowing either class to fill unused capacity.
	reserve := retryReserve(limit, limited)
	n := min(len(fresh), limit-reserve)
	retry, silent = interleave(retry), interleave(silent)
	live := min(len(retry), max(1, limit-n-1))
	out := append([]pending{}, fresh[:n]...)
	out = append(out, retry[:live]...)
	out = append(out, silent...)
	out = append(out, retry[live:]...)
	return append(out, fresh[n:]...)
}

func (c *client) resolve(ctx context.Context, cur *Cursor, opts Options, limit int) []Metadata {
	type result struct {
		task        pending
		meta        Metadata
		stats       Stats
		interrupted bool
	}
	// Only the caller owns the UDP socket, routing table, stats and cursor.
	// Each worker has a private counter and shares the TCP pacing clock.
	_, delay, workers := pacing(limit, opts.Spacing)
	tick := time.NewTicker(max(delay, c.spacing))
	defer tick.Stop()
	results := make(chan result, limit)
	slots := make(chan struct{}, workers)
	// Dialing is cheap relative to allocating the peer-declared metadata.
	// Keep a separate bound on simultaneous transfers even on busy networks.
	transfers := make(chan struct{}, 16)
	c.stats.RetryReserve = retryReserve(limit, c.shortRetry)
	cur.Queue = ordered(cur.Queue, limit, c.shortRetry)
	// A reservation alone doesn't bound retries when BEP 51 returns
	// few new hashes. Keep excess work for a later run within trimRetries.
	var deferred []pending
	maxRetry := limit
	if c.shortRetry {
		maxRetry = retryReserve(limit, false)
	}
	submitted := 0
	for len(cur.Queue) > 0 && c.stats.Lookups < limit && c.remaining() > 0 && ctx.Err() == nil {
		// pump already limits in-flight packets. Keep filling its window
		// instead of waiting for the slowest node every 32 hashes.
		var tasks []pending
		for len(cur.Queue) > 0 && len(tasks) < c.remaining() && c.stats.Lookups < limit && ctx.Err() == nil {
			task := cur.Queue[0]
			cur.Queue = cur.Queue[1:]
			h, err := hex.DecodeString(task.Hash)
			if err != nil || len(h) != 20 {
				continue
			}
			if opts.Known != nil && opts.Known(ctx, task.Hash) {
				c.stats.Known++
				continue
			}
			if task.Attempts > 0 {
				if c.stats.RetryLookups >= maxRetry {
					deferred = append(deferred, task)
					continue
				}
				c.stats.RetryLookups++
			}
			c.stats.Lookups++
			tasks = append(tasks, task)
		}
		submitted += len(tasks)
		peers := c.lookup(ctx, tasks, func(task pending, addrs []netip.AddrPort) {
			c.stats.WithPeers++
			worker := client{allow: c.allow, spacing: c.spacing, stats: &Stats{}, dialTick: tick.C, transfers: transfers}
			go func(t pending, addrs []netip.AddrPort) {
				slots <- struct{}{}
				defer func() { <-slots }()
				h, _ := hex.DecodeString(t.Hash)
				m, _ := worker.fetchFromPeers(ctx, addrs, string(h))
				results <- result{t, m, *worker.stats, ctx.Err() != nil}
			}(task, addrs)
		})
		for _, task := range tasks {
			if len(peers[task.Hash]) == 0 {
				results <- result{task: task, interrupted: ctx.Err() != nil || c.remaining() <= 0}
			}
		}
	}
	cur.Queue = append(cur.Queue, deferred...)
	var out []Metadata
	for i := 0; i < submitted; i++ {
		r := <-results
		c.stats.Connected += r.stats.Connected
		c.stats.Negotiated += r.stats.Negotiated
		c.stats.Private += r.stats.Private
		c.stats.Connections += r.stats.Connections
		c.stats.TCPTimeouts += r.stats.TCPTimeouts
		c.stats.IOErrors += r.stats.IOErrors
		c.stats.InvalidMetadata += r.stats.InvalidMetadata
		c.stats.HashMismatch += r.stats.HashMismatch
		if r.meta.Hash != "" {
			c.stats.Verified++
			if r.task.Attempts > 0 {
				c.stats.RetryVerified++
			} else if hint, ok := c.routes[r.task.From.Addr()]; ok && hint.Addr == r.task.From && hint.Sampler {
				hint.Productive = true
				c.routes[r.task.From.Addr()] = hint
			}
			out = append(out, r.meta)
		} else if r.stats.Private == 0 && (r.interrupted || r.task.Attempts == 0) {
			if !r.interrupted {
				r.task.Attempts++
				r.task.HadPeers = r.stats.Connections > 0
			}
			cur.Queue = append(cur.Queue, r.task)
		}
	}
	// Retain at most one round of failed lookups. A long tail of dead
	// swarms must not consume all queue slots and starve new BEP 51 samples.
	cur.Queue, c.stats.Expired = trimRetries(cur.Queue, limit)
	return out
}

func trimRetries(queue []pending, limit int) ([]pending, int) {
	count := 0
	for _, task := range queue {
		if task.Attempts > 0 {
			count++
		}
	}
	drop := max(0, count-limit)
	keep := queue[:0]
	for _, task := range queue {
		if task.Attempts != 0 && drop > 0 {
			drop--
			continue
		}
		keep = append(keep, task)
	}
	return keep, len(queue) - len(keep)
}

// At most two staggered connections per hash. Extra alternatives share
// the same dial clock and only run after earlier attempts fail.
// A stalled handshake need not consume the whole lookup budget. Always
// join both attempts before moving on and count only the winning metadata.
func (c *client) fetchFromPeers(ctx context.Context, peers []netip.AddrPort, hash string) (Metadata, bool) {
	peers = peers[:min(peerLimit, len(peers))]
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type attempt struct {
		stats Stats
		meta  Metadata
		err   error
	}
	results := make(chan attempt, 2)
	var winner Metadata
	var next time.Time
	active := 0
	for active > 0 || (len(peers) > 0 && ctx.Err() == nil) {
		var launch, wait <-chan time.Time
		if active < 2 && len(peers) > 0 && ctx.Err() == nil {
			if c.dialTick == nil {
				launch = time.After(max(0, time.Until(next)))
			} else if d := time.Until(next); d > 0 {
				wait = time.After(d)
			} else {
				launch = c.dialTick
			}
		}
		if active == 0 && launch == nil && wait == nil {
			break
		}
		select {
		case <-wait:
			continue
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
				var st Stats
				attemptClient := client{allow: c.allow, stats: &st, transfers: c.transfers}
				m, err := attemptClient.metadata(ctx, peer, hash)
				results <- attempt{st, m, err}
			}()
		case a := <-results:
			c.stats.Connected += a.stats.Connected
			c.stats.Negotiated += a.stats.Negotiated
			active--
			if a.err != nil {
				var ne net.Error
				switch {
				case ctx.Err() != nil: // cancelled hedge or end of the run
				case errors.Is(a.err, errHashMismatch):
					c.stats.HashMismatch++
					c.stats.InvalidMetadata++
				case errors.Is(a.err, errPrivate):
					c.stats.Private++
					cancel()
				case errors.As(a.err, &ne) && ne.Timeout():
					c.stats.TCPTimeouts++
				case errors.Is(a.err, errMetadata) || errors.Is(a.err, errEncoding):
					c.stats.InvalidMetadata++
				default:
					c.stats.IOErrors++
				}
				continue
			}
			meta := a.meta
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

func (c *client) sample(ctx context.Context, budget int, cur *Cursor, seen map[string]bool, active *[]netip.AddrPort, goal int, cooling CoolingBatch) error {
	asked := map[netip.Addr]bool{}
	checked := map[netip.Addr]bool{}
	// Standalone clients retain a bounded in-memory map. Database-backed
	// clients start each run with only the legacy cursor or an empty map.
	const maxCooldowns = 65536
	for budget > 0 && ctx.Err() == nil && len(cur.Queue) < goal && len(cur.Cooldown) < maxCooldowns {
		var keys []string
		byKey := map[string]netip.Addr{}
		now := time.Now().Unix()
		for ip := range c.nodes {
			if checked[ip] {
				continue
			}
			checked[ip] = true
			key := routerKey(ip)
			if cur.Cooldown[key] > now {
				asked[ip] = true
				continue
			}
			if cooling != nil {
				keys = append(keys, key)
				byKey[key] = ip
			}
		}
		if len(keys) > 0 {
			activeKeys, err := cooling(ctx, keys)
			if err != nil {
				return err
			}
			for _, key := range activeKeys {
				asked[byKey[key]] = true
			}
		}
		target := random(20)
		// Give known BEP 51 responders a chance after their interval.
		// Keep at least half the window open for exploring new nodes.
		var batch []node
		// Prefer proven samplers for at most two slots, still respecting
		// their advertised interval and leaving room for new routers.
		for ip, hint := range c.routes {
			if hint.Sampler && hint.Productive && !asked[ip] && len(batch) < min(2, budget/2) {
				batch = append(batch, c.nodes[ip])
				asked[ip] = true
			}
		}
		for ip, hint := range c.routes {
			if hint.Sampler && !asked[ip] && len(batch) < min(4, budget/2) {
				batch = append(batch, c.nodes[ip])
				asked[ip] = true
			}
		}
		// Small serial rounds otherwise wait an entire UDP timeout for
		// every group of four, leaving no time for live peer transfers.
		// Fan out enough to cover a typical sparse sampler population
		// without serial UDP timeouts. The per-run node cap still applies.
		width := min(32, max(4, (goal-len(cur.Queue)+5)/6))
		batch = append(batch, c.nearest(target, asked, width)...)
		eligible := batch[:0]
		for _, n := range batch {
			ip := n.addr.Addr()
			asked[ip] = true
			if cur.Cooldown[routerKey(ip)] <= time.Now().Unix() && len(eligible) < min(budget, maxCooldowns-len(cur.Cooldown)) {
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
		before := c.stats.Queries
		replies := c.round(ctx, "sample_infohashes", target, eligible)
		// Do not keep retrying unsupported or silent samplers every batch.
		// Valid advertised intervals replace the temporary fallback below.
		for _, n := range eligible[:min(len(eligible), c.stats.Queries-before)] {
			cur.Cooldown[routerKey(n.addr.Addr())] = time.Now().Unix() + 300
		}
		for _, a := range replies {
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
			c.stats.Sampled += len(raw) / 20
			if hint, ok := c.routes[a.addr.Addr()]; ok {
				hint.Sampler = true
				c.routes[a.addr.Addr()] = hint
			}
			*active = append(*active, a.addr)
			// Bound the influence of any one sampler and keep the next
			// round open to other routers.
			for n := 0; n < 24 && len(raw) > 0 && len(cur.Queue) < goal; n++ {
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
	return nil
}

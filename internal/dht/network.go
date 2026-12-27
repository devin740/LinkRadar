package dht

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"net"
	"net/netip"
	"sort"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
)

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return string(b)
}

func public(ap netip.AddrPort) bool {
	return ap.Port() >= 1024 && ap.Addr().Is4() && ap.Addr().IsGlobalUnicast() && fetch.IsPublicIP(ap.Addr())
}

type node struct {
	id   string
	addr netip.AddrPort
}
type answer struct {
	node
	r      dict
	target string
}
// Keep additional distinct IPs from the sampler's original reply. This
// costs no additional UDP requests and avoids retrying dead peers first.
const peerLimit = 8

type client struct {
	conn          *net.UDPConn
	id            string
	next          time.Time
	spacing, wait time.Duration
	allow         func(netip.AddrPort) bool
	nodes         map[netip.Addr]node
	stats         *Stats
	dialTick      <-chan time.Time
	transfers     chan struct{}
	budget        int
	shortRetry    bool
	routes        map[netip.Addr]routeHint
}

func routers(ctx context.Context) []node {
	return resolveRouters(ctx, net.DefaultResolver.LookupNetIP)
}

// A single slow DNS lookup must not consume the budget of all other routers.
func resolveRouters(ctx context.Context, lookup func(context.Context, string, string) ([]netip.Addr, error)) []node {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	roots := []struct {
		host string
		port uint16
	}{
		{"router.bittorrent.com", 6881}, {"dht.transmissionbt.com", 6881}, {"dht.libtorrent.org", 25401},
		{"router.utorrent.com", 6881}, {"router.bt.ouinet.work", 6881},
	}
	replies := make(chan []node, len(roots))
	for _, srv := range roots {
		go func() {
			ips, _ := lookup(ctx, "ip4", srv.host)
			var batch []node
			for _, ip := range ips {
				a := netip.AddrPortFrom(ip, srv.port)
				if public(a) {
					batch = append(batch, node{addr: a})
				}
			}
			replies <- batch
		}()
	}
	var out []node
	seen := map[netip.Addr]bool{}
	for range roots {
		select {
		case batch := <-replies:
			n := 0
			for _, r := range batch {
				if seen[r.addr.Addr()] {
					continue
				}
				seen[r.addr.Addr()] = true
				out = append(out, r)
				if len(out) == 8 {
					return out
				}
				n++
				if n == 2 {
					break
				}
			}
		case <-ctx.Done():
			return out
		}
	}
	return out
}

func compact(s string) netip.AddrPort {
	if len(s) != 6 {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(netip.AddrFrom4([4]byte([]byte(s[:4]))), binary.BigEndian.Uint16([]byte(s[4:])))
}

func (c *client) learn(r answer) {
	c.nodes[r.addr.Addr()] = r.node
	if c.routes != nil {
		prev := c.routes[r.addr.Addr()]
		id := hex.EncodeToString([]byte(r.id))
		sameSampler := prev.Sampler && prev.ID == id && prev.Addr == r.addr
		c.routes[r.addr.Addr()] = routeHint{ID: id, Addr: r.addr, Seen: time.Now().Unix(), Sampler: sameSampler, Productive: sameSampler && prev.Productive}
	}
	buf, _ := r.r["nodes"].(string)
	if len(buf)%26 != 0 {
		return
	}
	for len(buf) > 0 && len(c.nodes) < 1024 {
		n := node{buf[:20], compact(buf[20:26])}
		buf = buf[26:]
		if _, ok := c.nodes[n.addr.Addr()]; !ok && c.allow(n.addr) {
			c.nodes[n.addr.Addr()] = n
		}
	}
}

type query struct {
	addr   netip.AddrPort
	target string
}

func (c *client) round(ctx context.Context, method, target string, batch []node) []answer {
	queries := make([]query, 0, len(batch))
	for _, n := range batch {
		queries = append(queries, query{n.addr, target})
	}
	return c.exchange(ctx, method, queries)
}

// One UDP socket, one small window of outstanding requests. Never reply to
// queries or accept a response from a different address or transaction.
func (c *client) exchange(ctx context.Context, method string, batch []query) []answer {
	return c.pump(ctx, method, batch, nil, nil)
}

func (c *client) remaining() int {
	if c.budget == 0 {
		return 100 - c.stats.Queries
	}
	return c.budget - c.stats.Queries
}

// Interleave reads with paced writes. A silent router occupies one slot
// until its own deadline, without holding up replies from other swarms.
func (c *client) pump(ctx context.Context, method string, batch []query, retries map[string]bool, receive func(answer)) []answer {
	type flight struct {
		query
		until time.Time
	}
	pending := map[string]flight{}
	key := "target"
	if method == "get_peers" {
		key = "info_hash"
	}
	var buf [4097]byte
	var out []answer
	// Bound stray packets, but allow a valid reply for every query.
	maxReads := 256 + min(len(batch), c.remaining())
	window := 16
	var sent map[netip.Addr]time.Time
	if c.spacing > 0 && c.spacing < 35*time.Millisecond {
		window = 64
		sent = make(map[netip.Addr]time.Time)
	}
	for reads := 0; reads < maxReads && ctx.Err() == nil; {
		now := time.Now()
		var deadline time.Time
		for tx, f := range pending {
			if !now.Before(f.until) {
				delete(pending, tx)
				c.stats.Timeouts++
				continue
			}
			if deadline.IsZero() || f.until.Before(deadline) {
				deadline = f.until
			}
		}
		if len(batch) > 0 && c.remaining() > 0 && len(pending) < window {
			// A larger global window must not accelerate repeated requests
			// to the same sampler. Other routers can use its waiting time.
			if sent != nil && !now.Before(c.next) {
				var earliest time.Time
				for i, q := range batch {
					at := sent[q.addr.Addr()]
					if !now.Before(at) {
						batch[0], batch[i] = batch[i], batch[0]
						earliest = time.Time{}
						break
					}
					if earliest.IsZero() || at.Before(earliest) {
						earliest = at
					}
				}
				if !earliest.IsZero() {
					c.next = earliest
				}
			}
			if !now.Before(c.next) {
				n := batch[0]
				batch = batch[1:]
				if !c.allow(n.addr) {
					continue
				}
				tx := random(6)
				args := dict{"id": c.id, key: n.target}
				b := encode(dict{"t": tx, "y": "q", "ro": 1, "q": method, "a": args})
				c.next = now.Add(c.spacing)
				if sent != nil {
					sent[n.addr.Addr()] = now.Add(50 * time.Millisecond)
				}
				c.stats.Queries++
				if retries[n.target] {
					c.stats.RetryQueries++
				}
				if _, err := c.conn.WriteToUDPAddrPort(b, n.addr); err == nil {
					pending[tx] = flight{n, now.Add(c.wait)}
				} else {
					c.stats.SendErrors++
				}
				continue
			}
			if deadline.IsZero() || c.next.Before(deadline) {
				deadline = c.next
			}
		}
		if deadline.IsZero() {
			break
		}
		c.conn.SetReadDeadline(deadline)
		n, from, err := c.conn.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			if e, ok := err.(net.Error); ok && e.Timeout() {
				continue
			}
			break
		}
		reads++
		c.stats.Datagrams++
		if n == len(buf) {
			continue
		}
		m, tail, err := decode(buf[:n])
		if err != nil || len(tail) != 0 {
			continue
		}
		tx, _ := m["t"].(string)
		q, matched := pending[tx]
		if !matched || q.addr != from {
			continue
		}
		if m["y"] == "e" {
			delete(pending, tx)
			continue
		}
		r, _ := m["r"].(dict)
		id, _ := r["id"].(string)
		if m["y"] != "r" || len(id) != 20 {
			continue
		}
		delete(pending, tx)
		result := answer{node{id, from}, r, q.target}
		c.learn(result)
		c.stats.Replies++
		if receive != nil {
			receive(result)
		} else {
			out = append(out, result)
		}
	}
	return out
}

func (c *client) closest(target string, asked map[netip.Addr]bool) []node {
	return c.nearest(target, asked, 4)
}

func (c *client) nearest(target string, asked map[netip.Addr]bool, count int) []node {
	set := make([]node, 0, len(c.nodes))
	for ip, n := range c.nodes {
		if !asked[ip] {
			set = append(set, n)
		}
	}
	sort.Slice(set, func(i, j int) bool {
		a, b := set[i].id, set[j].id
		for k := 0; k < 20; k++ {
			if a[k] != b[k] {
				return a[k]^target[k] < b[k]^target[k]
			}
		}
		return false
	})
	return set[:min(len(set), count)]
}

// Query the node that supplied each sample first. Lookup targets share
// one receive window, but replies are tied to both transaction and sender.
// Defer deeper Kademlia lookups to the bounded retry lane so fresh
// sampler replies can feed TCP workers without a long tail of UDP misses.
func (c *client) peerBatch(ctx context.Context, tasks []pending) map[string][]netip.AddrPort {
	return c.lookup(ctx, tasks, nil)
}

func (c *client) lookup(ctx context.Context, tasks []pending, ready func(pending, []netip.AddrPort)) map[string][]netip.AddrPort {
	peers := map[string][]netip.AddrPort{}
	byHash := map[string]pending{}
	delivered := map[string]bool{}
	deliver := func(key string) {
		if len(peers[key]) == 0 || delivered[key] {
			return
		}
		delivered[key] = true
		if ready != nil {
			ready(byHash[key], peers[key])
		}
	}
	asked := map[string]map[netip.Addr]bool{}
	retries := map[string]bool{}
	for _, t := range tasks {
		byHash[t.Hash] = t
		asked[t.Hash] = map[netip.Addr]bool{}
	}
	for hop := 0; hop < 4 && c.remaining() > 0 && ctx.Err() == nil; hop++ {
		var batch []query
		for _, t := range tasks {
			// Try the sampler directly. Defer alternatives to the retry lane.
			// When retry yield is low, retain the first two alternatives
			// and skip the second hop. Targeted lookups keep full depth.
			if len(peers[t.Hash]) > 0 || (hop > 0 && (t.Attempts == 0 || hop > 1 || c.shortRetry) && c.allow(t.From)) {
				continue
			}
			visited := asked[t.Hash]
			raw, _ := hex.DecodeString(t.Hash)
			target := string(raw)
			if t.Attempts > 0 {
				retries[target] = true
			}
			if hop == 0 && c.allow(t.From) && (t.Attempts == 0 || len(c.nodes) == 0) {
				visited[t.From.Addr()] = true
				batch = append(batch, query{t.From, target})
				continue
			}
			fanout := 3
			if t.Attempts > 0 && c.allow(t.From) {
				fanout = 2
				visited[t.From.Addr()] = true
			}
			nodes := c.closest(target, visited)
			for _, n := range nodes[:min(len(nodes), fanout)] {
				visited[n.addr.Addr()] = true
				batch = append(batch, query{n.addr, target})
			}
		}
		if len(batch) == 0 {
			break
		}
		c.pump(ctx, "get_peers", batch, retries, func(ans answer) {
			key := hex.EncodeToString([]byte(ans.target))
			if delivered[key] {
				return
			}
			values, _ := ans.r["values"].([]any)
			for _, v := range values {
				if len(peers[key]) >= peerLimit {
					break
				}
				s, _ := v.(string)
				ap := compact(s)
				if !c.allow(ap) {
					continue
				}
				duplicate := false
				for _, p := range peers[key] {
					if p.Addr() == ap.Addr() {
						duplicate = true
						break
					}
				}
				if !duplicate {
					peers[key] = append(peers[key], ap)
					c.stats.Peers++
				}
			}
			// One slow or stale peer should not discard alternative answers
			// already in flight for this hash. Deliver only one immutable set.
			if len(peers[key]) > 0 && byHash[key].From == ans.addr {
				c.stats.SamplerHits++
			}
			if len(peers[key]) >= peerLimit || len(asked[key]) == 1 {
				deliver(key)
			}
		})
		for _, t := range tasks {
			deliver(t.Hash)
		}
	}
	return peers
}

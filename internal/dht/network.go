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
type client struct {
	conn          *net.UDPConn
	id            string
	next          time.Time
	spacing, wait time.Duration
	allow         func(netip.AddrPort) bool
	nodes         map[netip.Addr]node
	stats         *Stats
	dialTick      <-chan time.Time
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
	pending := map[string]query{}
	key := "target"
	if method == "get_peers" {
		key = "info_hash"
	}
	for _, n := range batch {
		args := dict{"id": c.id, key: n.target}
		if ctx.Err() != nil || c.stats.Queries >= 100 {
			break
		}
		if !c.allow(n.addr) {
			continue
		}
		if d := time.Until(c.next); d > 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(d):
			}
		}
		tx := random(4)
		b := encode(dict{"t": tx, "y": "q", "ro": 1, "q": method, "a": args})
		c.next = time.Now().Add(c.spacing)
		c.stats.Queries++
		if _, err := c.conn.WriteToUDPAddrPort(b, n.addr); err == nil {
			pending[tx] = n
		} else {
			c.stats.SendErrors++
		}
	}
	c.conn.SetReadDeadline(time.Now().Add(c.wait))
	var buf [4097]byte
	var out []answer
	for i := 0; i < 128 && len(pending) > 0 && ctx.Err() == nil; i++ {
		n, from, err := c.conn.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			break
		}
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
		out = append(out, result)
	}
	return out
}

func (c *client) closest(target string, asked map[netip.Addr]bool) []node {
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
	return set[:min(len(set), 4)]
}

// Query the node that supplied each sample first. Lookup targets share
// one receive window, but replies are tied to both transaction and sender.
// Only sparse results need additional Kademlia hops.
func (c *client) peerBatch(ctx context.Context, tasks []pending) map[string][]netip.AddrPort {
	peers := map[string][]netip.AddrPort{}
	asked := map[string]map[netip.Addr]bool{}
	for _, t := range tasks {
		asked[t.Hash] = map[netip.Addr]bool{}
	}
	for hop := 0; hop < 4 && c.stats.Queries < 100 && ctx.Err() == nil; hop++ {
		var batch []query
		for _, t := range tasks {
			if len(peers[t.Hash]) >= 2 || (hop >= 2 && len(peers[t.Hash]) > 0) {
				continue
			}
			visited := asked[t.Hash]
			raw, _ := hex.DecodeString(t.Hash)
			target := string(raw)
			if hop == 0 && c.allow(t.From) {
				visited[t.From.Addr()] = true
				batch = append(batch, query{t.From, target})
				continue
			}
			nodes := c.closest(target, visited)
			for _, n := range nodes[:min(len(nodes), 3)] {
				visited[n.addr.Addr()] = true
				batch = append(batch, query{n.addr, target})
			}
		}
		if len(batch) == 0 {
			break
		}
		for _, ans := range c.exchange(ctx, "get_peers", batch) {
			key := hex.EncodeToString([]byte(ans.target))
			values, _ := ans.r["values"].([]any)
			for _, v := range values {
				if len(peers[key]) >= 4 {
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
		}
	}
	return peers
}

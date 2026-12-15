package dht

import (
	"context"
	"crypto/rand"
	"encoding/binary"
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
	r dict
}
type client struct {
	conn          *net.UDPConn
	id            string
	next          time.Time
	spacing, wait time.Duration
	allow         func(netip.AddrPort) bool
	nodes         map[netip.Addr]node
	stats         *Stats
}

func routers(ctx context.Context) []node {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var out []node
	seen := map[netip.Addr]bool{}
	for _, srv := range []struct {
		host string
		port uint16
	}{
		{"router.bittorrent.com", 6881}, {"dht.transmissionbt.com", 6881}, {"dht.libtorrent.org", 25401},
		{"router.utorrent.com", 6881}, {"router.bt.ouinet.work", 6881},
	} {
		ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip4", srv.host)
		for _, ip := range ips[:min(2, len(ips))] {
			a := netip.AddrPortFrom(ip, srv.port)
			if public(a) && !seen[ip] {
				seen[ip] = true
				out = append(out, node{addr: a})
				if len(out) == 8 {
					return out
				}
			}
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

// One UDP socket, one small window of outstanding requests. Never reply to
// queries or accept a response from a different address or transaction.
func (c *client) round(ctx context.Context, method, target string, batch []node) []answer {
	pending := map[string]netip.AddrPort{}
	args := dict{"id": c.id}
	if method == "get_peers" {
		args["info_hash"] = target
	} else {
		args["target"] = target
	}
	for _, n := range batch {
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
			pending[tx] = n.addr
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
		if pending[tx] != from {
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
		result := answer{node{id, from}, r}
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

func (c *client) peers(ctx context.Context, hash string, issuer netip.AddrPort) []netip.AddrPort {
	asked := map[netip.Addr]bool{}
	seen := map[netip.Addr]bool{}
	var peers []netip.AddrPort
	for round := 0; round < 6 && len(peers) < 4 && ctx.Err() == nil && c.stats.Queries < 100; round++ {
		var batch []node
		if round == 0 && c.allow(issuer) {
			asked[issuer.Addr()] = true
			batch = append(batch, node{addr: issuer})
		}
		batch = append(batch, c.closest(hash, asked)...)
		if len(batch) == 0 {
			break
		}
		for _, n := range batch {
			asked[n.addr.Addr()] = true
		}
		for _, ans := range c.round(ctx, "get_peers", hash, batch) {
			values, _ := ans.r["values"].([]any)
			for _, raw := range values {
				s, _ := raw.(string)
				ap := compact(s)
				if c.allow(ap) && !seen[ap.Addr()] {
					seen[ap.Addr()] = true
					peers = append(peers, ap)
					c.stats.Peers++
				}
			}
		}
		if len(peers) > 0 && round >= 1 {
			break
		}
	}
	return peers
}

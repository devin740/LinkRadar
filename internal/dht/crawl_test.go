package dht

import (
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
)

func fakePeer(l net.Listener, hash string, raw []byte) error {
	conn, err := l.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	h := make([]byte, 68)
	if _, err = io.ReadFull(conn, h); err != nil || string(h[28:48]) != hash {
		return fmt.Errorf("handshake: %v", err)
	}
	copy(h[48:], strings.Repeat("p", 20))
	if _, err = conn.Write(h); err != nil {
		return err
	}
	if err = sendExtension(conn, 0, dict{"metadata_size": len(raw), "m": dict{"ut_metadata": 7}}); err != nil {
		return err
	}
	for i := -1; i < 2; i++ {
		var n uint32
		if err = binary.Read(conn, binary.BigEndian, &n); err != nil || n > 1024 || n < 2 {
			return fmt.Errorf("frame size %d: %v", n, err)
		}
		b := make([]byte, n)
		if _, err = io.ReadFull(conn, b); err != nil {
			return err
		}
		m, tail, err := decode(b[2:])
		if err != nil || len(tail) > 0 || b[0] != 20 {
			return fmt.Errorf("extension: %v", err)
		}
		if i == -1 {
			if b[1] != 0 || m["m"].(dict)["ut_metadata"] != int64(1) {
				return errMetadata
			}
		} else if b[1] != 7 || m["msg_type"] != int64(0) || m["piece"] != int64(i) {
			return errMetadata
		}
	}
	for _, i := range []int{1, 0} {
		hdr := encode(dict{"msg_type": 1, "total_size": len(raw), "piece": i})
		packet := append([]byte{20, 1}, hdr...)
		packet = append(packet, raw[i*blockSize:min(len(raw), (i+1)*blockSize)]...)
		if err = binary.Write(conn, binary.BigEndian, uint32(len(packet))); err != nil {
			return err
		}
		if _, err = conn.Write(packet); err != nil {
			return err
		}
	}
	return nil
}

func TestLoopbackDiscoveryAndResume(t *testing.T) {
	raw := encode(dict{"name": "Open Dataset", "piece length": 1024, "pieces": strings.Repeat("x", 20), "padding": strings.Repeat("x", blockSize),
		"files": []any{dict{"length": 21, "path": []any{"docs", "说明.pdf"}}, dict{"length": 100, "path": []any{"data.csv"}}}})
	sum := sha1.Sum(raw)
	hash := string(sum[:])
	tcp, peer, root, errs := fixtureNetwork(t, raw, hash, strings.Repeat("k", 20))
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	run := func(cur *Cursor) ([]Metadata, Stats, error) {
		opts := Options{Timeout: 5 * time.Second, Lookups: 1, Samples: 4, Known: func(_ context.Context, h string) bool { return h == strings.Repeat("6b", 20) }}
		return crawl(ctx, opts, cur, func(a netip.AddrPort) bool { return a == peer || a == root }, func(context.Context) []node { return []node{{addr: root}} }, 200*time.Millisecond)
	}
	cur := Cursor{}
	out, st, err := run(&cur)
	if err != nil || st.Verified != 1 || st.Hashes != 2 || len(out) != 1 || out[0].Hash != hex.EncodeToString(sum[:]) || out[0].Size != 121 || out[0].Files[0].Path != "docs/说明.pdf" || len(cur.Queue) != 1 {
		t.Fatalf("%+v %+v %v", out, st, err)
	}
	if err = <-errs; err != nil {
		t.Fatal(err)
	}
	t.Run("fresh targeted lookup", func(t *testing.T) {
		go func() { errs <- fakePeer(tcp, hash, raw) }()
		snapshot := cur
		meta, stats, err := crawl(ctx, Options{targets: []string{"invalid", out[0].Hash}, Lookups: 1}, &snapshot, func(a netip.AddrPort) bool { return a == peer || a == root }, nil, 200*time.Millisecond)
		if err != nil || stats.Samples != 0 || stats.Verified != 1 || len(meta) != 1 || meta[0].Hash != out[0].Hash {
			t.Fatalf("%+v %v", stats, err)
		}
		if err = <-errs; err != nil {
			t.Fatal(err)
		}
	})
	buf, _ := json.Marshal(cur)
	var resumed Cursor
	if err = json.Unmarshal(buf, &resumed); err != nil {
		t.Fatal(err)
	}
	_, st, err = run(&resumed)
	if err != nil || st.Samples != 0 || st.Known != 1 || st.Connections != 0 || len(resumed.Queue) != 0 {
		t.Fatalf("resume %+v %v", st, err)
	}
}

func TestRejectUntrustedData(t *testing.T) {
	for _, s := range []string{"127.0.0.1:6881", "10.1.0.2:6881", "169.254.169.254:1234", "1.1.1.1:22", "[::1]:8000", "224.0.0.1:9999"} {
		if public(netip.MustParseAddrPort(s)) {
			t.Error(s)
		}
	}
	for _, s := range []string{"d1:ai1e1:ai2ee", "di1ei1ee", "d1:a999999999:ee", "d1:ai01ee", "d1:ai-0ee", strings.Repeat("d1:a", 100)} {
		if _, _, err := decode([]byte(s)); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	m := dict{"name": "Science.pdf", "pieces": strings.Repeat("p", 20), "piece length": 16384, "length": 115}
	if _, err := parseInfo(encode(m), random(20)); err == nil {
		t.Fatal("hash mismatch")
	}
	for _, k := range []string{"ok", "private", "traversal", "sizes", "malformed"} {
		switch k {
		case "private":
			m["private"] = 1
		case "traversal":
			delete(m, "private")
			m["name"] = "../escape"
		case "sizes":
			m["name"] = "a"
			m["length"] = 16500
		case "malformed":
			m["length"] = -1
		}
		raw := encode(m)
		sum := sha1.Sum(raw)
		if _, err := parseInfo(raw, string(sum[:])); (err == nil) != (k == "ok") {
			t.Errorf("%s: %v", k, err)
		}
	}
}
func TestStalledFirstPeerDoesNotBlockMetadata(t *testing.T) {
	raw := encode(dict{"name": "Open Dataset", "piece length": 1024, "pieces": strings.Repeat("x", 20), "padding": strings.Repeat("x", blockSize), "length": 90})
	sum := sha1.Sum(raw)
	hash := string(sum[:])
	listen := func() net.Listener {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	stalled, responding := listen(), listen()
	done := make(chan error, 1)
	go func() { done <- fakePeer(responding, hash, raw) }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	stats := Stats{}
	c := client{allow: func(a netip.AddrPort) bool { return a.Addr().IsLoopback() }, stats: &stats}
	peers := []netip.AddrPort{stalled.Addr().(*net.TCPAddr).AddrPort(), responding.Addr().(*net.TCPAddr).AddrPort()}
	m, ok := c.fetchFromPeers(ctx, peers, hash)
	if !ok || m.Hash != hex.EncodeToString(sum[:]) || stats.Connections != 2 {
		t.Fatalf("%+v %+v", m, stats)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, ok := c.fetchFromPeers(ctx, peers, hash); ok || stats.Connections != 2 {
		t.Fatal("attempted connection after cancellation")
	}
}

func TestBatchMatchesOutOfOrderReplies(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	issuer := server.LocalAddr().(*net.UDPAddr).AddrPort()
	a, b := strings.Repeat("a", 20), strings.Repeat("b", 20)
	tasks := []pending{{Hash: hex.EncodeToString([]byte(a)), From: issuer}, {Hash: hex.EncodeToString([]byte(b)), From: issuer}}
	go func() {
		var replies [][]byte
		for i := 1; i <= 2; i++ {
			var buf [512]byte
			n, _, err := server.ReadFromUDP(buf[:])
			if err != nil {
				return
			}
			m, _, err := decode(buf[:n])
			if err != nil {
				return
			}
			values := []any{string([]byte{127, 0, byte(i), 1, 12, 12}), string([]byte{127, 0, byte(i), 2, 12, 13})}
			replies = append(replies, encode(dict{"t": m["t"], "y": "r", "r": dict{"id": a, "values": values}}))
		}
		for i := 1; i >= 0; i-- {
			server.WriteToUDP(replies[i], conn.LocalAddr().(*net.UDPAddr))
		}
	}()
	c := client{conn: conn, id: a, nodes: map[netip.Addr]node{}, allow: func(ap netip.AddrPort) bool { return ap.Addr().IsLoopback() }, stats: &Stats{}, wait: time.Second}
	got := c.peerBatch(context.Background(), tasks)
	for i, v := range tasks {
		if len(got[v.Hash]) != 2 || got[v.Hash][0].Addr().As4()[2] != byte(i+1) {
			t.Fatalf("wrong hash assignment: %+v", got)
		}
	}
	if c.stats.Queries != 2 {
		t.Fatalf("redundant requests: %+v", c.stats)
	}
}

func TestRetryBudgetAndCancellation(t *testing.T) {
	q := []pending{{Hash: "r", Attempts: 1}, {Hash: "a"}, {Hash: "b"}, {Hash: "c"}, {Hash: "d"}}
	var order string
	for _, v := range ordered(q, 4, false) {
		order += v.Hash
	}
	next, dropped := trimRetries([]pending{{Hash: "old", Attempts: 1}, {Hash: "fresh"}, {Hash: "recent", Attempts: 1}}, 1)
	if dropped != 1 || len(next) != 2 || next[0].Hash != "fresh" || next[1].Hash != "recent" {
		t.Fatalf("bad retry trimming %v", next)
	}
	if order != "abcrd" {
		t.Fatal(order)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cur := Cursor{Queue: []pending{{Hash: strings.Repeat("ab", 20), Attempts: 1}}}
	c := client{stats: &Stats{}}
	c.resolve(ctx, &cur, Options{Known: func(context.Context, string) bool { cancel(); return false }}, 4)
	if len(cur.Queue) != 1 || cur.Queue[0].Attempts != 1 || c.stats.Connections != 0 {
		t.Fatal("cancelled lookup was lost")
	}
}

func TestRejectUnsafeMetadataBeforeStaging(t *testing.T) {
	if unsafeLabel("Minor scales for children.mp4") || unsafeLabel("Adult education 12.mp4") {
		t.Fatal("education rejected")
	}
	files := make([]any, 101)
	for i := range files {
		files[i] = dict{"path": []any{fmt.Sprintf("part-%d", i)}, "length": 1}
	}
	info := dict{"name": "Archive", "piece length": 1024, "pieces": strings.Repeat("x", 20), "files": files}
	check := func(valid bool) {
		t.Helper()
		raw := encode(info)
		sum := sha1.Sum(raw)
		m, err := parseInfo(raw, string(sum[:]))
		if (err == nil) != valid || !valid && m.Name != "" {
			t.Fatal("wrong metadata disposition")
		}
	}
	check(true)
	files[100].(dict)["path.utf-8"] = []any{"underage", "sexually explicit"}
	check(false)
	delete(files[100].(dict), "path.utf-8")
	info["name.utf-8"] = "underage_sexually_explicit"
	check(false)
}

func TestIndependentBootstrapDNS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	got := resolveRouters(ctx, func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		if host == "router.bittorrent.com" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("8.8.8.8")}, nil
	})
	if len(got) != 1 || got[0].addr.Addr().String() != "8.8.8.8" {
		t.Fatal(got)
	}
}

func TestProfileBeforePreview(t *testing.T) {
	// The first hundred files alone point to a different category.
	files := make([]any, 0, 104)
	for i := 0; i < 100; i++ {
		files = append(files, dict{"length": 1, "path": []any{fmt.Sprintf("note-%d.docx", i)}})
	}
	files = append(files,
		dict{"length": 0, "path": []any{"placeholder.bin"}},
		dict{"length": 3000, "path": []any{"extras.jpn.forced.srt"}},
		dict{"length": 800, "path": []any{"Japanese poetry.epub"}})
	engine := classify.NewEngine(nil)
	for _, reverse := range []bool{false, true} {
		if reverse {
			files[0], files[102] = files[102], files[0]
		}
		raw := encode(dict{"name": "Collection", "piece length": 4096, "pieces": strings.Repeat("x", 20), "files": files})
		sum := sha1.Sum(raw)
		m, err := parseInfo(raw, string(sum[:]))
		if err != nil || strings.Join(m.SubtitleLanguages, ",") != "ja" || m.FileCount != 103 || len(m.Files) != 100 || m.Size != 3900 || m.Profile == nil || m.Profile.Total != 900 || m.Profile.Representative != "Japanese poetry.epub" {
			t.Fatal("incorrect full-list profile", err, m.Profile)
		}
		data, err := json.Marshal(m.Profile)
		var p classify.FileProfile
		if err != nil || json.Unmarshal(data, &p) != nil {
			t.Fatal("profile storage")
		}
		if got := engine.Classify(classify.Input{Title: m.Name, Files: m.Files, Profile: &p}); got.Category != "book" {
			t.Fatal("wrong classification after reload", got)
		}
	}
}

func TestResumeSamplerWindowAndBatchKnown(t *testing.T) {
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	addr := udp.LocalAddr().(*net.UDPAddr).AddrPort()
	go func() {
		var buf [1024]byte
		for {
			n, from, e := udp.ReadFromUDPAddrPort(buf[:])
			if e != nil {
				return
			}
			q, _, e := decode(buf[:n])
			if e != nil || q["q"] != "get_peers" {
				return
			}
			r := dict{"id": strings.Repeat("r", 20)}
			udp.WriteToUDPAddrPort(encode(dict{"t": q["t"], "y": "r", "r": r}), from)
		}
	}()
	cur := Cursor{Routes: []routeHint{{ID: strings.Repeat("11", 20), Addr: addr, Seen: time.Now().Unix() - 3600}}}
	for i := 0; i < 21; i++ {
		cur.Queue = append(cur.Queue, pending{Hash: fmt.Sprintf("%040x", i+1), From: addr})
	}
	calls := 0
	_, st, err := crawl(context.Background(), Options{Lookups: 20, KnownBatch: func(_ context.Context, h []string) map[string]bool {
		calls++
		return map[string]bool{h[0]: true}
	}}, &cur, func(ap netip.AddrPort) bool { return ap == addr }, func(context.Context) []node { t.Fatal("unnecessary bootstrap"); return nil }, 300*time.Millisecond)
	if err != nil || st.Reused != 0 || calls != 1 || st.Known != 1 || st.Lookups != 20 || st.Replies != 20 || len(cur.Routes) != 1 || len(cur.Queue) != 20 {
		t.Fatalf("%+v %v hints=%d tasks=%d", st, err, len(cur.Routes), len(cur.Queue))
	}
	for _, task := range cur.Queue {
		if task.Attempts != 1 {
			t.Fatal("missing retry")
		}
	}
}

// Exercise several complete transfers. A responsive sample issuer returns
// exactly one peer per hash, so no second Kademlia hop should be sent.
func TestSamplerPipeline(t *testing.T) {
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	root := udp.LocalAddr().(*net.UDPAddr).AddrPort()
	const size = 8
	peers := map[string]string{}
	allowed := map[netip.AddrPort]bool{root: true}
	errs := make(chan error, size)
	var samples string
	for i := range size {
		raw := encode(dict{"name": fmt.Sprintf("Public dataset %d", i), "length": 100, "piece length": 16384, "pieces": strings.Repeat("x", 20), "padding": strings.Repeat("x", blockSize)})
		sum := sha1.Sum(raw)
		hash := string(sum[:])
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		peer := l.Addr().(*net.TCPAddr).AddrPort()
		allowed[peer] = true
		peers[hash] = string(binary.BigEndian.AppendUint16([]byte{127, 0, 0, 1}, peer.Port()))
		samples += hash
		go func() { errs <- fakePeer(l, hash, raw) }()
	}
	go func() {
		var buf [1024]byte
		for {
			n, from, e := udp.ReadFromUDPAddrPort(buf[:])
			if e != nil {
				return
			}
			q, _, e := decode(buf[:n])
			if e != nil {
				return
			}
			r := dict{"id": strings.Repeat("z", 20)}
			switch q["q"] {
			case "sample_infohashes":
				r["samples"] = samples
				r["interval"] = 1800
			case "get_peers":
				r["values"] = []any{peers[q["a"].(dict)["info_hash"].(string)]}
			}
			udp.WriteToUDPAddrPort(encode(dict{"t": q["t"], "y": "r", "r": r}), from)
		}
	}()
	var cur Cursor
	out, st, err := crawl(t.Context(), Options{Samples: 4, Lookups: size, Timeout: 8 * time.Second}, &cur, func(a netip.AddrPort) bool { return allowed[a] }, func(context.Context) []node { return []node{{addr: root}} }, 300*time.Millisecond)
	t.Logf("verified %d/%d, UDP %d, TCP %d", st.Verified, size, st.Queries, st.Connections)
	if err != nil || len(out) != size || st.SamplerHits != size || st.Verified != size || st.Connections != size || st.Queries != size+2 || len(cur.Queue) != 0 || len(cur.Routes) != 1 || !cur.Routes[0].Sampler || !cur.Routes[0].Productive {
		t.Fatalf("%+v %v", st, err)
	}
	for range size {
		if err = <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func TestInterleaveSamplers(t *testing.T) {
	a, b := netip.MustParseAddrPort("192.0.2.1:1"), netip.MustParseAddrPort("192.0.2.2:1")
	q := []pending{{Hash: "a", From: a}, {Hash: "b", From: a}, {Hash: "c", From: a}, {Hash: "d", From: b}, {Hash: "e", From: b}}
	var got string
	for _, v := range ordered(q, 5, false) {
		got += v.Hash
	}
	if got != "adbec" {
		t.Fatal(got)
	}
}

func fixtureNetwork(t *testing.T, raw []byte, hash, extra string) (net.Listener, netip.AddrPort, netip.AddrPort, chan error) {
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tcp.Close() })
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { udp.Close() })
	peer := tcp.Addr().(*net.TCPAddr).AddrPort()
	root := udp.LocalAddr().(*net.UDPAddr).AddrPort()
	errs := make(chan error, 1)
	go func() { errs <- fakePeer(tcp, hash, raw) }()
	go func() {
		var b [1024]byte
		for {
			n, from, err := udp.ReadFromUDPAddrPort(b[:])
			if err != nil {
				return
			}
			m, _, err := decode(b[:n])
			if err != nil || m["ro"] != int64(1) {
				return
			}
			r := dict{"id": strings.Repeat("x", 20)}
			switch m["q"] {
			case "find_node":
				r["nodes"] = strings.Repeat("a", 20) + "\x0a\x00\x00\x01\x1a\xe1"
			case "sample_infohashes":
				r["interval"] = 3600
				r["samples"] = hash + hash + extra
			case "get_peers":
				if m["a"].(dict)["info_hash"] != hash {
					return
				}
				r["values"] = []any{string(binary.BigEndian.AppendUint16([]byte{127, 0, 0, 1}, peer.Port()))}
			default:
				return
			}
			udp.WriteToUDPAddrPort(encode(dict{"t": "wrong", "y": "r", "r": r}), from)
			udp.WriteToUDPAddrPort(encode(dict{"t": m["t"], "y": "r", "r": r}), from)
		}
	}()
	return tcp, peer, root, errs
}

// WorkerNetwork is compiled only into tests. The production crawler never
// accepts loopback addresses.
func WorkerNetwork(t *testing.T) func(context.Context, Options, *Cursor) ([]Metadata, Stats, error) {
	files := make([]any, 101)
	for i := range files {
		name := fmt.Sprintf("part%d.csv", i)
		if i == 100 {
			name = "astrometrics.csv"
		}
		files[i] = dict{"length": 1, "path": []any{name}}
	}
	raw := encode(dict{"name": "Open Dataset", "piece length": 1024, "pieces": strings.Repeat("x", 20), "padding": strings.Repeat("x", blockSize), "files": files})
	sum := sha1.Sum(raw)
	_, peer, root, _ := fixtureNetwork(t, raw, string(sum[:]), "")
	return func(ctx context.Context, opts Options, cur *Cursor) ([]Metadata, Stats, error) {
		return crawl(ctx, opts, cur, func(a netip.AddrPort) bool { return a == peer || a == root }, func(context.Context) []node { return []node{{addr: root}} }, 200*time.Millisecond)
	}
}

func TestFreshLookupsAndLiveRetryShare(t *testing.T) {
	var tasks []pending
	for i := 0; i < 96; i++ {
		tasks = append(tasks, pending{Hash: fmt.Sprint(i)}, pending{Hash: fmt.Sprint(i + 100), Attempts: 1}, pending{Hash: fmt.Sprint(i + 200), Attempts: 1, HadPeers: true})
	}
	orderedTasks := ordered(tasks, 96, false)
	seen := map[string]bool{}
	fresh, live := 0, 0
	for i, v := range orderedTasks {
		seen[v.Hash] = true
		if i < 96 {
			if v.Attempts == 0 {
				fresh++
			}
			if v.HadPeers {
				live++
			}
		}
	}
	if len(seen) != len(tasks) || fresh != 84 || live != 11 {
		t.Fatal(len(seen), fresh, live)
	}
}

func TestContinuousLookupWindow(t *testing.T) {
	listen := func() *net.UDPConn {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	conn, router := listen(), listen()
	cur := Cursor{}
	for i := range 40 {
		cur.Queue = append(cur.Queue, pending{Hash: fmt.Sprintf("%040x", i+1), From: router.LocalAddr().(*net.UDPAddr).AddrPort()})
	}
	cur.Queue[39].Attempts = 1
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	id := strings.Repeat("r", 20)
	// Drop the very first request. Cancel on packet 40, before its timeout.
	go func() {
		for i := range 40 {
			var buf [512]byte
			n, addr, err := router.ReadFromUDP(buf[:])
			if err != nil {
				return
			}
			if i == 0 {
				continue
			}
			q, _, err := decode(buf[:n])
			if err != nil {
				return
			}
			if i == 39 {
				cancel()
			}
			router.WriteToUDP(encode(dict{"t": q["t"], "y": "r", "r": dict{"id": id}}), addr)
		}
	}()
	c := client{conn: conn, id: strings.Repeat("a", 20), nodes: map[netip.Addr]node{}, allow: func(ap netip.AddrPort) bool { return ap.Addr().IsLoopback() }, stats: &Stats{}, wait: 3 * time.Second}
	c.resolve(ctx, &cur, Options{}, 40)
	if c.stats.Queries != 40 || c.stats.RetryQueries != 1 || c.stats.Timeouts != 0 || len(cur.Queue) != 40 {
		t.Fatalf("blocked or lost work: %+v queue=%d", c.stats, len(cur.Queue))
	}
}

func TestRetryYieldWindowAndRecovery(t *testing.T) {
	cur := Cursor{}
	s := Stats{Lookups: 96, RetryLookups: 12, Verified: 5, RetryQueries: 46}
	cur.recordYield(s)
	if cur.lowRetryYield() {
		t.Fatal("insufficient sample")
	}
	cur.recordYield(s)
	raw, err := json.Marshal(cur)
	if err != nil {
		t.Fatal(err)
	}
	var next Cursor
	if err = json.Unmarshal(raw, &next); err != nil || !next.lowRetryYield() {
		t.Fatal(err, next.Yield)
	}
	var tasks []pending
	for i := range 96 {
		tasks = append(tasks, pending{Hash: fmt.Sprint(i)}, pending{Hash: fmt.Sprint(i + 100), Attempts: 1, HadPeers: true}, pending{Hash: fmt.Sprint(i + 200), Attempts: 1})
	}
	reordered := ordered(tasks, 96, next.lowRetryYield())
	fresh, live := 0, 0
	for _, v := range reordered[:96] {
		if v.Attempts == 0 {
			fresh++
		}
		if v.HadPeers {
			live++
		}
	}
	if fresh != 93 || live != 2 || len(reordered) != len(tasks) {
		t.Fatal(fresh, live, len(reordered))
	}
	for range 12 {
		next.recordYield(Stats{Lookups: 96, RetryLookups: 3, Verified: 5, RetryVerified: 1, RetryQueries: 6})
	}
	if next.lowRetryYield() || len(next.Yield) != 8 || retryReserve(96, next.lowRetryYield()) != 12 {
		t.Fatal("failed to restore retry share", next.Yield)
	}
}

func TestShortRetryBound(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, short := range []bool{true, false} {
		c := client{conn: conn, id: strings.Repeat("a", 20), nodes: map[netip.Addr]node{}, allow: func(ap netip.AddrPort) bool { return ap.Addr().IsLoopback() }, stats: &Stats{}, wait: 10 * time.Millisecond, shortRetry: short}
		var routers []*net.UDPConn
		for i := 1; i <= 4; i++ {
			router, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			routers = append(routers, router)
			// Distinct routing keys, with packets confined to local sockets.
			ip := netip.AddrFrom4([4]byte{127, 0, 1, byte(i)})
			c.nodes[ip] = node{strings.Repeat(fmt.Sprint(i), 20), router.LocalAddr().(*net.UDPAddr).AddrPort()}
		}
		c.peerBatch(t.Context(), []pending{{Hash: strings.Repeat("a", 40), From: netip.MustParseAddrPort("127.0.0.2:1234"), Attempts: 1}})
		for _, router := range routers {
			router.Close()
		}
		want := 4
		if short {
			want = 2
		}
		if c.stats.Queries != want || c.stats.RetryQueries != want {
			t.Fatal(short, c.stats)
		}
	}
}

func TestShortRetryCapsBackfillWhenSamplesRunOut(t *testing.T) {
	c := client{shortRetry: true, stats: &Stats{}, allow: func(netip.AddrPort) bool { return false }}
	cur := Cursor{}
	for i := range 96 {
		task := pending{Hash: fmt.Sprintf("%040x", i+1)}
		if i >= 20 {
			task.Attempts = 1
		}
		cur.Queue = append(cur.Queue, task)
	}
	c.resolve(t.Context(), &cur, Options{}, 96)
	if c.stats.RetryReserve != 3 || c.stats.RetryLookups != 12 || c.stats.Lookups != 32 || len(cur.Queue) != 84 {
		t.Fatalf("unexpected backfill %+v remaining=%d", c.stats, len(cur.Queue))
	}
}

func TestProductiveHintsSurviveCooldown(t *testing.T) {
	cur := Cursor{Cooldown: map[string]int64{}}
	routes := map[netip.Addr]routeHint{}
	for i := range 130 {
		ip := netip.AddrFrom4([4]byte{127, 0, 0, byte(i + 1)})
		routes[ip] = routeHint{Addr: netip.AddrPortFrom(ip, 5000), Seen: int64(5000 + i), Sampler: i < 30, Productive: i < 30}
		cur.Cooldown[routerKey(ip)] = 5600
		if i == 29 {
			cur.Cooldown[routerKey(ip)] = 9000
		}
	}
	cur.retainRoutes(routes)
	n := 0
	for _, h := range cur.Routes {
		if h.Productive {
			n++
		}
		if h.Seen == 5029 {
			t.Fatal("retained unusable sampler at expense of a fresh route")
		}
	}
	if n != 24 || len(cur.Routes) != 96 || cur.Routes[24].Seen != 5129 {
		t.Fatal(n, len(cur.Routes))
	}
}

func TestLargeBatchRequiresExplicitPacing(t *testing.T) {
	for _, tc := range []struct{ n, ms, udp, tcp, slots int }{
		{96, 50, 50, 50, 12}, {128, 10, 35, 50, 12}, {768, 0, 35, 50, 12},
		{768, 10, 10, 10, 80}, {768, 20, 20, 20, 50}, {4, 125, 125, 125, 4},
	} {
		u, d, w := pacing(tc.n, time.Duration(tc.ms)*time.Millisecond)
		if u.Milliseconds() != int64(tc.udp) || d.Milliseconds() != int64(tc.tcp) || w != tc.slots {
			t.Errorf("pacing %+v: %s %s %d", tc, u, d, w)
		}
	}
}

func TestPumpAcceptsMoreThan256MatchedReplies(t *testing.T) {
	listen := func() *net.UDPConn {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	conn, router := listen(), listen()
	const count = 320
	go func() {
		for range count {
			var b [512]byte
			n, addr, err := router.ReadFromUDP(b[:])
			if err != nil {
				return
			}
			q, _, err := decode(b[:n])
			if err != nil {
				return
			}
			router.WriteToUDP(encode(dict{"t": q["t"], "y": "r", "r": dict{"id": strings.Repeat("q", 20)}}), addr)
		}
	}()
	c := client{conn: conn, id: strings.Repeat("c", 20), budget: count, wait: time.Second, nodes: map[netip.Addr]node{}, allow: func(ap netip.AddrPort) bool { return ap.Addr().IsLoopback() }, stats: &Stats{}}
	batch := make([]query, count)
	for i := range batch {
		batch[i] = query{router.LocalAddr().(*net.UDPAddr).AddrPort(), fmt.Sprintf("%020d", i)}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	got := c.exchange(ctx, "get_peers", batch)
	if len(got) != count || c.stats.Queries != count {
		t.Fatalf("got %d: %+v", len(got), c.stats)
	}
}

func TestPersistedSamplerCooldown(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.1")
	c := client{stats: &Stats{}, nodes: map[netip.Addr]node{ip: {addr: netip.AddrPortFrom(ip, 6881), id: strings.Repeat("a", 20)}}}
	cur := Cursor{Cooldown: map[string]int64{}}
	var active []netip.AddrPort
	called := false
	err := c.sample(t.Context(), 8, &cur, map[string]bool{}, &active, 20, func(ctx context.Context, keys []string) ([]string, error) {
		called = true
		if len(keys) != 1 || keys[0] != routerKey(ip) {
			t.Fatal(keys)
		}
		return keys, nil
	})
	if err != nil || !called || c.stats.Queries != 0 {
		t.Fatal(err, called, c.stats)
	}
	err = c.sample(t.Context(), 8, &cur, map[string]bool{}, &active, 20, func(ctx context.Context, _ []string) ([]string, error) { return nil, context.DeadlineExceeded })
	if err != context.DeadlineExceeded || c.stats.Queries != 0 {
		t.Fatal("queried without cooldown state", err)
	}
}

func TestSamplerGuardDoesNotExpireProductiveRoute(t *testing.T) {
	proven := routeHint{Sampler: true, Productive: true}
	if routeLifetime(proven) <= 1801 || routeLifetime(routeHint{Sampler: true}) != 1800 {
		t.Fatal("incorrect reuse window")
	}
}

func TestMetadataUsesFifthAlternative(t *testing.T) {
	raw := encode(dict{"name": "Public dataset", "piece length": 16384, "length": 20, "pieces": strings.Repeat("x", 20), "padding": strings.Repeat("x", blockSize)})
	sum := sha1.Sum(raw)
	hash := string(sum[:])
	var peers []netip.AddrPort
	for i := 0; i < 5; i++ {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { listener.Close() })
		peers = append(peers, listener.Addr().(*net.TCPAddr).AddrPort())
		if i == 4 {
			go func() { _ = fakePeer(listener, hash, raw) }()
		} else {
			go func() {
				if c, e := listener.Accept(); e == nil {
					c.Close()
				}
			}()
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	c := client{allow: func(ap netip.AddrPort) bool { return ap.Addr().IsLoopback() }, stats: &Stats{}}
	m, ok := c.fetchFromPeers(ctx, peers, hash)
	if !ok || m.Hash != hex.EncodeToString(sum[:]) || c.stats.Connections != 5 {
		t.Fatalf("lost verified alternate: %+v", c.stats)
	}
}

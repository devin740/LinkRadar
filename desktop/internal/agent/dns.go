package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
)

// A TUN gateway can return only benchmark IPs for public names. Never dial
// those addresses. A user can opt into an independent HTTPS lookup for this
// case. Private, mixed, literal and ordinary DNS responses are never retried.
type dnsFallback struct {
	enabled   atomic.Bool
	blockedAt atomic.Int64
	mu        sync.Mutex
	cache     map[string]dnsRecord
}
type dnsRecord struct {
	addresses []netip.Addr
	expires   time.Time
}

var benchmark = netip.MustParsePrefix("198.18.0.0/15")
var dnsClient = &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: time.Minute}, Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (d *dnsFallback) detected() bool {
	return time.Since(time.Unix(d.blockedAt.Load(), 0)) < 5*time.Minute
}

func (d *dnsFallback) resolve(ctx context.Context, host string, ips []netip.Addr) ([]netip.Addr, error) {
	if len(ips) == 0 || len(host) > 253 || !hostName.MatchString(host) {
		return ips, nil
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return ips, nil
	}
	for _, ip := range ips {
		if !benchmark.Contains(ip.Unmap()) {
			return ips, nil
		}
	}
	host = strings.ToLower(host)
	for _, suffix := range []string{".lan", ".local", ".localhost", ".home", ".internal", ".arpa", ".test", ".invalid", ".onion"} {
		if strings.HasSuffix(host, suffix) {
			return ips, nil
		}
	}
	d.blockedAt.Store(time.Now().Unix())
	if !d.enabled.Load() {
		return ips, nil
	}
	d.mu.Lock()
	record := d.cache[host]
	d.mu.Unlock()
	if time.Now().Before(record.expires) {
		return record.addresses, nil
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://dns.alidns.com/resolve?type=A&name="+url.QueryEscape(host), nil)
	if err != nil {
		return nil, err
	}
	res, err := dnsClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("DNS lookup failed")
	}
	record, err = readDNS(host, io.LimitReader(res.Body, 32768))
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	if len(d.cache) >= 256 || d.cache == nil {
		d.cache = map[string]dnsRecord{}
	}
	d.cache[host] = record
	d.mu.Unlock()
	return record.addresses, nil
}

func readDNS(host string, r io.Reader) (dnsRecord, error) {
	var result struct {
		Status   int
		TC       bool
		Question struct {
			Name string
			Type int
		}
		Answer []struct {
			Name, Data string
			Type, TTL  int
		}
	}
	var rec dnsRecord
	invalid := errors.New("no valid public DNS answer")
	if err := json.NewDecoder(r).Decode(&result); err != nil || result.Status != 0 || result.TC || result.Question.Type != 1 || !strings.EqualFold(strings.TrimSuffix(result.Question.Name, "."), host) {
		return rec, invalid
	}
	ttl := 120
	for _, a := range result.Answer {
		if a.Type != 1 {
			continue
		}
		ip, err := netip.ParseAddr(a.Data)
		if err != nil || !ip.Is4() || !fetch.IsPublicIP(ip) {
			return dnsRecord{}, invalid
		}
		rec.addresses = append(rec.addresses, ip)
		ttl = min(ttl, max(0, a.TTL))
	}
	if len(rec.addresses) == 0 {
		return rec, invalid
	}
	rec.expires = time.Now().Add(time.Duration(ttl) * time.Second)
	return rec, nil
}

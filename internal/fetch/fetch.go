// Package fetch is the only HTTP client used for public-internet crawling.
//
// Guarantees:
//   - only http/https; every dial target (including after redirects) is resolved and checked
//     against loopback/private/link-local/CGNAT/metadata ranges, and the checked IP is dialled
//     directly so DNS rebinding cannot swap it;
//   - redirects are limited and, when AllowedHosts is set, may not leave those hosts;
//   - response bodies are capped and decoded to UTF-8;
//   - per-host politeness is enforced across processes through the host_throttle table, and
//     Retry-After / 429 / 503 block the host for the advertised time.
package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/net/html/charset"
)

// Error kinds, used for zero-yield diagnosis and retry decisions.
const (
	KindNetwork       = "network_error"
	KindTimeout       = "timeout"
	KindRestricted    = "access_restricted" // 403, bot challenge, captcha
	KindRateLimited   = "rate_limited"      // 429 / Retry-After / host blocked
	KindLoginRequired = "login_required"
	KindNotFound      = "not_found"
	KindServer        = "server_error"
	KindTooLarge      = "too_large"
	KindBlocked       = "blocked_target" // SSRF protection
	KindThrottled     = "throttled"      // politeness slot too far away; requeue later
)

type Error struct {
	Kind       string
	Status     int
	RetryAfter time.Duration
	Err        error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s (status %d): %v", e.Kind, e.Status, e.Err)
	}
	return fmt.Sprintf("%s (status %d)", e.Kind, e.Status)
}
func (e *Error) Unwrap() error { return e.Err }

// KindOf returns the error kind or "".
func KindOf(err error) string {
	var fe *Error
	if errors.As(err, &fe) {
		return fe.Kind
	}
	return ""
}

// Retryable reports whether a later retry may succeed.
func Retryable(err error) bool {
	switch KindOf(err) {
	case KindNetwork, KindTimeout, KindRateLimited, KindServer, KindThrottled:
		return true
	}
	return false
}

type Fetcher struct {
	// SyntheticDNS is an optional desktop resolver, configured before first use.
	// Its answers still pass the ordinary public-address checks and IP pinning.
	SyntheticDNS func(context.Context, string, []netip.Addr) ([]netip.Addr, error)
	pool         *pgxpool.Pool
	client       *http.Client
	maxBytes     int64
	userAgent    string
	allowPrivate bool
	proxy        atomic.Pointer[proxyState] // current egress proxy (nil: direct)
	transport    *http.Transport
	mu           sync.Mutex
	local        map[string]time.Time // fallback throttle when pool is nil
}

type Options struct {
	NoRedirect      bool
	RedirectAllowed func(*url.URL) bool
	Timeout         time.Duration
	RequestInterval time.Duration // min spacing between requests to the same host
	MaxWait         time.Duration // longest we wait for a politeness slot before giving up (KindThrottled)
	AllowedHosts    []string      // if set, the URL and all redirects must stay on these hosts (or subdomains)
	Referer         string
	MaxBytes        int64
	// ReadPrefix returns at most MaxBytes of raw content even if a server ignores Range.
	ReadPrefix bool
	Method     string
	Body       []byte
	Header     http.Header
}

type Response struct {
	Elapsed     time.Duration `json:"-"` // transfer time excluding the host queue
	URL         string
	FinalURL    string
	Status      int
	Header      http.Header
	ContentType string
	Body        []byte // UTF-8 decoded for text content
}

// Proxy modes.
const (
	ProxyOff      = "off"
	ProxyAll      = "all"      // every request goes through the proxy
	ProxyFallback = "fallback" // direct first; through the proxy when the direct connection fails
)

type proxyState struct {
	url  *url.URL
	addr string // host:port of the proxy (dialled without IP checks)
	mode string
}

type viaProxyKey struct{}

// New creates the crawler client. proxy is an optional explicit egress proxy URL
// (LR_FETCH_PROXY); environment proxy variables are never used implicitly. The proxy can be
// changed at runtime with SetProxy (admin setting).
func New(pool *pgxpool.Pool, maxBytes int64, userAgent string, allowPrivate bool, proxy ...string) *Fetcher {
	f := &Fetcher{pool: pool, maxBytes: maxBytes, userAgent: userAgent, allowPrivate: allowPrivate, local: map[string]time.Time{}}
	if len(proxy) > 0 && proxy[0] != "" {
		_ = f.SetProxy(proxy[0], ProxyAll)
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: func(r *http.Request) (*url.URL, error) {
			ps := f.proxy.Load()
			if ps == nil {
				return nil, nil
			}
			if ps.mode == ProxyAll || r.Context().Value(viaProxyKey{}) != nil {
				return ps.url, nil
			}
			return nil, nil
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if ps := f.proxy.Load(); ps != nil && addr == ps.addr {
				return dialer.DialContext(ctx, network, addr) // configured egress proxy (trusted, operator-set)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if f.SyntheticDNS != nil && !f.allowPrivate {
				ips, err = f.SyntheticDNS(ctx, host, ips)
				if err != nil {
					return nil, err
				}
			}
			var lastErr error = &Error{Kind: KindBlocked, Err: fmt.Errorf("no allowed address for %s", host)}
			for _, ip := range ips {
				if !f.allowPrivate && !IsPublicIP(ip) {
					lastErr = &Error{Kind: KindBlocked, Err: fmt.Errorf("address %s of %s is not public", ip, host)}
					continue
				}
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	f.transport = transport
	f.client = &http.Client{Transport: transport}
	return f
}

// SetProxy changes the egress proxy: raw is http://, https:// or socks5:// (empty or mode
// "off" disables it).
func (f *Fetcher) SetProxy(raw, mode string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" || mode == ProxyOff || mode == "" {
		if f.proxy.Swap(nil) != nil && f.transport != nil {
			f.transport.CloseIdleConnections()
		}
		return nil
	}
	pu, err := ParseProxy(raw)
	if err != nil {
		return err
	}
	if mode != ProxyAll && mode != ProxyFallback {
		mode = ProxyAll
	}
	port := pu.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80", "socks5": "1080", "socks5h": "1080"}[pu.Scheme]
	}
	next := &proxyState{url: pu, addr: net.JoinHostPort(pu.Hostname(), port), mode: mode}
	prev := f.proxy.Swap(next)
	if f.transport != nil && (prev == nil || prev.url.String() != pu.String() || prev.mode != mode) {
		f.transport.CloseIdleConnections()
	}
	return nil
}

// ProxyFunc is the current proxy as an http.Transport.Proxy function (for other clients).
func (f *Fetcher) ProxyFunc() func(*http.Request) (*url.URL, error) {
	return func(*http.Request) (*url.URL, error) {
		if ps := f.proxy.Load(); ps != nil && ps.mode == ProxyAll {
			return ps.url, nil
		}
		return nil, nil
	}
}

// ProxyInfo describes the current proxy for display (credentials removed).
func (f *Fetcher) ProxyInfo() (redacted, mode string) {
	ps := f.proxy.Load()
	if ps == nil {
		return "", ProxyOff
	}
	return ps.url.Redacted(), ps.mode
}

// ParseProxy validates a proxy URL.
func ParseProxy(raw string) (*url.URL, error) {
	pu, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || pu.Hostname() == "" {
		return nil, errors.New("代理地址无效，格式如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080")
	}
	switch pu.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, errors.New("代理只支持 http、https、socks5")
	}
	return pu, nil
}

// checkProxiedHost keeps the private-address protection when a request goes through a proxy
// (the proxy resolves the name, so we resolve it here first).
func (f *Fetcher) checkProxiedHost(ctx context.Context, host string) error {
	if f.allowPrivate {
		return nil
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !IsPublicIP(ip) {
			return &Error{Kind: KindBlocked, Err: fmt.Errorf("address %s is not public", ip)}
		}
		return nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return &Error{Kind: KindNetwork, Err: err} // fail closed: we cannot prove the target is public
	}
	for _, ip := range ips {
		if !IsPublicIP(ip) {
			return &Error{Kind: KindBlocked, Err: fmt.Errorf("address %s of %s is not public", ip, host)}
		}
	}
	return nil
}

var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "255.255.255.255/32",
		"::/128", "::1/128", "fc00::/7", "fe80::/10", "ff00::/8", "64:ff9b::/96", "2001:db8::/32",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// IsPublicIP reports whether ip is a globally routable unicast address.
func IsPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// ValidateURL checks scheme and literal-IP hosts before any network activity.
func (f *Fetcher) ValidateURL(raw string, allowed []string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, &Error{Kind: KindBlocked, Err: err}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, &Error{Kind: KindBlocked, Err: fmt.Errorf("scheme %q not allowed", u.Scheme)}
	}
	if u.User != nil {
		return nil, &Error{Kind: KindBlocked, Err: errors.New("credentials in URL not allowed")}
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, &Error{Kind: KindBlocked, Err: errors.New("empty host")}
	}
	if ip, err := netip.ParseAddr(host); err == nil && !f.allowPrivate && !IsPublicIP(ip) {
		return nil, &Error{Kind: KindBlocked, Err: fmt.Errorf("address %s is not public", ip)}
	}
	if !f.allowPrivate && (host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local")) {
		return nil, &Error{Kind: KindBlocked, Err: fmt.Errorf("host %s not allowed", host)}
	}
	if len(allowed) > 0 && !HostAllowed(host, allowed) {
		return nil, &Error{Kind: KindBlocked, Err: fmt.Errorf("host %s outside source scope", host)}
	}
	return u, nil
}

// HostAllowed: host equals or is a subdomain of an allowed host.
func HostAllowed(host string, allowed []string) bool {
	host = strings.ToLower(host)
	for _, a := range allowed {
		a = strings.ToLower(strings.TrimPrefix(a, "www."))
		if host == a || strings.HasSuffix(host, "."+a) {
			return true
		}
	}
	return false
}

// reserve obtains the next politeness slot for host and waits for it.
func (f *Fetcher) reserve(ctx context.Context, host string, interval, maxWait time.Duration) error {
	if interval <= 0 {
		interval = time.Second
	}
	if maxWait <= 0 {
		maxWait = 2 * time.Minute
	}
	// Check and take the slot in one operation. A rejected reservation
	// must not postpone the very request that will retry it.
	var wait time.Duration
	if f.pool != nil {
		var micros int64
		err := f.pool.QueryRow(ctx, `
			INSERT INTO host_throttle (host, next_at) VALUES ($1, now() + $2 * interval '1 microsecond')
			ON CONFLICT (host) DO UPDATE SET next_at = greatest(host_throttle.next_at, now()) + $2 * interval '1 microsecond'
			WHERE (host_throttle.blocked_until IS NULL OR host_throttle.blocked_until<=now())
			  AND host_throttle.next_at<=now()+$3 * interval '1 microsecond'
			RETURNING (extract(epoch FROM next_at-now())*1000000)::bigint`,
			host, interval.Microseconds(), maxWait.Microseconds()).Scan(&micros)
		if errors.Is(err, pgx.ErrNoRows) {
			// The retry estimate is advisory. A later caller still has to
			// acquire its own slot, even if the deadline has since expired.
			var blocked bool
			var retryMS int64
			err = f.pool.QueryRow(ctx, `SELECT coalesce(blocked_until>now(),false),
				greatest(1,ceil(extract(epoch FROM greatest(next_at,blocked_until)-now())*1000))::bigint
				FROM host_throttle WHERE host=$1`, host).Scan(&blocked, &retryMS)
			if err == nil {
				kind := KindThrottled
				if blocked {
					kind = KindRateLimited
				}
				return &Error{Kind: kind, RetryAfter: time.Duration(retryMS) * time.Millisecond, Err: fmt.Errorf("host %s not ready", host)}
			}
		}
		if err != nil {
			return &Error{Kind: KindNetwork, Err: fmt.Errorf("throttle: %w", err)}
		}
		wait = time.Duration(micros-interval.Microseconds()) * time.Microsecond
	} else {
		f.mu.Lock()
		now := time.Now()
		next := f.local[host]
		if next.Before(now) {
			next = now
		}
		wait = next.Sub(now)
		if wait <= maxWait {
			f.local[host] = next.Add(interval)
		}
		f.mu.Unlock()
		if wait > maxWait {
			return &Error{Kind: KindThrottled, RetryAfter: wait, Err: fmt.Errorf("next slot for %s in %s", host, wait.Round(time.Second))}
		}
	}
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return &Error{Kind: KindTimeout, Err: ctx.Err()}
		case <-t.C:
		}
	}
	return nil
}

func (f *Fetcher) blockHost(host string, d time.Duration, reason string) {
	if d <= 0 {
		d = 5 * time.Minute
	}
	if d > 6*time.Hour {
		d = 6 * time.Hour
	}
	if f.pool == nil {
		f.mu.Lock()
		if until := time.Now().Add(d); until.After(f.local[host]) {
			f.local[host] = until
		}
		f.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = f.pool.Exec(ctx, `INSERT INTO host_throttle (host, blocked_until, block_reason) VALUES ($1, now() + $2 * interval '1 second', $3)
		ON CONFLICT (host) DO UPDATE SET blocked_until=excluded.blocked_until, block_reason=excluded.block_reason
		WHERE host_throttle.blocked_until IS NULL OR host_throttle.blocked_until < excluded.blocked_until`, host, int64((d+time.Second-1)/time.Second), reason)
}

func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

// Interstitial markers: present only on challenge pages themselves.
var challengeMarkers = [][]byte{
	[]byte("<title>Just a moment...</title>"), []byte("cf_chl_opt"), []byte("cf-chl-widget"), []byte("cf-challenge-running"),
	[]byte("Checking your browser"),
}

// Weak markers also appear on ordinary pages (Cloudflare's injected bot-management script,
// a captcha on a comment form); they count only on a near-empty page.
var weakChallengeMarkers = [][]byte{[]byte("challenge-platform"), []byte("g-recaptcha"), []byte("h-captcha"), []byte("turnstile"),
	[]byte("请完成安全验证"), []byte("访问验证"), []byte("滑动验证"), []byte("人机验证")}

// DetectChallenge reports bot-challenge / captcha interstitials.
func DetectChallenge(body []byte) bool {
	head := body
	if len(head) > 64<<10 {
		head = head[:64<<10]
	}
	for _, m := range challengeMarkers {
		if bytes.Contains(head, m) {
			return true
		}
	}
	if len(body) < 12<<10 && bytes.Count(body, []byte("<a ")) < 5 {
		for _, m := range weakChallengeMarkers {
			if bytes.Contains(head, m) {
				return true
			}
		}
	}
	return false
}

type observeKey struct{}

func Observe(ctx context.Context, fn func(string, error)) context.Context {
	return context.WithValue(ctx, observeKey{}, fn)
}

type observedTransport struct {
	http.RoundTripper
	observe func(string, error)
}

func (t observedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(r)
	t.observe(r.URL.Hostname(), err)
	return resp, err
}

func (f *Fetcher) Do(ctx context.Context, raw string, opt Options) (*Response, error) {
	u, err := f.ValidateURL(raw, opt.AllowedHosts)
	if err != nil {
		return nil, err
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 20 * time.Second
	}
	maxBytes := opt.MaxBytes
	if maxBytes <= 0 {
		maxBytes = f.maxBytes
	}
	host := strings.ToLower(u.Hostname())
	if err := f.reserve(ctx, host, opt.RequestInterval, opt.MaxWait); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, opt.Timeout)
	defer cancel()
	method := opt.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if opt.Body != nil {
		body = bytes.NewReader(opt.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, &Error{Kind: KindBlocked, Err: err}
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,application/json;q=0.8,*/*;q=0.5")
	// Let each site serve its native version unless the caller requests a language.
	if opt.Referer != "" {
		req.Header.Set("Referer", opt.Referer)
	}
	for k, vs := range opt.Header {
		req.Header.Del(k)
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if host == githubAPI {
		if err := f.githubReady(ctx, githubBucket(req)); err != nil {
			return nil, err
		}
	}
	client := *f.client
	if obs, ok := ctx.Value(observeKey{}).(func(string, error)); ok {
		client.Transport = observedTransport{client.Transport, obs}
	}
	redirects := 0
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		redirects++
		if opt.NoRedirect || redirects > 5 || (opt.RedirectAllowed != nil && !opt.RedirectAllowed(r.URL)) {
			return &Error{Kind: KindBlocked, Err: errors.New("too many redirects")}
		}
		if _, err := f.ValidateURL(r.URL.String(), opt.AllowedHosts); err != nil {
			return err
		}
		return nil
	}
	ps := f.proxy.Load()
	if ps != nil && ps.mode == ProxyAll {
		if err := f.checkProxiedHost(ctx, host); err != nil {
			return nil, err
		}
	}
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil && ps != nil && ps.mode == ProxyFallback && ctx.Err() == nil && !isBlocked(err) && opt.Body == nil {
		// direct connection failed (blocked, reset, timeout): retry once through the proxy
		if cerr := f.checkProxiedHost(ctx, host); cerr == nil {
			req2 := req.Clone(context.WithValue(ctx, viaProxyKey{}, true))
			if r2, err2 := client.Do(req2); err2 == nil {
				resp, err = r2, nil
			}
		}
	}
	if err != nil {
		var fe *Error
		if errors.As(err, &fe) {
			return nil, fe
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, &Error{Kind: KindTimeout, Err: err}
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return nil, &Error{Kind: KindTimeout, Err: err}
		}
		return nil, &Error{Kind: KindNetwork, Err: err}
	}
	defer resp.Body.Close()
	out := &Response{URL: raw, FinalURL: resp.Request.URL.String(), Status: resp.StatusCode, Header: resp.Header, ContentType: resp.Header.Get("Content-Type")}
	limit := maxBytes + 1
	if opt.ReadPrefix {
		limit = maxBytes
	}
	limited := io.LimitReader(resp.Body, limit)
	data, err := io.ReadAll(limited)
	out.Elapsed = time.Since(started)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out, &Error{Kind: KindTimeout, Status: resp.StatusCode, Err: err}
		}
		return out, &Error{Kind: KindNetwork, Status: resp.StatusCode, Err: err}
	}
	if int64(len(data)) > maxBytes {
		return out, &Error{Kind: KindTooLarge, Status: resp.StatusCode, Err: fmt.Errorf("body exceeds %d bytes", maxBytes)}
	}
	// Explicitly requested encodings are still compressed here. Go removes
	// Content-Encoding when it decompresses a response automatically.
	encoding := strings.TrimSpace(resp.Header.Get("Content-Encoding"))
	plain := encoding == "" || strings.EqualFold(encoding, "identity")
	if plain && !opt.ReadPrefix && isText(out.ContentType) {
		if r, err := charset.NewReader(bytes.NewReader(data), out.ContentType); err == nil {
			if dec, err := io.ReadAll(r); err == nil {
				data = dec
			}
		}
	}
	out.Body = data
	if host == githubAPI && strings.EqualFold(resp.Request.URL.Hostname(), githubAPI) {
		if err := f.observeGitHub(req, out, time.Now()); err != nil {
			return out, err
		}
	}
	switch {
	case resp.StatusCode == 429 || resp.StatusCode == 503:
		ra := parseRetryAfter(resp.Header.Get("Retry-After"))
		if resp.StatusCode == 429 || ra > 0 {
			if ra <= 0 {
				ra = 10 * time.Minute
			}
			f.blockHost(host, ra, fmt.Sprintf("HTTP %d", resp.StatusCode))
			return out, &Error{Kind: KindRateLimited, Status: resp.StatusCode, RetryAfter: ra}
		}
		return out, &Error{Kind: KindServer, Status: resp.StatusCode}
	case resp.StatusCode == 401:
		return out, &Error{Kind: KindLoginRequired, Status: resp.StatusCode}
	case resp.StatusCode == 403:
		return out, &Error{Kind: KindRestricted, Status: resp.StatusCode}
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		return out, &Error{Kind: KindNotFound, Status: resp.StatusCode}
	case resp.StatusCode >= 500:
		return out, &Error{Kind: KindServer, Status: resp.StatusCode}
	case resp.StatusCode >= 400:
		return out, &Error{Kind: KindRestricted, Status: resp.StatusCode}
	}
	if DetectChallenge(data) {
		return out, &Error{Kind: KindRestricted, Status: resp.StatusCode, Err: errors.New("bot challenge / captcha page")}
	}
	return out, nil
}

func isText(ct string) bool {
	ct = strings.ToLower(ct)
	return ct == "" || strings.HasPrefix(ct, "text/") || strings.Contains(ct, "html") || strings.Contains(ct, "xml") || strings.Contains(ct, "json")
}

func isBlocked(err error) bool {
	var fe *Error
	return errors.As(err, &fe) && fe.Kind == KindBlocked
}

// PublicOnly avoids passing a private service exception to its results.
func (f *Fetcher) PublicOnly() *Fetcher {
	if !f.allowPrivate {
		return f
	}
	other := New(f.pool, f.maxBytes, f.userAgent, false)
	other.proxy.Store(f.proxy.Load())
	other.SyntheticDNS = f.SyntheticDNS
	return other
}

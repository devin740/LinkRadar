package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestIsPublicIP(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "::1", "fd00::1", "fe80::1", "0.0.0.0", "::ffff:127.0.0.1"} {
		if IsPublicIP(netip.MustParseAddr(s)) {
			t.Errorf("%s considered public", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if !IsPublicIP(netip.MustParseAddr(s)) {
			t.Errorf("%s considered private", s)
		}
	}
}

func TestSSRFBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer srv.Close()
	f := New(nil, 1<<20, "test", false)
	ctx := context.Background()
	for _, u := range []string{srv.URL, "http://localhost/", "http://169.254.169.254/latest/meta-data/", "file:///etc/passwd", "gopher://x", "http://user:pw@example.com/", "javascript:alert(1)", "http://[::1]:80/"} {
		_, err := f.Do(ctx, u, Options{RequestInterval: time.Millisecond})
		if KindOf(err) != KindBlocked {
			t.Errorf("%s: expected blocked, got %v", u, err)
		}
	}
}

func TestRedirectToPrivateBlocked(t *testing.T) {
	// Even with private fetch allowed for the first hop (test server), redirects outside
	// AllowedHosts are refused.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) }))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://evil.localhost.test/", http.StatusFound)
	}))
	defer redir.Close()
	f := New(nil, 1<<20, "test", true)
	_, err := f.Do(context.Background(), redir.URL, Options{AllowedHosts: []string{"127.0.0.1"}, RequestInterval: time.Millisecond})
	if KindOf(err) != KindBlocked {
		t.Fatalf("expected blocked redirect, got %v", err)
	}
}

func TestBodyLimitAndRateLimit(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, 4096))
	}))
	defer big.Close()
	f := New(nil, 1024, "test", true)
	if _, err := f.Do(context.Background(), big.URL, Options{RequestInterval: time.Millisecond}); KindOf(err) != KindTooLarge {
		t.Fatalf("expected too_large, got %v", err)
	}
	limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
	}))
	defer limited.Close()
	_, err := f.Do(context.Background(), limited.URL, Options{RequestInterval: time.Millisecond})
	var fe *Error
	if KindOf(err) != KindRateLimited {
		t.Fatalf("expected rate_limited, got %v", err)
	}
	_ = fe
	// The host is now blocked locally: the next request waits/throttles instead of hitting it.
	_, err = f.Do(context.Background(), limited.URL, Options{RequestInterval: time.Millisecond, MaxWait: time.Second})
	if KindOf(err) != KindThrottled {
		t.Fatalf("expected throttled after Retry-After, got %v", err)
	}
}

func TestChallengeDetected(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html><title>Just a moment...</title></html>"))
	}))
	defer s.Close()
	f := New(nil, 1<<20, "test", true)
	if _, err := f.Do(context.Background(), s.URL, Options{RequestInterval: time.Millisecond}); KindOf(err) != KindRestricted {
		t.Fatalf("expected restricted, got %v", err)
	}
}

func TestProxyStillBlocksPrivateTargets(t *testing.T) {
	f := New(nil, 1<<20, "test", false, "http://127.0.0.1:9")
	if _, err := f.Do(context.Background(), "http://localhost.:80/", Options{RequestInterval: time.Millisecond}); KindOf(err) != KindBlocked {
		t.Fatalf("expected blocked via proxy, got %v", err)
	}
	if _, err := f.Do(context.Background(), "http://10.0.0.1/", Options{RequestInterval: time.Millisecond}); KindOf(err) != KindBlocked {
		t.Fatalf("expected blocked literal ip, got %v", err)
	}
}

func TestPrefixAgainstServerIgnoringRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 128<<10)) }))
	defer srv.Close()
	f := New(nil, 1<<20, "test", true)
	res, err := f.Do(t.Context(), srv.URL, Options{ReadPrefix: true, MaxBytes: 4096})
	if err != nil || len(res.Body) != 4096 {
		t.Fatalf("prefix: %v %v", res, err)
	}
}

// Some catalogue exports declare HTML with a charset even for gzip bytes.
// An explicit Accept-Encoding leaves decompression to the caller.
func TestEncodedCataloguePreservesGzipBytes(t *testing.T) {
	raw := "\x1f\x8b\x08\x00\xff\xfe"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.Header().Set("Content-Encoding", "gzip")
		w.Write([]byte(raw))
	}))
	defer srv.Close()
	f := New(nil, 1<<20, "test", true)
	resp, err := f.Do(context.Background(), srv.URL, Options{Header: http.Header{"Accept-Encoding": {"gzip"}}})
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != raw {
		t.Fatalf("gzip payload was transcoded: %x", resp.Body)
	}
}

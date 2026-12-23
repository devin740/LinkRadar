package fetch

import (
	"bytes"
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const githubAPI = "api.github.com"

// Keep normal per-host request spacing. Persist primary quota resets
// separately so /repos exhaustion cannot block /search/repositories.
// Never put credentials in a throttle key.
func githubBucket(req *http.Request) string {
	key := githubAPI + "#core"
	if strings.HasPrefix(req.URL.Path, "/search/") {
		key = githubAPI + "#search"
	}
	if req.Header.Get("Authorization") != "" {
		key += ":authenticated"
	}
	return key
}

func (f *Fetcher) githubReady(ctx context.Context, key string) error {
	var wait time.Duration
	if f.pool == nil {
		f.mu.Lock()
		wait = time.Until(f.local[key])
		f.mu.Unlock()
	} else {
		var ms int64
		err := f.pool.QueryRow(ctx, `SELECT coalesce(ceil(extract(epoch FROM max(blocked_until)-now())*1000),0)::bigint
			FROM host_throttle WHERE host=$1 OR host=$2`, key, githubAPI).Scan(&ms)
		if err != nil {
			return &Error{Kind: KindNetwork, Err: err}
		}
		wait = time.Duration(ms) * time.Millisecond
	}
	if wait > 0 {
		return &Error{Kind: KindRateLimited, RetryAfter: wait}
	}
	return nil
}

func (f *Fetcher) observeGitHub(req *http.Request, resp *Response, now time.Time) error {
	denied := resp.Status == 403 || resp.Status == 429
	h := resp.Header
	wait := parseRetryAfter(h.Get("Retry-After"))
	exhausted := h.Get("X-RateLimit-Remaining") == "0"
	key := githubAPI
	if exhausted {
		if wait <= 0 {
			key = githubBucket(req)
		}
		if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && reset > now.Unix() {
			wait = max(wait, time.Unix(reset, 0).Sub(now)+time.Second)
		}
	} else if !denied || (resp.Status == 403 && wait <= 0 && !bytes.Contains(bytes.ToLower(resp.Body[:min(len(resp.Body), 4096)]), []byte("rate limit"))) {
		return nil // ordinary permission failures must stay visible
	}
	if wait <= 0 {
		wait = time.Minute
	}
	f.blockHost(key, wait, "GitHub rate limit")
	if denied {
		return &Error{Kind: KindRateLimited, Status: resp.Status, RetryAfter: wait}
	}
	return nil // the last successful request still contains usable results
}

package fetch

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestGitHubPrimaryQuotaDoesNotCancelSearch(t *testing.T) {
	pool := testdb.New(t)
	f := New(pool, 1024, "test", true)
	ctx := context.Background()
	now := time.Now()
	core, _ := http.NewRequest("GET", "https://api.github.com/repos/test/project", nil)
	search, _ := http.NewRequest("GET", "https://api.github.com/search/repositories?q=test", nil)
	h := http.Header{}
	h.Set("X-RateLimit-Remaining", "0")
	h.Set("X-RateLimit-Reset", strconv.FormatInt(now.Unix()+120, 10))
	for _, status := range []int{200, 403, 429} {
		err := f.observeGitHub(core, &Response{Status: status, Header: h}, now)
		if (status == 200 && err != nil) || (status != 200 && KindOf(err) != KindRateLimited) {
			t.Fatalf("%d: %v", status, err)
		}
	}
	other := New(pool, 1024, "test", true)
	if KindOf(other.githubReady(ctx, githubBucket(core))) != KindRateLimited {
		t.Fatal("missing shared reset")
	}
	if err := other.githubReady(ctx, githubBucket(search)); err != nil {
		t.Fatal(err)
	}
	core.Header.Set("Authorization", "Bearer test")
	if err := other.githubReady(ctx, githubBucket(core)); err != nil {
		t.Fatal(err)
	}
}

func TestGitHub403DistinguishesPermissionAndThrottle(t *testing.T) {
	f := New(nil, 1024, "test", true)
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/test/project", nil)
	now := time.Now()
	resp := &Response{Status: 403, Header: http.Header{}, Body: []byte("Resource not accessible")}
	if err := f.observeGitHub(req, resp, now); err != nil {
		t.Fatalf("permission denied was converted to a throttle: %v", err)
	}
	resp.Header.Set("Retry-After", "125")
	err := f.observeGitHub(req, resp, now)
	if KindOf(err) != KindRateLimited || err.(*Error).RetryAfter != 125*time.Second || f.local[githubAPI].Before(now.Add(125*time.Second)) {
		t.Fatalf("bad secondary cooldown: %v", err)
	}
}

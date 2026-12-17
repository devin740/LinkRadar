package crawler

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/linkid"
)

type attachmentProbe func(*url.URL) *fetch.Response

func (c *Crawler) attachmentProbe(ctx context.Context, interval time.Duration, st *runStats) attachmentProbe {
	remaining := 2
	return func(u *url.URL) *fetch.Response {
		if remaining == 0 || ctx.Err() != nil {
			return nil
		}
		remaining--
		rules, err := c.robotsFor(ctx, u, interval, st)
		if err != nil || !rules.Allowed(u.RequestURI()) {
			return nil
		}
		st.requests.Add(1)
		header := http.Header{"Range": {"bytes=0-1023"}}
		if strings.HasSuffix(u.Path, ".zim.magnet") {
			header = nil
		} // validate the complete URI, bounded to 4 KiB
		resp, err := c.Fetch.PublicOnly().Do(ctx, u.String(), fetch.Options{AllowedHosts: []string{u.Hostname()}, NoRedirect: true, Timeout: 6 * time.Second, MaxWait: 5 * time.Second, RequestInterval: max(rules.CrawlDelay, interval), MaxBytes: 4096, Header: header})
		if err != nil {
			return nil
		}
		return resp
	}
}

func verifiedAttachment(base, u *url.URL, label string, probe attachmentProbe) (linkid.Link, bool) {
	if probe == nil || base.Scheme != "https" || base.Host != u.Host || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || label == "" {
		return linkid.Link{}, false
	}
	if !linkid.AttachmentURL(u, label) {
		return linkid.Link{}, false
	}
	res := probe(u)
	if res == nil || !linkid.AttachmentMatches(u, res.Status, res.Header, res.ContentType, res.Body) {
		return linkid.Link{}, false
	}
	return linkid.AttachmentIdentity(u.String())
}

// OriginAttachments adds the search task's request budget to the same
// publisher allowlist, robots checks, MIME and signature probes as collection.
func OriginAttachments(ctx context.Context, pool *pgxpool.Pool, f *fetch.Fetcher, interval time.Duration, claim func() bool) func(*url.URL) *fetch.Response {
	if f == nil {
		return nil
	}
	c := Crawler{Pool: pool, Fetch: f, robots: map[string]*Robots{}}
	probe := c.attachmentProbe(ctx, interval, &runStats{})
	left := 2
	return func(u *url.URL) *fetch.Response {
		if left == 0 || !claim() {
			return nil
		}
		left--
		return probe(u)
	}
}

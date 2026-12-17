package netsearch

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

type Reference struct {
	Title   string `json:"title"`
	Page    string `json:"page"`
	Rights  string `json:"rights,omitempty"`
	Variant int    `json:"variant"`
}

func (c *Client) claim() bool {
	if c.remaining != nil && c.remaining.Add(-1) < 0 {
		return false
	}
	return c.Total == nil || c.Total.Add(-1) >= 0
}
func (c *Client) headers(hdr map[string]string) http.Header {
	h := http.Header{}
	if c.Language != "" {
		h.Set("Accept-Language", c.Language+", *;q=0.5")
	}
	for k, v := range hdr {
		h.Set(k, v)
	}
	return h
}
func (c *Client) forEngine(e Engine, p Plan) *Client {
	if c == nil {
		return nil
	}
	id := e.ID()
	local := *c
	limit := int32(12)
	if !c.Background {
		limit = 6 // leave shared request capacity for slower indexes
	}
	if cap, ok := capabilities[id]; ok {
		limit = int32(cap.Limit)
		local.Interval = max(c.Interval, time.Second)
		if id == "releases" {
			local.Interval = max(local.Interval, 2100*time.Millisecond)
		}
		if u, err := url.Parse(e.Home()); err == nil && u.Hostname() != "" {
			local.host = u.Hostname()
		}
		if id == "searxng" {
			if u, err := url.Parse(SearxURL()); err == nil {
				local.host = u.Hostname()
			}
		}
	}
	local.remaining = new(atomic.Int32)
	local.remaining.Store(limit)
	local.Language = p.Language
	return &local
}
func Budget(n int32) *atomic.Int32 { b := new(atomic.Int32); b.Store(n); return b }

// Filter each alternative against its own positive terms. Version, target OS
// and architecture are checked against each link, not a sibling asset.
func eligible(p Plan, kw string, h Hit) bool {
	if !p.Accept(h.Title) {
		return false
	}
	plain := entityTerms(kw)
	if h.Reference {
		return len(plain) > 0 && len(Relevant([]Hit{h}, strings.Join(plain, " "))) != 0
	}
	if len(plain) > 0 && len(Relevant([]Hit{h}, strings.Join(plain, " "))) == 0 {
		return false
	}
	return len(plain) > 0 || len(strings.Fields(kw)) > 0
}
func searchVariants(ctx context.Context, c *Client, e Engine, p Plan) ([]Hit, []Reference, int, error) {
	var hits []Hit
	var refs []Reference
	var raw int
	seen := map[string]bool{}
	id := e.ID()
	local := c.forEngine(e, p)
	for _, v := range p.ForEngine(id) {
		index := 0
		for i, x := range p.Variants {
			if x == v {
				index = i
				break
			}
		}
		if ctx.Err() != nil {
			return hits, refs, raw, ctx.Err()
		}
		if local != nil {
			local.Language = v.Language
			if fixed := capabilities[id].Language; fixed != "" {
				local.Language = fixed
			}
			if index > 0 && local.remaining.Load() <= 0 {
				break
			}
		}
		batch, err := safeSearch(ctx, local, e, v.Text)
		raw += len(batch)
		for _, h := range batch {
			// A page's text often contains unrelated sidebar queries or
			// recommended releases. Only title/file evidence qualifies an
			// origin for a short single-term or numbered release search.
			match := h
			if id == "origin" && (len(strings.Fields(p.Keywords)) == 1 || numberedName.MatchString(p.Keywords)) {
				match.Content = ""
			}
			if !eligible(p, v.Text, match) {
				continue
			}
			if h.Reference {
				if id == "japan" || id == "releases" {
					refs = append(refs, Reference{h.Title, h.PageURL, h.Rights, index})
				}
				continue
			}
			links := make([]ingest.CandidateLink, 0, len(h.Links))
			for _, l := range h.Links {
				parsed, er := linkid.Parse(l.URI)
				if er != nil && id == "origin" && l.VerifiedAttachment {
					if att, ok := linkid.AttachmentIdentity(l.URI); ok {
						parsed, er = att, nil
					}
				}
				if er != nil || p.Platform != "" && parsed.Provider != p.Platform {
					continue
				}
				file := linkid.FileName(parsed)
				// Never borrow missing qualifiers from a listing with multiple
				// release targets. A single unqualified download may use its own title.
				asset := file
				if !osName.MatchString(file) {
					lower := strings.ToLower(file)
					switch {
					case strings.HasSuffix(lower, ".exe"), strings.HasSuffix(lower, ".msi"):
						asset += " windows"
					case strings.HasSuffix(lower, ".dmg"):
						asset += " macos"
					case strings.HasSuffix(lower, ".apk"):
						asset += " android"
					}
				}
				if file == "" || (len(h.Links) == 1 && asset == file && !arch.MatchString(file) && !osName.MatchString(file) && !version.MatchString(file)) {
					asset = h.Title
				}
				if !fits(v.Text, asset) {
					continue
				}
				key := parsed.Provider + "|" + parsed.Identity
				if seen[key] {
					continue
				}
				seen[key] = true
				links = append(links, l)
			}
			if len(links) == 0 {
				continue
			}
			h.Links = links
			h.Variant = index
			if v.Language == p.Language {
				h.Variant = 0
			}
			hits = append(hits, h)
		}
		if err != nil {
			return hits, refs, raw, err
		}
	}
	return hits, refs, raw, nil
}
func (c *Client) quota(ctx context.Context, host string) error {
	if host == "bitsearch.eu" {
		if c.Pool == nil {
			return errors.New("not_configured")
		}
		// One shared budget for all users and workers on this installation.
		n := 200
		if strings.TrimSpace(os.Getenv("LR_BITSEARCH_API_KEY")) != "" {
			n = 1000
		}
		tag, e := c.Pool.Exec(ctx, `INSERT INTO discovery_quota(bucket,family,used) VALUES(date_trunc('day',now()),'bitsearch',1)
 ON CONFLICT(bucket,family) DO UPDATE SET used=discovery_quota.used+1 WHERE discovery_quota.used<$1`, n)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return errors.New("rate_limited")
		}
		return nil
	}
	if c.Pool == nil || host != "api.github.com" {
		return nil
	}
	// Reserve interactive slots even on anonymous installations.
	limit := 48
	if c.Background {
		limit = 16
	}
	tag, err := c.Pool.Exec(ctx, `INSERT INTO discovery_quota(bucket,family,used) VALUES(date_trunc('hour',now()),'github-public',1)
 ON CONFLICT(bucket,family) DO UPDATE SET used=discovery_quota.used+1 WHERE discovery_quota.used<$1`, limit)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("rate_limited")
	}
	return nil
}

func (c *Client) ReserveRelease(ctx context.Context) error {
	copy := *c
	copy.Background = true
	return copy.quota(ctx, "api.github.com")
}

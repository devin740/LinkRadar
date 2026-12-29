package crawler

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/jackc/pgx/v5"
)

// RegisterSeeds runs in the same transaction as the seed editor. A pending
// record is visible in the admin library, never published before verification.
// Admission is bounded by the managed list, not the much larger discovery queue.
func RegisterSeeds(ctx context.Context, tx pgx.Tx, added []string, cfg, dir Config) error {
	if len(added) == 0 {
		return nil
	}
	var hosts, homes, urls []string
	var directory, resource []bool
	rc, dc := Crawler{exclude: ExcludedHosts(cfg.ExcludeHosts)}, Crawler{exclude: ExcludedHosts(dir.ExcludeHosts)}
	for _, raw := range added {
		u, err := url.Parse(raw)
		if err != nil || !Crawlable(u) || u.User != nil || u.Port() != "" || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		h := HostKey(u)
		hosts = append(hosts, h)
		homes = append(homes, HomeURL(u))
		urls = append(urls, raw)
		resource = append(resource, !rc.excluded(h) && !rc.excluded(u.Hostname()))
		directory = append(directory, !dc.excluded(h) && !dc.excluded(u.Hostname()))
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sites(host,url,discovered_from)
 SELECT h,home,'seed' FROM unnest($1::text[],$2::text[]) t(h,home)
 ON CONFLICT(host) DO NOTHING`, hosts, homes); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO directory_frontier(host,url,origin,priority)
 SELECT DISTINCT ON (h) h,home,'directory-custom',4 FROM unnest($1::text[],$2::text[],$3::boolean[]) t(h,home,ok)
 JOIN sites s ON s.host=h WHERE ok AND s.status NOT IN ('blocked','hidden')
 ON CONFLICT(host) DO UPDATE SET depth=0,priority=4,next_at=now(),url=excluded.url
 WHERE directory_frontier.priority<4`, hosts, homes, directory); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO crawl_frontier(url,host,site_id,depth,priority,is_home)
 SELECT u,h,s.id,0,110,u=home FROM unnest($1::text[],$2::text[],$3::text[],$4::boolean[]) t(h,home,u,ok)
 JOIN sites s ON s.host=h WHERE ok AND s.status NOT IN ('blocked','hidden')
 ON CONFLICT(url) DO UPDATE SET depth=0,priority=110,automatic=false,state='queued',next_at=now(),
 site_id=excluded.site_id,is_home=excluded.is_home,validator_profile='',etag='',last_modified=''
 WHERE crawl_frontier.state<>'running'`, hosts, homes, urls, resource)
	return err
}

// Tracking must never turn a successful fetch into a failed job. IDs isolate
// concurrent probes of one host. Old leases expire even after a worker crash.
func (c *Crawler) trackSite(ctx context.Context, engine, raw string) func() {
	u, err := url.Parse(raw)
	if err != nil || c.Pool == nil || u.Hostname() == "" {
		return func() {}
	}
	var id int64
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if c.Pool.QueryRow(short, `INSERT INTO site_activity(host,engine) VALUES ($1,$2) RETURNING id`, strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), engine).Scan(&id) != nil {
		return func() {}
	}
	return func() {
		end, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		_, _ = c.Pool.Exec(end, `DELETE FROM site_activity WHERE id=$1 OR started_at<now()-interval '5 minutes'`, id)
	}
}

func dynamicListing(body []byte) bool {
	if !bytes.Contains(body, []byte("<script")) || bytes.Count(body, []byte("<a ")) > 20 {
		return false
	}
	return (bytes.Contains(body, []byte("fetch(")) || bytes.Contains(body, []byte("XMLHttpRequest"))) &&
		(bytes.Contains(body, []byte("innerHTML")) || bytes.Contains(body, []byte("appendChild(")) || bytes.Contains(body, []byte("insertAdjacentHTML")))
}

func pageIndexPolicy(doc *goquery.Document, h http.Header) string {
	policy := strings.ToLower(strings.Join(h.Values("X-Robots-Tag"), ","))
	doc.Find("meta[name]").Each(func(_ int, m *goquery.Selection) {
		name := strings.ToLower(m.AttrOr("name", ""))
		if name == "robots" || name == "linkradar" {
			policy += " " + strings.ToLower(m.AttrOr("content", ""))
		}
	})
	return policy
}

func noIndex(policy string) bool {
	return strings.Contains(policy, "noindex") || strings.Contains(policy, "none")
}

package crawler

import (
	"context"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

type pageTarget struct {
	url             string
	depth, priority int
}

var nextPath = regexp.MustCompile("(?i)(?:/page/|/index[_-])([0-9]{1,5})(?:/|[.]html?)?$")
var listNoise = regexp.MustCompile("(?i)^/(?:bookmark|wp-content|author|users?|profile|favorites?|cdn-cgi|member|comments?|out|go|redirect|share|download/count)(?:[./]|$)|[?&](?:developers|publishers|order_by|sort_by|share_url|reply|redirect_uri)=")

func pageNumber(u *url.URL) int {
	q := u.Query()
	for _, k := range []string{"page", "p", "paged", "pg", "pageNo"} {
		if n, err := strconv.Atoi(q.Get(k)); err == nil && n > 0 {
			return n
		}
	}
	if m := nextPath.FindStringSubmatch(u.Path); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 1
}

func scorePage(it item, u *url.URL, a *goquery.Selection, prio func(int) int) pageTarget {
	t := pageTarget{url: u.String(), depth: it.Depth + 1}
	if listNoise.MatchString(u.RequestURI()) {
		return t
	}
	label := strings.TrimSpace(a.Text())
	if label == "" {
		label = strings.TrimSpace(a.AttrOr("aria-label", a.AttrOr("title", "")))
	}
	if n := pageNumber(u); n > 1 && n <= 1000 {
		from, err := url.Parse(it.URL)
		explicit := strings.Contains(a.AttrOr("rel", ""), "next") || nextLabel.MatchString(strings.Trim(label, " ‹›«»<>←→"))
		if err == nil && n == pageNumber(from)+1 && (explicit || nextPath.MatchString(u.Path) || u.Path == from.Path && u.Query().Get("p") == "") {
			// A sequential next page is a sibling, leaving depth for its
			// detail links. The site budget and the page ceiling still apply.
			t.depth = max(1, it.Depth)
			t.priority = prio(t.depth) + 6
			return t
		}
	}
	t.priority = prio(t.depth) + linkRelevance(u, a)
	return t
}

func linkRelevance(u *url.URL, a *goquery.Selection) int {
	score := 0
	low := strings.ToLower(u.Path)
	for _, word := range resourceURLHints {
		if strings.Contains(low, word) {
			score += 5
			break
		}
	}
	if downloadTarget(u, a) {
		score += 9
	}
	if a.Closest("article,main,h2,h3,.entry-title,.post-title").Length() > 0 {
		score += 4
	}
	if a.Closest("nav,header,footer,aside").Length() > 0 {
		score -= 6
	}
	return score
}

func (c *Crawler) queueTargets(ctx context.Context, it item, targets []pageTarget, room int, st *runStats) int {
	if room <= 0 || len(targets) == 0 {
		return 0
	}
	sort.SliceStable(targets, func(i, j int) bool { return targets[i].priority > targets[j].priority })
	var urls []string
	var depths, priority []int32
	for _, t := range targets {
		// Filter known denials before LIMIT. A policy only applies to
		// its exact origin. Recheck it at fetch time as usual.
		u, err := url.Parse(t.url)
		if err != nil {
			continue
		}
		c.mu.Lock()
		rules := c.robots[u.Scheme+"://"+u.Host]
		c.mu.Unlock()
		if !rules.Allowed(u.RequestURI()) {
			continue
		}
		urls = append(urls, t.url)
		depths = append(depths, int32(t.depth))
		priority = append(priority, int32(t.priority))
	}
	if len(urls) == 0 {
		return 0
	}
	// Exclude already-admitted URLs before taking the remaining slots.
	var added int
	err := c.Pool.QueryRow(ctx, `WITH ins AS (
        INSERT INTO crawl_frontier (url,host,site_id,depth,priority,automatic)
        SELECT u,$2,$3,d,p,$7 FROM unnest($1::text[],$4::int[],$5::int[]) WITH ORDINALITY AS t(u,d,p,ord)
        WHERE NOT EXISTS (SELECT 1 FROM crawl_frontier f WHERE f.url=u)
        ORDER BY ord LIMIT $6 ON CONFLICT DO NOTHING RETURNING 1)
        UPDATE sites SET pages_queued=pages_queued+(SELECT count(*) FROM ins)
        WHERE id=$3 RETURNING (SELECT count(*) FROM ins)`, urls, it.Host, it.SiteID, depths, priority, room, c.isAutomatic(it.Host)).Scan(&added)
	if err != nil {
		return 0
	}
	st.newPages.Add(int64(added))
	c.queueSize.Add(int64(added))
	return added
}

var repoPath = regexp.MustCompile("^/([a-zA-Z0-9][a-zA-Z0-9-]{0,38})/([a-zA-Z0-9_.-]{1,100})(?:/|$)")

func repoName(u *url.URL) string {
	if u.Hostname() != "github.com" && u.Hostname() != "www.github.com" {
		return ""
	}
	m := repoPath.FindStringSubmatch(strings.ToLower(u.Path))
	if m == nil {
		return ""
	}
	switch m[1] {
	case "orgs", "users", "topics", "features", "settings", "marketplace", "collections", "sponsors", "apps", "search", "login", "join", "about", "site", "contact", "enterprises", "organizations", "codespaces", "explore", "trending", "events", "notifications", "security":
		return ""
	}
	repo := strings.TrimSuffix(m[2], ".git")
	if strings.Trim(repo, ".") == "" {
		return ""
	}
	return m[1] + "/" + repo
}

func (c *Crawler) queueRepos(ctx context.Context, host string, repos []string) error {
	if c.Cfg.NoRepoLinks || len(repos) == 0 {
		return nil
	}
	_, err := c.Pool.Exec(ctx, `INSERT INTO repo_discoveries(full_name,discovered_from)
        SELECT DISTINCT name,$2 FROM unnest($1::text[]) AS t(name)
        WHERE EXISTS (SELECT 1 FROM sources WHERE id='github' AND enabled AND NOT config @> '{"no_web_repos":true}')
        AND NOT EXISTS (SELECT 1 FROM repos WHERE lower(full_name)=name)
        AND NOT EXISTS (SELECT 1 FROM repo_discoveries d WHERE d.full_name=name)
        ORDER BY name LIMIT (SELECT greatest(0,50000-count(*)) FROM repo_discoveries) ON CONFLICT DO NOTHING`, repos, host)
	return err
}

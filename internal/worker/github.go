package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/codecat"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// githubAdapter collects public repositories through the GitHub search API. GitHub returns at
// most 1000 results per query, so a query that matches more is split into narrower star
// ranges (and, for a single star count, creation-date ranges) until every window fits; the
// windows are walked over several runs with the queue kept in the source cursor. A full pass
// refreshes star counts; new and recently pushed repositories are revisited every pass.
type githubAdapter struct{ rt *Runtime }

type ghCursor struct {
	ReconciledDay string   `json:"reconciled_day,omitempty"`
	OldestNext    bool     `json:"oldest_next,omitempty"`
	Queue         []string `json:"queue"`
	Query         string   `json:"query"`
	Page          int      `json:"page"`
	Cycle         int      `json:"cycle"`
	RefreshDay    string   `json:"refresh_day,omitempty"`
	RefreshPage   int      `json:"refresh_page,omitempty"`
}

type ghRepo struct {
	Private     bool      `json:"private"`
	ID          int64     `json:"id"`
	FullName    string    `json:"full_name"`
	Description string    `json:"description"`
	Homepage    string    `json:"homepage"`
	Language    string    `json:"language"`
	Topics      []string  `json:"topics"`
	Stars       int       `json:"stargazers_count"`
	Forks       int       `json:"forks_count"`
	OpenIssues  int       `json:"open_issues_count"`
	Archived    bool      `json:"archived"`
	Fork        bool      `json:"fork"`
	CreatedAt   time.Time `json:"created_at"`
	PushedAt    time.Time `json:"pushed_at"`
	License     *struct {
		SPDX string `json:"spdx_id"`
	} `json:"license"`
}

func (a *githubAdapter) Capabilities() []string { return []string{"incremental"} }

// Reserve twelve searches a day within the existing request budget. A wide
// star window can take days to walk. Keep that cursor intact while refreshing
// the top 1,000 projects and 200 recent projects for the charts.
func (c *ghCursor) dailyQuery(now time.Time) (string, int) {
	day := now.UTC().Format("2006-01-02")
	if c.RefreshDay != day {
		c.RefreshDay = day
		c.RefreshPage = 0
	}
	if c.RefreshPage < 0 || c.RefreshPage >= 12 {
		return "", 0
	}
	if c.RefreshPage < 10 {
		return "stars:>=100 fork:false", c.RefreshPage + 1
	}
	return "created:>=" + now.UTC().AddDate(0, 0, -90).Format("2006-01-02") + " archived:false fork:false stars:>=5", c.RefreshPage - 9
}

func githubPageDelay(resp *fetch.Response, now time.Time) time.Duration {
	remaining, err := strconv.Atoi(resp.Header.Get("X-RateLimit-Remaining"))
	if err != nil || remaining < 0 || remaining > 1000 {
		return 0
	}
	reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil || reset < now.Unix() || reset > now.Unix()+90 {
		return 0
	}
	window := time.Unix(reset, 0).Sub(now) + 2*time.Second
	return window / time.Duration(remaining+1)
}

func ghInitialQueue() []string {
	week := time.Now().UTC().AddDate(0, 0, -7).Format("2006-01-02")
	day := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	q := []string{
		"created:" + week + ".." + time.Now().UTC().Format("2006-01-02") + " stars:5..1000000", // new projects
		"pushed:>=" + day + " stars:200..1000000",                                              // active projects
		"stars:20000..1000000",
	}
	for _, w := range [][2]int{{10000, 19999}, {5000, 9999}, {3000, 4999}, {2000, 2999}, {1000, 1999}, {700, 999}, {500, 699},
		{300, 499}, {200, 299}, {150, 199}, {100, 149}, {70, 99}, {50, 69}} {
		q = append(q, fmt.Sprintf("stars:%d..%d", w[0], w[1]))
	}
	return q
}

var (
	reStars   = regexp.MustCompile(`stars:(\d+)\.\.(\d+)`)
	reCreated = regexp.MustCompile(`created:(\d{4}-\d{2}-\d{2})\.\.(\d{4}-\d{2}-\d{2})`)
)

// splitQuery narrows a query that matches more than 1000 repositories.
func splitQuery(q string) []string {
	if m := reStars.FindStringSubmatch(q); m != nil {
		lo, _ := strconv.Atoi(m[1])
		hi, _ := strconv.Atoi(m[2])
		if lo < hi {
			mid := lo + (hi-lo)/2
			return []string{strings.Replace(q, m[0], fmt.Sprintf("stars:%d..%d", mid+1, hi), 1), strings.Replace(q, m[0], fmt.Sprintf("stars:%d..%d", lo, mid), 1)}
		}
	}
	if m := reCreated.FindStringSubmatch(q); m != nil {
		from, e1 := time.Parse("2006-01-02", m[1])
		to, e2 := time.Parse("2006-01-02", m[2])
		if e1 == nil && e2 == nil && to.After(from) {
			mid := from.Add(to.Sub(from) / 2).Truncate(24 * time.Hour)
			return []string{strings.Replace(q, m[0], "created:"+from.Format("2006-01-02")+".."+mid.Format("2006-01-02"), 1),
				strings.Replace(q, m[0], "created:"+mid.AddDate(0, 0, 1).Format("2006-01-02")+".."+to.Format("2006-01-02"), 1)}
		}
		return nil
	}
	if strings.Contains(q, "stars:") && !strings.Contains(q, "created:") && reStars.MatchString(q) {
		return []string{q + " created:2008-01-01.." + time.Now().UTC().Format("2006-01-02")}
	}
	return nil
}

func (a *githubAdapter) Discover(ctx context.Context, env *sources.Env, mode string, raw json.RawMessage) (*sources.Result, error) {
	var cfg struct {
		Token     string `json:"token"`
		NoWeb     bool   `json:"no_web_repos"`
		NoRelease bool   `json:"no_release"`
		Budget    int    `json:"request_budget"`
	}
	_ = json.Unmarshal(env.Source.Config, &cfg)
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		token = os.Getenv("GITHUB_TOKEN")
	}
	interval := 7500 * time.Millisecond // unauthenticated search: 10 requests per minute
	budget := 25
	if token != "" {
		interval, budget = 2100*time.Millisecond, 80 // 30 per minute with a token
	}

	var cur ghCursor
	_ = json.Unmarshal(raw, &cur)
	res := &sources.Result{}
	hdr := map[string][]string{"Accept": {"application/vnd.github+json"}, "X-GitHub-Api-Version": {"2022-11-28"}}
	if token != "" {
		hdr["Authorization"] = []string{"Bearer " + token}
	}
	opts := fetch.Options{Timeout: 30 * time.Second, RequestInterval: interval, MaxWait: 2 * time.Minute, MaxBytes: 16 << 20, Header: hdr, AllowedHosts: []string{"api.github.com"}}
	opts.NoRedirect = true
	reclassified := a.reclassify(ctx)
	if cfg.Budget > 0 {
		budget = min(budget, max(8, cfg.Budget))
	}
	var saved, created, requests int
	var err error
	if !cfg.NoWeb && mode != "backfill" {
		limit := budget / 8
		if token == "" {
			limit = 1
		}
		saved, created, requests, err = a.discovered(ctx, opts, limit, &cur, &res.Stats)
		if res.Stats.SiteProjects > 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("自主爬虫关联网站经核验新增项目 %d 个", res.Stats.SiteProjects))
		}
	}
	res.Stats.DetailErrors = requests - saved
	defer func() { res.Stats.Requests = requests; res.Stats.Candidates = saved; res.Stats.NewItems = created }()
	// Repo checks and releases share the core quota. A single forbidden
	// repository or an exhausted core bucket must not cancel search.
	corePaused := false
	deferCore := func(e error) bool {
		switch fetch.KindOf(e) {
		case fetch.KindRateLimited, fetch.KindThrottled:
			corePaused = true
			res.Notes = append(res.Notes, "GitHub 仓库详情限流，暂缓核验和发行包更新")
		case fetch.KindRestricted:
			res.Notes = append(res.Notes, "GitHub 仓库详情访问受限，已跳过该项")
		default:
			return false
		}
		res.Partial = true
		return true
	}
	if err != nil && !deferCore(err) {
		return res, err
	}
	res.Notes = append(res.Notes, fmt.Sprintf("网页发现的公开仓库已核验 %d 个", saved))

	if !corePaused && !cfg.NoRelease && requests < budget && mode != "backfill" {
		n, relErr := a.trackRelease(ctx, opts)
		requests += n
		if relErr != nil && !deferCore(relErr) {
			res.Notes = append(res.Notes, "公开发布记录暂不可用，已跳过")
			_, _ = a.rt.Pool.Exec(ctx, `UPDATE sources SET cooldown_until=greatest(cooldown_until,now()+interval '30 minutes') WHERE id='search-releases'`)
		}
	}
	if !corePaused && !cfg.NoRelease && mode != "backfill" && requests < budget {
		storeBudget := 1
		if token != "" {
			storeBudget = 16
		}
		n, err := a.refreshStore(ctx, opts, min((budget-requests)/2, storeBudget))
		requests += n
		if err != nil && !deferCore(err) {
			res.Notes = append(res.Notes, "商店发行包暂不可用，保留上次结果")
		}
	}
	save := func() { res.Cursor, _ = json.Marshal(cur) }
	for requests < budget && ctx.Err() == nil {
		query, pageNo := cur.dailyQuery(time.Now())
		daily := query != ""
		if !daily && cur.Query == "" {
			if len(cur.Queue) == 0 {
				cur.Queue = ghInitialQueue()
				cur.Cycle++
			}
			cur.Query, cur.Queue, cur.Page = cur.Queue[0], cur.Queue[1:], 1
		}
		if !daily {
			query, pageNo = cur.Query, cur.Page
		}
		params := url.Values{"q": {query + " is:public"}, "sort": {"stars"}, "order": {"desc"}, "per_page": {"100"}, "page": {strconv.Itoa(pageNo)}}
		requests++
		resp, err := a.rt.Fetch.Do(ctx, "https://api.github.com/search/repositories?"+params.Encode(),
			opts)
		if err != nil {
			res.Stats.DetailErrors++
			save()
			var fe *fetch.Error
			if errors.As(err, &fe) && fe.Kind == fetch.KindRateLimited {
				if saved == 0 {
					return res, err
				}
				res.Notes = append(res.Notes, fmt.Sprintf("GitHub 搜索限流，保留当前页，至少等待 %s", fe.RetryAfter.Round(time.Second)))
				res.Partial = true
				return res, nil
			}
			if errors.As(err, &fe) && fe.Status == 422 { // invalid window: drop it
				if daily {
					cur.RefreshPage++
				} else {
					cur.Query = ""
				}
				save()
				continue
			}
			return res, err
		}
		var page struct {
			Total int      `json:"total_count"`
			Items []ghRepo `json:"items"`
		}
		if err := json.Unmarshal(resp.Body, &page); err != nil {
			save()
			return res, fmt.Errorf("github: %w", err)
		}
		if !daily && cur.Page == 1 && page.Total > 1000 {
			if parts := splitQuery(cur.Query); len(parts) > 0 {
				cur.Queue = append(parts, cur.Queue...)
				cur.Query = ""
				// the first page is still useful (top of the window)
			}
		}
		n, c, err := a.store(ctx, page.Items)
		if err != nil {
			save()
			return res, err
		}
		saved += n
		created += c
		if daily {
			cur.RefreshPage++
		} else if cur.Query != "" {
			if len(page.Items) < 100 || cur.Page >= 10 {
				cur.Query = ""
			} else {
				cur.Page++
			}
		}
		save()
		if requests < budget {
			// Other clients may share this egress IP. Pace the remaining
			// pages from the actual search window, including its last slot.
			if wait := githubPageDelay(resp, time.Now()); wait > 0 {
				sleep(ctx, wait)
			}
		}
	}
	res.Notes = append(res.Notes, fmt.Sprintf("请求 %d 次，更新项目 %d 个（新增 %d），重新分类 %d，第 %d 轮，剩余窗口 %d", requests, saved, created, reclassified, cur.Cycle, len(cur.Queue)))
	if saved == 0 {
		res.ZeroReason = sources.ZeroNoUpdates
	}
	return res, nil
}

func repoTSV(r ghRepo) (title, body []string) {
	title = textsearch.DocTokens(strings.ReplaceAll(r.FullName, "/", " ") + " " + strings.Join(r.Topics, " "))
	body = textsearch.DocTokens(r.Description + " " + r.Language)
	if title == nil {
		title = []string{}
	}
	if body == nil {
		body = []string{}
	}
	return
}

type projectLead struct {
	Name string
	Site bool
}

// Share the existing verification allowance with recently discovered sites.
// At one anonymous request per round, alternate using the persisted cursor.
// A missing or paused crawler, empty recent queue or retry delay must never
// cost a slot in the ordinary FIFO. No extra API requests are made.
func (a *githubAdapter) projectLeads(ctx context.Context, limit int, oldestNext bool) ([]projectLead, error) {
	recent := limit / 2
	if limit == 1 && !oldestNext {
		recent = 1
	}
	rows, err := a.rt.Pool.Query(ctx, `WITH fresh AS MATERIALIZED (
	 SELECT r.full_name, r.next_at FROM repo_discoveries r
	 JOIN directory_frontier d ON d.host=r.discovered_from
	 WHERE r.next_at<=now() AND r.attempts=0 AND r.discovered_at>=now()-interval '24 hours'
	   AND (d.resource_lead OR d.probed_at IS NOT NULL)
	   AND EXISTS (SELECT FROM sources w JOIN sources dir ON dir.id='directory' AND dir.enabled
	    WHERE w.id='webcrawl' AND w.enabled AND w.config @> '{"auto_crawl":true}'
	    AND NOT w.config @> '{"no_extract":true}' AND NOT dir.config @> '{"no_cross":true}')
	   AND NOT EXISTS (SELECT FROM repos p WHERE lower(p.full_name)=r.full_name)
	 ORDER BY d.resource_lead DESC, r.next_at,r.full_name LIMIT $2
	), fifo AS (
	 SELECT r.full_name,r.next_at,r.discovered_from FROM repo_discoveries r
	 WHERE next_at<=now() AND NOT EXISTS (SELECT FROM fresh f WHERE f.full_name=r.full_name)
	 ORDER BY r.next_at,r.full_name LIMIT $1
	)
	SELECT full_name,site FROM (
	 SELECT full_name,true AS site,0 AS lane,next_at FROM fresh
	 UNION ALL
	 SELECT q.full_name,coalesce(d.resource_lead OR d.probed_at IS NOT NULL,false),1,q.next_at
	 FROM fifo q LEFT JOIN directory_frontier d ON d.host=q.discovered_from
	) candidates ORDER BY lane,next_at,full_name LIMIT $1`, limit, recent)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectLead])
}

// Use a bounded fraction of the GitHub budget to verify repository links
// found on web pages, including public projects below the star thresholds.
func (a *githubAdapter) discovered(ctx context.Context, opts fetch.Options, limit int, cur *ghCursor, stats *sources.Stats) (saved, created, requests int, err error) {
	// Reconcile historic entries and a page queued concurrently with a search.
	// Only a first insert after the lead resolves it. Keep intentional retries,
	// delayed name conflicts (including ones with web provenance) and backoff.
	day := time.Now().UTC().Format("2006-01-02")
	if cur.ReconciledDay != day {
		_, err = a.rt.Pool.Exec(ctx, `DELETE FROM repo_discoveries d
		  WHERE d.attempts=0 AND d.next_at=d.discovered_at AND d.discovered_from<>'github-name-conflict'
		  AND EXISTS (SELECT FROM repos r WHERE lower(r.full_name)=d.full_name AND r.first_seen_at>=d.discovered_at)`)
		if err != nil {
			return 0, 0, 0, err
		}
		cur.ReconciledDay = day
	}
	leads, err := a.projectLeads(ctx, limit, cur.OldestNext)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, lead := range leads {
		name := lead.Name
		if !repoName.MatchString(name) || strings.Contains(name, "/..") || strings.HasSuffix(name, "/.") {
			continue
		}
		if len(opts.Header["Authorization"]) == 0 {
			// Reserve from the same anonymous allowance as release checks.
			if a.rt.Search == nil || a.rt.Search.ReserveRelease(ctx) != nil {
				break
			}
		}
		if limit == 1 {
			cur.OldestNext = !cur.OldestNext
		}
		owner, repo, _ := strings.Cut(name, "/")
		requests++
		resp, e := a.rt.Fetch.Do(ctx, "https://api.github.com/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo), opts)
		var r ghRepo
		if e == nil {
			e = json.Unmarshal(resp.Body, &r)
		}
		if e != nil || !r.webCandidate(name) {
			// A throttled request says nothing about this repository.
			if fetch.KindOf(e) == fetch.KindRateLimited || fetch.KindOf(e) == fetch.KindThrottled {
				err = e
				return
			}
			// Defer missing/private names.
			_, err = a.rt.Pool.Exec(ctx, `UPDATE repo_discoveries SET attempts=attempts+1,
                next_at=now()+CASE WHEN $2 THEN interval '30 days' ELSE interval '6 hours' END WHERE full_name=$1`, name, r.Private || fetch.KindOf(e) == fetch.KindNotFound)
			if err != nil {
				return
			}
			if fetch.KindOf(e) == fetch.KindRestricted {
				err = e
				return
			}
			continue
		}
		n, c, e := a.store(ctx, []ghRepo{r})
		if e != nil {
			return saved, created, requests, e
		}
		saved += n
		created += c
		if lead.Site {
			stats.SiteProjects += c
		}
		// store deferred this name. Do not delete its pending verification.
		if n == 0 && strings.ToLower(r.FullName) == name {
			continue
		}
		_, err = a.rt.Pool.Exec(ctx, "DELETE FROM repo_discoveries WHERE full_name=$1", name)
		if err != nil {
			return
		}
	}
	return
}

// store upserts repositories with their classification and today's star count.
func (a *githubAdapter) store(ctx context.Context, items []ghRepo) (saved, created int, err error) {
	if len(items) == 0 {
		return 0, 0, nil
	}
	err = pgx.BeginFunc(ctx, a.rt.Pool, func(tx pgx.Tx) error {
		ids := make([]int64, 0, len(items))
		var resolved []string
		for _, r := range items {
			if !r.indexable() {
				continue
			}
			cr := codecat.Classify(codecat.Repo{Name: r.FullName, Description: r.Description, Language: r.Language, Topics: r.Topics})
			var path []string
			for _, c := range codecat.Path(cr.Slug) {
				path = append(path, c.Slug)
			}
			if path == nil {
				path = []string{}
			}
			lic := ""
			if r.License != nil && r.License.SPDX != "NOASSERTION" {
				lic = r.License.SPDX
			}
			if r.Topics == nil {
				r.Topics = []string{}
			}
			tt, bt := repoTSV(r)
			var inserted bool
			// A transfer or rename can leave an old ID holding a now reused
			// name. Never merge identities or move star history by name.
			err := tx.QueryRow(ctx, `INSERT INTO repos (id, full_name, description, homepage, language, topics, license, stars, forks, open_issues,
					archived, is_fork, gh_created_at, pushed_at, category, cat_path, cat_score, cat_version, search_tsv)
				SELECT $1::bigint,$2::text,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,
					setweight(array_to_tsvector($19::text[]),'A') || setweight(array_to_tsvector($20::text[]),'B')
				WHERE NOT EXISTS (SELECT FROM repos WHERE full_name=$2 AND id<>$1)
				ON CONFLICT (id) DO UPDATE SET full_name=EXCLUDED.full_name, description=EXCLUDED.description, homepage=EXCLUDED.homepage,
					language=EXCLUDED.language, topics=EXCLUDED.topics, license=EXCLUDED.license, stars=EXCLUDED.stars, forks=EXCLUDED.forks,
					open_issues=EXCLUDED.open_issues, archived=EXCLUDED.archived, is_fork=EXCLUDED.is_fork, pushed_at=EXCLUDED.pushed_at,
					category=EXCLUDED.category, cat_path=EXCLUDED.cat_path, cat_score=EXCLUDED.cat_score, cat_version=EXCLUDED.cat_version,
					search_tsv=EXCLUDED.search_tsv, synced_at=now()
				RETURNING (xmax = 0)`,
				r.ID, r.FullName, truncateRunes(r.Description, 1000), truncateRunes(r.Homepage, 300), r.Language, r.Topics, lic, r.Stars, r.Forks, r.OpenIssues,
				r.Archived, r.Fork, r.CreatedAt, r.PushedAt, cr.Slug, path, cr.Score, codecat.Version, tt, bt).Scan(&inserted)
			if errors.Is(err, pgx.ErrNoRows) {
				// Verify again within the normal discovery budget. Keep
				// an existing web provenance and any longer backoff intact.
				if _, err := tx.Exec(ctx, `INSERT INTO repo_discoveries(full_name,discovered_from,next_at)
					VALUES ($1,'github-name-conflict',now()+interval '1 day')
					ON CONFLICT(full_name) DO UPDATE SET next_at=excluded.next_at
					WHERE repo_discoveries.next_at<=now()`, strings.ToLower(r.FullName)); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			if inserted {
				resolved = append(resolved, strings.ToLower(r.FullName))
				if !r.Fork {
					created++
				}
			}
			ids = append(ids, r.ID)
			if _, err := tx.Exec(ctx, `INSERT INTO repo_star_history (repo_id, day, stars) VALUES ($1, current_date, $2)
				ON CONFLICT (repo_id, day) DO UPDATE SET stars = EXCLUDED.stars`, r.ID, r.Stars); err != nil {
				return err
			}
		}
		// Search and website checks share the same queue. Retire ordinary
		// leads in this transaction so no slot is consumed for a known project.
		if len(resolved) > 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM repo_discoveries
				WHERE full_name=ANY($1::text[]) AND attempts=0 AND next_at=discovered_at
				AND discovered_from<>'github-name-conflict' AND discovered_at<=now()`, resolved); err != nil {
				return err
			}
		}
		saved = len(ids)
		_, err := tx.Exec(ctx, `UPDATE repos r SET stars_7d = r.stars - coalesce((SELECT h.stars FROM repo_star_history h
			WHERE h.repo_id = r.id AND h.day >= current_date - 7 ORDER BY h.day LIMIT 1), r.stars) WHERE r.id = ANY($1)`, ids)
		return err
	})
	if err != nil {
		return 0, 0, err
	}
	return saved, created, nil
}

// reclassify redoes classifications made by an older taxonomy version (bounded per run;
// one UPDATE per resulting category, so a whole pass over the catalogue takes a few runs).
func (a *githubAdapter) reclassify(ctx context.Context) int {
	rows, err := a.rt.Pool.Query(ctx, `SELECT id, full_name, description, language, topics FROM repos WHERE cat_version <> $1 LIMIT 20000`, codecat.Version)
	if err != nil {
		return 0
	}
	type group struct {
		ids   []int64
		score int
	}
	groups := map[string]*group{}
	n := 0
	for rows.Next() {
		var id int64
		var r codecat.Repo
		if rows.Scan(&id, &r.Name, &r.Description, &r.Language, &r.Topics) != nil {
			continue
		}
		cr := codecat.Classify(r)
		key := cr.Slug + "|" + strconv.Itoa(cr.Score)
		g := groups[key]
		if g == nil {
			g = &group{score: cr.Score}
			groups[key] = g
		}
		g.ids = append(g.ids, id)
		n++
	}
	rows.Close()
	for key, g := range groups {
		slug, _, _ := strings.Cut(key, "|")
		p := []string{}
		for _, c := range codecat.Path(slug) {
			p = append(p, c.Slug)
		}
		_, _ = a.rt.Pool.Exec(ctx, `UPDATE repos SET category=$2, cat_path=$3, cat_score=$4, cat_version=$5 WHERE id = ANY($1)`, g.ids, slug, p, g.score, codecat.Version)
	}
	return n
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// Only one changed/recent public repository per GitHub run. The same domain
// interval, credential and request budget as the repository collector apply.
func (a *githubAdapter) trackRelease(ctx context.Context, opts fetch.Options) (int, error) {
	var id int64
	var name string
	var pushed *time.Time
	err := a.rt.Pool.QueryRow(ctx, `SELECT r.id,r.full_name,r.pushed_at FROM repos r
 LEFT JOIN release_cursors c ON c.repo_id=r.id
 WHERE NOT r.is_fork AND NOT r.archived AND r.pushed_at>now()-interval '30 days'
 AND (c.repo_id IS NULL OR c.pushed_at IS DISTINCT FROM r.pushed_at OR c.checked_at<now()-interval '7 days')
 AND EXISTS(SELECT FROM sources WHERE id='search-releases' AND enabled AND (cooldown_until IS NULL OR cooldown_until<=now()))
 ORDER BY r.stars DESC,r.id LIMIT 1`).Scan(&id, &name, &pushed)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if !validRepoPath.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, "/.") {
		return 0, nil
	}
	opts.NoRedirect = true
	if len(opts.Header["Authorization"]) == 0 {
		if a.rt.Search == nil || a.rt.Search.ReserveRelease(ctx) != nil {
			return 0, nil
		}
	}
	resp, err := a.rt.Fetch.Do(ctx, "https://api.github.com/repos/"+name+"/releases?per_page=5", opts)
	if err != nil {
		return 1, err
	}
	releaseID, hits, err := netsearch.ReleaseAssets(name, resp.Body)
	if err != nil {
		return 1, err
	}
	return 1, a.rt.saveRelease(ctx, id, pushed, releaseID, hits)
}

var validRepoPath = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

func (rt *Runtime) saveRelease(ctx context.Context, id int64, pushed *time.Time, releaseID int64, hits []netsearch.Hit) error {
	var batch []ingest.ItemResult
	err := pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		for _, cand := range netsearch.Candidates("releases", hits) {
			result, err := rt.Pipeline.IngestTx(ctx, tx, cand)
			if err != nil {
				return err
			}
			batch = append(batch, result)
		}
		_, err := tx.Exec(ctx, `INSERT INTO release_cursors(repo_id,pushed_at,release_id) VALUES ($1,$2,$3)
 ON CONFLICT(repo_id) DO UPDATE SET pushed_at=excluded.pushed_at,release_id=excluded.release_id,checked_at=now()`, id, pushed, releaseID)
		return err
	})
	if err == nil {
		for _, r := range batch {
			rt.Pipeline.AfterCommit(ctx, r)
		}
	}
	return err
}

var repoName = regexp.MustCompile(`^[a-zA-Z0-9-]+/[a-zA-Z0-9._-]+$`)

// A public listing records the reported license, never infers permission to redistribute.
func (r ghRepo) webCandidate(name string) bool {
	return r.indexable() && !r.Fork && !r.Archived && strings.EqualFold(r.FullName, name)
}

func (r ghRepo) indexable() bool {
	return !r.Private && r.ID > 0 && repoName.MatchString(r.FullName) && !strings.Contains(r.FullName, "/..") && !strings.HasSuffix(r.FullName, "/.")
}

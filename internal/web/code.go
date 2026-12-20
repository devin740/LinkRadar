package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/codecat"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// RepoCard is one repository in the 代码 listing.
type RepoCard struct {
	ID                    int64
	FullName              string
	Description           string
	Language              string
	Topics                []string
	License               string
	Stars                 int
	Forks                 int
	Archived              bool
	Pushed                *time.Time
	FirstSeen             time.Time
	Category              string
	Path                  []codecat.Category
	Owner, Name, Homepage string
	OpenIssues            int
	Created               *time.Time
	Synced                time.Time
	Platforms             []string
	History               []starSample
	Line                  string
	Delta, Days           int
}

// CodeCat is a taxonomy node with the number of repositories under it.
type CodeCat struct {
	Slug, Name string
	Count      int
	Children   []CodeCat
}

// codeLevel returns the nonempty choices directly below the selected node.
func (s *Server) codeLevel(ctx context.Context, lang, parent string) []CodeCat {
	counts := s.codeCounts(ctx)
	var out []CodeCat
	for _, c := range codecat.Children(parent) {
		if n := counts[c.Slug]; n > 0 {
			out = append(out, CodeCat{Slug: c.Slug, Name: catName(c, lang), Count: n})
		}
	}
	return out
}

// Use one database snapshot for the directory counts, the rolling total
// and the 24 bins, oldest first. A busy first import must not show more
// new projects than the total number of projects in the catalogue.
type repoSnapshot struct {
	Counts map[string]int
	Total  int
	Hourly []int
}

func (s *Server) repoStats() repoSnapshot {
	return cached(s, "codecounts", 2*time.Minute, func(ctx context.Context) (repoSnapshot, error) {
		var stats repoSnapshot
		rows, err := s.Pool.Query(ctx, `
			SELECT p, -1, count(*) FROM repos, unnest(cat_path) p WHERE NOT is_fork GROUP BY p
			UNION ALL
			SELECT '', CASE WHEN first_seen_at > now()-interval '24 hours' AND first_seen_at <= now()
				THEN 23-floor(extract(epoch FROM (now()-first_seen_at))/3600)::int ELSE -1 END,
				count(*) FROM repos WHERE NOT is_fork GROUP BY 2`)
		if err != nil {
			return stats, err
		}
		defer rows.Close()
		stats.Counts = make(map[string]int)
		stats.Hourly = make([]int, 24)
		for rows.Next() {
			var slug string
			var hour, n int
			if err := rows.Scan(&slug, &hour, &n); err != nil {
				return stats, err
			}
			stats.Counts[slug] += n
			if hour >= 0 && hour < len(stats.Hourly) {
				stats.Hourly[hour] = n
				stats.Total += n
			}
		}
		return stats, rows.Err()
	})
}

func (s *Server) codeCounts(ctx context.Context) map[string]int {
	return s.repoStats().Counts
}

// codeTree is the taxonomy below parent with counts (two levels).
func (s *Server) codeTree(ctx context.Context, parent string, lang string) []CodeCat {
	counts := s.codeCounts(ctx)
	var out []CodeCat
	for _, c := range codecat.Children(parent) {
		n := CodeCat{Slug: c.Slug, Name: catName(c, lang), Count: counts[c.Slug]}
		for _, k := range codecat.Children(c.Slug) {
			if counts[k.Slug] > 0 {
				n.Children = append(n.Children, CodeCat{Slug: k.Slug, Name: catName(k, lang), Count: counts[k.Slug]})
			}
		}
		out = append(out, n)
	}
	return out
}

func catName(c codecat.Category, lang string) string {
	if strings.HasPrefix(lang, "zh") {
		return c.ZH
	}
	return c.EN
}

func (s *Server) codeLanguages(ctx context.Context, cat string) []Facet {
	return cached(s, "codelang:"+cat, 5*time.Minute, func(ctx context.Context) ([]Facet, error) {
		var out []Facet
		q := `SELECT language, count(*) FROM repos WHERE language <> '' AND NOT is_fork`
		args := []any{}
		if cat != "" {
			q += ` AND cat_path @> ARRAY[$1]::text[]`
			args = append(args, cat)
		}
		rows, err := s.Pool.Query(ctx, q+` GROUP BY language ORDER BY 2 DESC LIMIT 18`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var f Facet
			if rows.Scan(&f.Value, &f.Count) == nil {
				out = append(out, f)
			}
		}
		return out, nil
	})
}

type starSample struct {
	Day   time.Time
	Stars int
}
type platformTags struct {
	Key   string
	Terms []string
}

var platforms = []platformTags{
	{"Windows", []string{"windows", "win32", "winui", "windows-10", "windows-11", "windows-desktop"}},
	{"macOS", []string{"macos", "osx", "mac", "macos-app", "macosx"}},
	{"Linux", []string{"linux", "linux-desktop", "ubuntu", "debian", "linux-app"}},
	{"Android", []string{"android", "android-app", "android-library", "android-studio"}},
	{"iOS", []string{"ios", "iphone", "ios-app", "ipados", "ios-swift"}},
	{"HarmonyOS", []string{"harmonyos", "openharmony", "harmonyos-next"}},
	{"Web", []string{"web", "web-app", "webapp", "pwa", "web-application", "web-based"}},
	{"Extensions", []string{"browser-extension", "chrome-extension", "firefox-extension", "webextension", "edge-extension", "safari-extension"}},
}

func number(n int) string {
	s := fmt.Sprint(n)
	first := 0
	if n < 0 {
		first = 1
	}
	for i := len(s) - 3; i > first; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
func shortNum(n int) string {
	if n >= 1000000 {
		return fmt.Sprintf("%.1fm", float64(n)/1000000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}
func languageColor(language string) string {
	switch language {
	case "TypeScript":
		return "#3178c6"
	case "JavaScript":
		return "#e7bc14"
	case "Python":
		return "#3875aa"
	case "Rust":
		return "#d76d35"
	case "Go":
		return "#00adc7"
	case "Java":
		return "#b07219"
	case "C++":
		return "#e6548f"
	case "C":
		return "#627084"
	case "C#":
		return "#268149"
	case "Ruby":
		return "#be2735"
	case "HTML":
		return "#ee6641"
	case "CSS":
		return "#7150ba"
	case "Vue":
		return "#42b883"
	case "Swift":
		return "#f05138"
	case "Kotlin":
		return "#9774f8"
	case "Dart":
		return "#00a49c"
	case "Shell":
		return "#79b86c"
	}
	return "#8492a7"
}

const repoCols = `r.id,r.full_name,r.description,r.language,r.topics,r.license,r.stars,r.forks,r.archived,
r.pushed_at,r.first_seen_at,r.category,r.homepage,r.open_issues,r.gh_created_at,r.synced_at`

func scanRepo(row pgx.Row) (RepoCard, error) {
	var c RepoCard
	err := row.Scan(&c.ID, &c.FullName, &c.Description, &c.Language, &c.Topics, &c.License, &c.Stars, &c.Forks, &c.Archived, &c.Pushed, &c.FirstSeen, &c.Category, &c.Homepage, &c.OpenIssues, &c.Created, &c.Synced)
	if err != nil {
		return c, err
	}
	c.Path = codecat.Path(c.Category)
	c.Owner, c.Name, _ = strings.Cut(c.FullName, "/")
	if u, e := url.Parse(c.Homepage); e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		c.Homepage = ""
	}
	for _, p := range platforms {
		for _, term := range p.Terms {
			if slices.Contains(c.Topics, term) {
				c.Platforms = append(c.Platforms, p.Key)
				break
			}
		}
	}
	return c, nil
}
func (s *Server) repoRows(ctx context.Context, query string, args ...any) ([]RepoCard, error) {
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cards []RepoCard
	for rows.Next() {
		c, e := scanRepo(rows)
		if e != nil {
			return nil, e
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

// Use only observed daily snapshots. A single point cannot establish growth.
func (s *Server) history(ctx context.Context, cards []RepoCard, days int) error {
	if len(cards) == 0 {
		return nil
	}
	index := map[int64]int{}
	ids := make([]int64, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
		index[c.ID] = i
	}
	rows, err := s.Pool.Query(ctx, `SELECT repo_id,day,stars FROM repo_star_history WHERE repo_id=ANY($1::bigint[]) AND day BETWEEN current_date-$2::int AND current_date ORDER BY repo_id,day`, ids, days)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var pt starSample
		if err := rows.Scan(&id, &pt.Day, &pt.Stars); err != nil {
			return err
		}
		c := &cards[index[id]]
		c.History = append(c.History, pt)
	}
	for i := range cards {
		cards[i].summarize()
	}
	return rows.Err()
}
func (c *RepoCard) summarize() {
	h := c.History
	if len(h) < 2 {
		return
	}
	last := h[len(h)-1]
	c.Days = int(last.Day.Sub(h[0].Day).Hours() / 24)
	if c.Days <= 0 {
		return
	}
	c.Delta = last.Stars - h[0].Stars
	lo, hi := h[0].Stars, h[0].Stars
	for _, p := range h {
		lo = min(lo, p.Stars)
		hi = max(hi, p.Stars)
	}
	var line strings.Builder
	for _, p := range h {
		x := 100 * p.Day.Sub(h[0].Day).Hours() / (24 * float64(c.Days))
		y := 16.0
		if hi > lo {
			y = 29 - 26*float64(p.Stars-lo)/float64(hi-lo)
		}
		fmt.Fprintf(&line, "%.1f,%.1f ", x, y)
	}
	c.Line = line.String()
}

// Cache narrow ordered IDs, never full cards. The common unfiltered view
// hydrates just one page. Filtered views retain exactly the same ordering.
func (s *Server) rankedProjects(sortBy string) ([]int64, error) {
	ids := s.loadRanking(sortBy, true)
	if ids == nil {
		return nil, errors.New("project ranking unavailable")
	}
	return ids, nil
}

func (s *Server) loadRanking(sortBy string, wait bool) []int64 {
	return loadCached(s, "code-board:"+sortBy, time.Minute, wait, func(ctx context.Context) ([]int64, error) {
		q := `SELECT r.id FROM repos r WHERE NOT r.is_fork AND NOT r.archived
           AND r.gh_created_at>=current_date-90 ORDER BY r.stars DESC,r.id`
		if sortBy == "growth" {
			q = `SELECT r.id FROM (
                SELECT repo_id,sum(delta) gain FROM repo_star_steps
                WHERE prior_day>=current_date-7 AND day<=current_date
                GROUP BY repo_id HAVING sum(delta)>0
            ) g JOIN repos r ON r.id=g.repo_id WHERE NOT r.is_fork
            ORDER BY g.gain DESC,r.stars DESC,r.id`
		}
		rows, err := s.Pool.Query(ctx, q)
		if err != nil {
			return nil, err
		}
		return pgx.AppendRows([]int64{}, rows, pgx.RowTo[int64])
	})
}

func (s *Server) handleCode(w http.ResponseWriter, r *http.Request) {
	lang, _ := s.uiLanguage(r)
	v := r.URL.Query()
	cat, language, q, sortBy := v.Get("cat"), v.Get("lang"), strings.TrimSpace(v.Get("q")), v.Get("sort")
	if _, ok := codecat.Get(cat); !ok {
		cat = ""
	}
	if utf8.RuneCountInString(q) > 80 {
		q = string([]rune(q)[:80])
	}
	if r.URL.Path == "/code/rank" {
		if sortBy == "new" {
			v.Set("sort", "rising")
		}
		target := url.URL{Path: "/code", RawQuery: v.Encode()}
		http.Redirect(w, r, target.String(), http.StatusMovedPermanently)
		return
	}
	per := pageSize(r, 24)
	page := max(1, atoiDefault(v.Get("page"), 1))
	var args []any
	arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", len(args)) }
	filters := []string{"NOT r.is_fork"}
	if cat != "" {
		filters = append(filters, "r.cat_path @> ARRAY["+arg(cat)+"]::text[]")
	}
	if language != "" {
		filters = append(filters, "r.language="+arg(language))
	}
	var platform string
	for _, p := range platforms {
		if p.Key == v.Get("platform") {
			platform = p.Key
			filters = append(filters, "r.topics && "+arg(p.Terms)+"::text[]")
		}
	}
	topic := strings.TrimSpace(v.Get("topic"))
	if topic != "" {
		filters = append(filters, "r.topics @> ARRAY["+arg(topic)+"]::text[]")
	}
	if q != "" {
		name := q
		if u, e := url.Parse(q); e == nil && strings.EqualFold(u.Hostname(), "github.com") {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) >= 2 {
				name = strings.Join(parts[:2], "/")
			}
		}
		name = strings.TrimSuffix(strings.TrimSuffix(name, "/"), ".git")
		if strings.Contains(name, "/") {
			filters = append(filters, "lower(r.full_name)=lower("+arg(name)+")")
		} else if tq := textsearch.ParseQuery(q); !tq.Empty() {
			filters = append(filters, "r.search_tsv @@ "+arg(tq.TSQuery())+"::tsquery")
		} else {
			filters = append(filters, "false")
		}
	}
	order := "r.stars DESC,r.id"
	from := "repos r"
	var board []int64
	switch sortBy {
	case "growth", "rising":
		ranked, err := s.rankedProjects(sortBy)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if len(filters) == 1 {
			board = ranked
		} else {
			from = "repos r JOIN unnest(" + arg(ranked) + "::bigint[]) WITH ORDINALITY base(repo_id,pos) ON base.repo_id=r.id"
			order = "base.pos"
		}
	case "forks":
		order = "r.forks DESC,r.stars DESC,r.id"
	case "new":
		order = "r.gh_created_at DESC NULLS LAST,r.id"
	case "discovered":
		order = "r.first_seen_at DESC,r.id"
	case "pushed":
		order = "r.pushed_at DESC NULLS LAST,r.id"
	default:
		sortBy = ""
	}
	where := strings.Join(filters, " AND ")
	source := " FROM " + from + " WHERE " + where
	stats := s.repoStats()
	// Cold aggregates use their own shared refresh. The bounded page read
	// needs its own budget even when the first visitor warmed those caches.
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	total := 0
	if board != nil {
		total = len(board)
	} else if language == "" && q == "" && platform == "" && topic == "" && sortBy != "rising" && sortBy != "growth" {
		total = stats.Counts[cat]
	} else if err := s.Pool.QueryRow(ctx, "SELECT count(*)"+source, args...).Scan(&total); err != nil {
		s.fail(w, r, err)
		return
	}
	pages := (total + per - 1) / per
	page = min(page, max(1, pages))
	if q != "" && sortBy == "" {
		order = "(lower(split_part(r.full_name,'/',2))=lower(" + arg(q) + ")) DESC," + order
	}
	query := "SELECT " + repoCols + source + " ORDER BY " + order + fmt.Sprintf(" LIMIT %d OFFSET %d", per, (page-1)*per)
	if board != nil {
		start := (page - 1) * per
		ids := board[start:min(start+per, total)]
		query = "SELECT " + repoCols + " FROM unnest(" + arg(ids) + "::bigint[]) WITH ORDINALITY base(repo_id,pos) JOIN repos r ON r.id=base.repo_id WHERE " + where + " ORDER BY base.pos"
	}
	cards, err := s.repoRows(ctx, query, args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err = s.history(ctx, cards, 7); err != nil {
		s.fail(w, r, err)
		return
	}
	var path []CodeCat
	for _, c := range codecat.Path(cat) {
		path = append(path, CodeCat{Slug: c.Slug, Name: catName(c, lang)})
	}
	var groups, leaves []CodeCat
	if len(path) > 0 {
		groups = s.codeLevel(ctx, lang, path[0].Slug)
	}
	if len(path) > 1 {
		leaves = s.codeLevel(ctx, lang, path[1].Slug)
	}
	s.render(w, r, "code", "开源项目", map[string]any{
		"Cards": cards, "Total": total, "Page": page, "Pages": pages, "PerPage": per, "Cat": cat, "Path": path, "Lang": language, "Q": q, "Sort": sortBy,
		"Platform": platform, "Platforms": platforms, "Topic": topic, "All": stats.Counts[""], "Languages": s.codeLanguages(ctx, cat),
		"Activity": stats, "Areas": s.codeLevel(ctx, lang, ""), "Levels": [][]CodeCat{groups, leaves},
	})
	// Large catalogs need a scan for weekly gains. Start it while the visitor
	// browses the first page. A concurrent tab click shares this request.
	if stats.Counts[""] > 5000 && page == 1 && sortBy == "" && len(filters) == 1 {
		s.loadRanking("growth", false)
	}
}

func (s *Server) handleRepo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("owner") + "/" + r.PathValue("repo")
	repo, err := scanRepo(s.Pool.QueryRow(ctx, "SELECT "+repoCols+" FROM repos r WHERE lower(full_name)=lower($1) AND NOT is_fork", id))
	if errors.Is(err, pgx.ErrNoRows) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cards := []RepoCard{repo}
	if err := s.history(ctx, cards, 30); err != nil {
		s.fail(w, r, err)
		return
	}
	var related []RepoCard
	if repo.Category != "" {
		related, err = s.repoRows(ctx, "SELECT "+repoCols+" FROM repos r WHERE NOT is_fork AND r.category=$1 AND r.id<>$2 ORDER BY r.stars DESC,r.id LIMIT 6", repo.Category, repo.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	match := codecat.Classify(codecat.Repo{Name: repo.FullName, Description: repo.Description, Language: repo.Language, Topics: repo.Topics})
	// A background reclassification can be in progress. Never explain an
	// older stored category using signals for a different category.
	if match.Slug != repo.Category {
		match.Signals = nil
	}
	var hasPackage bool
	if apps, e := s.storeCatalog(ctx); e == nil {
		for _, app := range apps {
			if strings.EqualFold(app.Repo, repo.FullName) && len(app.Packages) > 0 {
				hasPackage = true
				break
			}
		}
	}
	s.render(w, r, "repo", repo.FullName, map[string]any{"HasPackage": hasPackage, "Repo": cards[0], "Related": related, "Signals": match.Signals})
}

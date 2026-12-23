package search

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Only omit a chapter number when the remaining title and edition
// evidence agree. Never change resource identities or saved-search baselines.
var partRE = regexp.MustCompile(`(?i)(?:\b(?:chapter|ch\.|lesson|lecture)\s*|第\s*)([0-9]{1,5})(?:[章节節课課]|\b)`)
var audioRE = regexp.MustCompile(`(?i)^(.+\(version [0-9]+\)) · (.+) ([0-9]{1,4}) ([\p{L}]+ [0-9]+kb(?:ps)?)$`)
var episodeRE = regexp.MustCompile(`(?i)\b(19|20)[0-9]{2}\b.*?\bS[0-9]{1,2}E([0-9]{1,3})\b`)
var authorRE = regexp.MustCompile(`\([\p{L} .-]+, (?:18|19|20)[0-9]{2}\)`)

func exactPart(q string) bool {
	return partRE.MatchString(q) || episodeRE.MatchString(q) || audioRE.MatchString(q)
}

type workGroup struct {
	ids      []int64
	chapters int
}
type workItem struct {
	id                                                                              int64
	title, category, source, lang, author, version, project, platform, arch, course string
	locked                                                                          bool
}

func (w workItem) identity() (string, int, bool) {
	if w.locked || w.source == "" {
		return "", 0, false
	}
	t := strings.ToLower(strings.Join(strings.Fields(w.title), " "))
	key := func(name string) string {
		return strings.Join([]string{w.category, w.source, w.lang, w.author, w.version, w.project, w.platform, w.arch, w.course, name}, "\x00")
	}
	if w.lang == "" || w.lang == "und" || w.lang == "unknown" {
		return "", 0, false
	}
	if m := audioRE.FindStringSubmatch(t); m != nil {
		n, _ := strconv.Atoi(m[3])
		return key(m[1] + " · " + m[2] + " " + m[4]), n, true
	}
	if w.category == "software" && w.project != "" && w.version != "" && w.platform != "" && w.arch != "" {
		return key(t), 0, false
	}
	if m := episodeRE.FindStringSubmatchIndex(t); m != nil {
		n, _ := strconv.Atoi(t[m[4]:m[5]])
		return key(t[:m[4]] + "#" + t[m[5]:]), n, false
	}
	if m := partRE.FindStringSubmatchIndex(t); m != nil && (w.author != "" && w.version != "" || authorRE.MatchString(t) || w.course != "" && w.version != "") {
		n, _ := strconv.Atoi(t[m[2]:m[3]])
		return key(t[:m[2]] + "#" + t[m[3]:]), n, true
	}
	return "", 0, false
}

func memberIDs(gs []workGroup) []int64 {
	var out []int64
	for _, g := range gs {
		out = append(out, g.ids...)
	}
	return out
}

// Read grouping metadata in candidate order within the listing transaction.
// (provider, identity) is unique. Count only links in the filtered snapshot.
func (l *Listing) project(ctx context.Context, tx pgx.Tx, ids []int64) ([]workGroup, error) {
	f := l.Filter
	args := []any{ids, f.Provider, f.Check}
	prefix := ""
	if f.TaskID != "" {
		prefix = taskLinks("$4", "$5", "")
		args = append(args, f.TaskID, f.Version)
		if f.Engine != "" {
			prefix = taskLinks("$4", "$5", " AND engine=$6")
			args = append(args, f.Engine)
		}
	}
	rows, err := tx.Query(ctx, prefix+`SELECT r.id,r.title,r.category,r.origin_source,cardinality(r.manual_locks)>0,
 coalesce(nullif(array_to_string(rl.codes,','),''),r.meta->>'title_language',''),
 coalesce(r.meta->>'author',''),coalesce(r.meta->>'version',''),coalesce(r.meta->>'project',''),
 coalesce(r.meta->>'platform',''),coalesce(r.meta->>'arch',''),coalesce(r.meta->>'course_id',''),
 (SELECT count(*) FROM resource_links WHERE resource_id=r.id AND status='active' AND ($2='' OR provider=$2) AND ($3='' OR check_state=$3))
 FROM unnest($1::bigint[]) WITH ORDINALITY p(id,pos) JOIN resources r ON r.id=p.id
 LEFT JOIN resource_languages rl ON rl.resource_id=r.id ORDER BY p.pos`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var groups []workGroup
	// A burst of mirrors can fill the home preview with identical titles.
	// Prioritize one per title in the existing bounded candidate window.
	// Keep alternate versions intact and never change paged search order.
	var titles map[string]bool
	var repeats []int
	if f.HomePreview {
		titles = make(map[string]bool)
	}
	seen := map[string]int{}
	ord := map[int64]int{}
	for rows.Next() {
		var w workItem
		var count int
		if err := rows.Scan(&w.id, &w.title, &w.category, &w.source, &w.locked, &w.lang, &w.author, &w.version, &w.project, &w.platform, &w.arch, &w.course, &count); err != nil {
			return nil, err
		}
		l.LinkCount += count
		k, n, ch := w.identity()
		ord[w.id] = n
		if i, ok := seen[k]; ok && k != "" {
			groups[i].ids = append(groups[i].ids, w.id)
		} else {
			i := len(groups)
			seen[k] = i
			if titles != nil {
				title := strings.ToLower(strings.Join(strings.Fields(w.title), " "))
				if titles[title] {
					repeats = append(repeats, i)
				}
				titles[title] = true
			}
			groups = append(groups, workGroup{ids: []int64{w.id}})
			if ch {
				groups[i].chapters = 1
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(repeats) > 0 {
		tail := make([]workGroup, 0, len(repeats))
		dest := groups[:0]
		for i, g := range groups {
			if len(repeats) > 0 && i == repeats[0] {
				tail = append(tail, g)
				repeats = repeats[1:]
			} else {
				dest = append(dest, g)
			}
		}
		groups = append(dest, tail...)
	}
	l.Groups = len(groups)
	l.Pages = (l.Groups + f.PerPage - 1) / f.PerPage
	l.Page = min(l.Page, max(1, l.Pages))
	start := (l.Page - 1) * f.PerPage
	groups = groups[start:min(len(groups), start+f.PerPage)]
	for j, g := range groups {
		sort.SliceStable(g.ids, func(i, j int) bool { return ord[g.ids[i]] < ord[g.ids[j]] })
		if g.chapters > 0 {
			for i := 1; i < len(g.ids); i++ {
				if ord[g.ids[i]] != ord[g.ids[i-1]] {
					groups[j].chapters++
				}
			}
		}
	}
	return groups, nil
}

func (l *Listing) fold(groups []workGroup) {
	byID := map[int64]Card{}
	for _, c := range l.Cards {
		byID[c.ID] = c
	}
	l.Cards = nil
	for _, g := range groups {
		c := byID[g.ids[0]]
		if len(g.ids) > 1 {
			c.Chapters = g.chapters
			for _, id := range g.ids {
				c.Members = append(c.Members, byID[id])
			}
		}
		l.Cards = append(l.Cards, c)
	}
}

func groupedTaskLinks(f Filter, arg func(any) string) string {
	task, version := arg(f.TaskID), arg(f.Version)
	engine := ""
	if f.Engine != "" {
		engine = " AND engine=" + arg(f.Engine)
	}
	return taskLinks(task, version, engine)
}

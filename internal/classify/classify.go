// Package classify assigns a content category (影视/软件/课程/...) using transparent weighted
// rules, optionally followed by a schema-validated model suggestion. The link platform
// (百度/夸克/磁力...) is never used as a content category.
package classify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

const Uncategorized = "uncategorized"

const (
	Threshold = 0.6
	Margin    = 0.2
	// A subcategory is chosen inside the winning top-level category only when it scores at
	// least ChildThreshold and leads its siblings by ChildMargin; otherwise the resource keeps
	// the top-level category.
	ChildThreshold = 0.4
	ChildMargin    = 0.15
)

type Rule struct {
	ID       int
	Category string
	Kind     string // keyword | source_hint | extension | upstream_type
	Pattern  string
	Weight   float64
	re       *regexp.Regexp
}

type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Input is everything the classifier may look at. All of it is untrusted data.
type Input struct {
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	SourceHints  []string `json:"source_hints,omitempty"`
	UpstreamType string   `json:"upstream_type,omitempty"`
	Files        []File   `json:"files,omitempty"`
	// LibraryCategory is the category of the same work collected from a crawled site (by
	// work name), when there is one; it counts as evidence with LibraryWeight.
	LibraryCategory string `json:"library_category,omitempty"`
}

// LibraryWeight is the score a library match adds: enough on its own to classify (and to
// pick the subcategory), but outvoted by two strong conflicting signals.
const LibraryWeight = 0.7

type Evidence struct {
	Category string  `json:"category"`
	Kind     string  `json:"kind"`
	Pattern  string  `json:"pattern"`
	Score    float64 `json:"score"`
}

type Result struct {
	Category   string             `json:"category"`
	Confidence float64            `json:"confidence"`
	Tags       []string           `json:"tags"`
	Method     string             `json:"method"` // rules | model
	Version    string             `json:"version"`
	InputHash  string             `json:"input_hash"`
	Scores     map[string]float64 `json:"scores"`
	Evidence   []Evidence         `json:"evidence"`
	BestGuess  string             `json:"best_guess,omitempty"`
	Adult      bool               `json:"adult,omitempty"`
}

type Engine struct {
	rules   []Rule
	parent  map[string]string // subcategory -> top-level category
	version string
}

func NewEngine(rules []Rule) *Engine { return NewEngineWithTree(rules, nil) }

// NewEngineWithTree builds an engine aware of the category tree (child slug -> parent slug).
func NewEngineWithTree(rules []Rule, parents map[string]string) *Engine {
	h := sha256.New()
	fmt.Fprintf(h, "engine|library=%.2f\n", LibraryWeight)
	keys := make([]string, 0, len(parents))
	for k := range parents {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(h, "tree|%s>%s\n", k, parents[k])
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Category != rules[j].Category {
			return rules[i].Category < rules[j].Category
		}
		if rules[i].Kind != rules[j].Kind {
			return rules[i].Kind < rules[j].Kind
		}
		return rules[i].Pattern < rules[j].Pattern
	})
	for i := range rules {
		r := &rules[i]
		r.Pattern = strings.TrimSpace(r.Pattern)
		if r.Kind == "keyword" && strings.HasPrefix(r.Pattern, "re:") {
			if re, err := regexp.Compile("(?i)" + strings.TrimPrefix(r.Pattern, "re:")); err == nil {
				r.re = re
			}
		}
		fmt.Fprintf(h, "%s|%s|%s|%.3f\n", r.Category, r.Kind, r.Pattern, r.Weight)
	}
	if parents == nil {
		parents = map[string]string{}
	}
	return &Engine{rules: rules, parent: parents, version: "rules-" + hex.EncodeToString(h.Sum(nil))[:12]}
}

func (e *Engine) Version() string { return e.version }

// LoadRules reads enabled rules from the database.
func LoadRules(ctx context.Context, pool *pgxpool.Pool) ([]Rule, error) {
	rows, err := pool.Query(ctx, `SELECT id, category, kind, pattern, weight FROM classification_rules WHERE enabled`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		var r Rule
		var w float32
		if err := rows.Scan(&r.ID, &r.Category, &r.Kind, &r.Pattern, &w); err != nil {
			return nil, err
		}
		r.Weight = float64(w)
		out = append(out, r)
	}
	return out, rows.Err()
}

// LoadTree reads the category tree (child -> parent).
func LoadTree(ctx context.Context, pool *pgxpool.Pool) (map[string]string, error) {
	rows, err := pool.Query(ctx, `SELECT slug, parent FROM categories WHERE parent IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var c, p string
		if err := rows.Scan(&c, &p); err != nil {
			return nil, err
		}
		out[c] = p
	}
	return out, rows.Err()
}

// Parent returns the top-level category of slug (slug itself when it is top-level).
func (e *Engine) Parent(slug string) string {
	if p := e.parent[slug]; p != "" {
		return p
	}
	return slug
}

// HashInput returns a stable hash of the classifier input.
func HashInput(in Input) string {
	b, _ := json.Marshal(in)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func ext(p string) string {
	e := strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
	if len(e) > 8 {
		return ""
	}
	return e
}

// Classify runs the rules. It never forces a category: below threshold or without a clear
// lead the result is 未分类 with the best guess kept as evidence.
func (e *Engine) Classify(in Input) Result {
	title := textsearch.Normalize(in.Title)
	desc := textsearch.Normalize(in.Description)
	if len([]rune(desc)) > 2000 {
		desc = string([]rune(desc)[:2000])
	}
	scores := map[string]float64{}
	var ev []Evidence
	// Extension shares, by size when known else by count.
	extShare := map[string]float64{}
	var total float64
	for _, f := range in.Files {
		w := float64(f.Size)
		if w <= 0 {
			w = 1
		}
		total += w
		extShare[ext(f.Path)] += w
	}
	if total > 0 {
		for k := range extShare {
			extShare[k] /= total
		}
	}
	hints := map[string]bool{}
	for _, h := range in.SourceHints {
		for _, part := range strings.FieldsFunc(h, func(r rune) bool { return r == '/' || r == '>' || r == ',' || r == '|' }) {
			hints[strings.TrimSpace(part)] = true
		}
	}
	for _, r := range e.rules {
		var s float64
		switch r.Kind {
		case "keyword":
			if r.re != nil {
				if r.re.MatchString(title) {
					s = r.Weight
				} else if r.re.MatchString(desc) {
					s = r.Weight / 2
				}
			} else {
				p := textsearch.Normalize(r.Pattern)
				if p == "" {
					continue
				}
				if containsToken(title, p) {
					s = r.Weight
				} else if containsToken(desc, p) {
					s = r.Weight / 2
				}
			}
		case "source_hint":
			if hints[r.Pattern] {
				s = r.Weight
			}
		case "upstream_type":
			if in.UpstreamType != "" && strings.EqualFold(in.UpstreamType, r.Pattern) {
				s = r.Weight
			}
		case "extension":
			if sh := extShare[strings.ToLower(r.Pattern)]; sh > 0 {
				s = r.Weight * sh
			}
		}
		if s > 0 {
			scores[r.Category] += s
			ev = append(ev, Evidence{Category: r.Category, Kind: r.Kind, Pattern: r.Pattern, Score: round(s)})
		}
	}
	if in.LibraryCategory != "" && in.LibraryCategory != Uncategorized {
		scores[in.LibraryCategory] += LibraryWeight
		ev = append(ev, Evidence{Category: in.LibraryCategory, Kind: "library", Pattern: "同名作品", Score: LibraryWeight})
	}
	res := Result{Method: "rules", Version: e.version, InputHash: HashInput(in), Scores: map[string]float64{}, Evidence: ev, Category: Uncategorized}
	type kv struct {
		k string
		v float64
	}
	// Top-level score = own score + the best score among its subcategories.
	top := map[string]float64{}
	bestChild := map[string]float64{}
	for k, v := range scores {
		res.Scores[k] = round(v)
		if p := e.parent[k]; p != "" {
			if v > bestChild[p] {
				bestChild[p] = v
			}
			continue
		}
		top[k] += v
	}
	for p, v := range bestChild {
		top[p] += v
	}
	var ranked []kv
	for k, v := range top {
		ranked = append(ranked, kv{k, v})
	}
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].v > ranked[j].v || (ranked[i].v == ranked[j].v && ranked[i].k < ranked[j].k)
	})
	if len(ranked) > 0 {
		best := ranked[0]
		second := 0.0
		if len(ranked) > 1 {
			second = ranked[1].v
		}
		res.BestGuess = best.k
		conf := best.v
		if conf > 1 {
			conf = 1
		}
		if best.v >= Threshold && best.v-second >= Margin {
			res.Category = best.k
			res.Confidence = round(conf)
			// Subcategory inside the winning top-level category.
			var children []kv
			for k, v := range scores {
				if e.parent[k] == best.k {
					children = append(children, kv{k, v})
				}
			}
			sort.Slice(children, func(i, j int) bool {
				return children[i].v > children[j].v || (children[i].v == children[j].v && children[i].k < children[j].k)
			})
			if len(children) > 0 {
				c2 := 0.0
				if len(children) > 1 {
					c2 = children[1].v
				}
				if children[0].v >= ChildThreshold && children[0].v-c2 >= ChildMargin {
					res.Category = children[0].k
				}
			}
		} else {
			res.Confidence = round(conf * 0.5)
		}
	}
	res.Adult = strings.EqualFold(in.UpstreamType, "xxx")
	res.Tags = Tags(in)
	return res
}

// containsToken matches latin patterns on word boundaries (so "ts" does not match "tests"),
// CJK patterns as substrings.
func containsToken(hay, needle string) bool {
	if !isASCIIWord(needle) {
		return strings.Contains(hay, needle)
	}
	idx := 0
	for {
		i := strings.Index(hay[idx:], needle)
		if i < 0 {
			return false
		}
		i += idx
		before := i == 0 || !isAlnum(hay[i-1])
		j := i + len(needle)
		after := j >= len(hay) || !isAlnum(hay[j])
		if before && after {
			return true
		}
		idx = i + 1
	}
}

func isAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z')
}

func isASCIIWord(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func round(f float64) float64 { return float64(int(f*1000+0.5)) / 1000 }

var (
	reYear  = regexp.MustCompile(`(?:^|[^0-9])((?:19[5-9]|20[0-4])[0-9])(?:[^0-9]|$)`)
	reRes   = regexp.MustCompile(`(?i)\b(2160p|1080p|720p|4k)\b`)
	tagRule = []struct{ needle, tag string }{
		{"hdr", "HDR"}, {"杜比视界", "杜比视界"}, {"dolby vision", "杜比视界"}, {"国语", "国语"}, {"中字", "中字"},
		{"中文字幕", "中字"}, {"完结", "完结"}, {"合集", "合集"}, {"短剧", "短剧"}, {"无损", "无损"},
		{"绿色版", "绿色版"}, {"便携", "便携版"}, {"中文版", "中文版"}, {"蓝光", "蓝光"}, {"remux", "REMUX"},
	}
)

// Tags extracts conservative descriptive tags (resolution, year, language, packaging).
func Tags(in Input) []string {
	t := textsearch.Normalize(in.Title)
	seen := map[string]bool{}
	out := []string{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if m := reRes.FindStringSubmatch(t); m != nil {
		add(strings.ToUpper(m[1]))
	}
	if m := reYear.FindStringSubmatch(t); m != nil {
		add(m[1])
	}
	for _, r := range tagRule {
		if strings.Contains(t, r.needle) {
			add(r.tag)
		}
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

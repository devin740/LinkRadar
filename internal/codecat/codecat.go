// Package codecat classifies open-source repositories into a three-level taxonomy (11 areas,
// their groups and specific kinds, e.g. 开发与运维 › 容器 / AI 与上下文 › MCP). A repository's
// GitHub topics are the strongest evidence, then phrases in its description, then the
// category names themselves; the primary language decides only when nothing else does.
package codecat

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// Category is one node of the taxonomy.
type Category struct {
	Slug    string   `json:"slug"`
	EN      string   `json:"en"`
	ZH      string   `json:"zh"`
	Parent  string   `json:"parent"`
	Aliases []string `json:"aliases"`
	Topics  []string `json:"topics"`
	Text    []string `json:"text"`
	Sort    int      `json:"sort"`
}

//go:embed taxonomy.json
var taxonomyJSON []byte

// Version changes when the taxonomy or the scoring changes (stored with each assignment).
const Version = "codecat-v2"

var (
	All    []Category
	bySlug = map[string]*Category{}
	kids   = map[string][]string{}
)

func init() {
	if err := json.Unmarshal(taxonomyJSON, &All); err != nil {
		panic(err)
	}
	sort.SliceStable(All, func(i, j int) bool { return All[i].Sort < All[j].Sort })
	for i := range All {
		c := &All[i]
		bySlug[c.Slug] = c
		kids[c.Parent] = append(kids[c.Parent], c.Slug)
	}
}

// Get returns a category by slug.
func Get(slug string) (Category, bool) {
	c, ok := bySlug[slug]
	if !ok {
		return Category{}, false
	}
	return *c, true
}

// Children of slug ("" for the top level).
func Children(slug string) []Category {
	var out []Category
	for _, s := range kids[slug] {
		out = append(out, *bySlug[s])
	}
	return out
}

// Path is the chain from the top level down to slug.
func Path(slug string) []Category {
	var out []Category
	for s := slug; s != ""; {
		c, ok := bySlug[s]
		if !ok {
			break
		}
		out = append([]Category{*c}, out...)
		s = c.Parent
	}
	return out
}

// Subtree is slug and all its descendants.
func Subtree(slug string) []string {
	out := []string{slug}
	for _, k := range kids[slug] {
		out = append(out, Subtree(k)...)
	}
	return out
}

// Repo is what the classifier looks at.
type Repo struct {
	Name, Description, Language string
	Topics                      []string
}

// Result is the chosen category and the evidence score (0 when unclassified).
type Result struct {
	Slug  string
	Score int
}

func norm(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == '-' || r == '_' || r == ' ' }), " ")
}

var wordCache = map[string]*regexp.Regexp{}

func containsPhrase(hay, phrase string) bool {
	if phrase == "" {
		return false
	}
	if !isASCII(phrase) {
		return strings.Contains(hay, phrase)
	}
	re, ok := wordCache[phrase]
	if !ok {
		re = regexp.MustCompile(`(^|[^a-z0-9])` + regexp.QuoteMeta(phrase) + `($|[^a-z0-9])`)
		wordCache[phrase] = re
	}
	return re.MatchString(hay)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// languageFallback places repositories with no topical evidence by their main language.
var languageFallback = map[string]string{
	"Jupyter Notebook": "data-analysis", "R": "data-analysis", "Julia": "scientific-computing", "MATLAB": "scientific-computing",
	"Swift": "ios", "Objective-C": "ios", "Lua": "games", "TeX": "math", "Solidity": "blockchain-core", "Kotlin": "android", "Dart": "flutter", "Vue": "vue", "Svelte": "frontend-framework",
	"HTML": "frontend-framework", "CSS": "frontend-framework", "SCSS": "frontend-framework", "Shell": "cli", "PowerShell": "cli",
	"Dockerfile": "containers", "HCL": "ci-cd", "Nix": "developer-tools", "Vim Script": "text-editor", "Emacs Lisp": "text-editor",
	"GDScript": "game-engine", "ShaderLab": "game-engine", "Verilog": "developer-tools",
}

// Classify picks the best-supported category. Topic matches score 100, description phrases
// 50, the category's own names 30 (capped at 100 per category); a deeper category wins ties
// so that the most specific kind is chosen.
func Classify(r Repo) Result {
	topics := map[string]bool{}
	for _, t := range r.Topics {
		topics[norm(t)] = true
	}
	text := strings.ToLower(r.Name + " " + r.Description)
	normText := norm(text)
	best := Result{}
	bestDepth, bestRaw := 0, 0
	for _, c := range All {
		score := 0
		for _, t := range append([]string{c.Slug}, c.Topics...) {
			if topics[norm(t)] {
				score += 100
			}
		}
		for _, t := range c.Text {
			if containsPhrase(normText, norm(t)) {
				score += 50
			}
		}
		for _, a := range append([]string{c.EN, c.ZH}, c.Aliases...) {
			a = norm(a)
			if len([]rune(a)) >= 3 && containsPhrase(normText, a) {
				score += 30
			}
		}
		if score == 0 {
			continue
		}
		depth := len(Path(c.Slug))
		if score > bestRaw || (score == bestRaw && depth > bestDepth) {
			best, bestDepth, bestRaw = Result{Slug: c.Slug, Score: min(score, 100)}, depth, score
		}
	}
	if best.Score == 0 {
		if s, ok := languageFallback[r.Language]; ok {
			if _, known := bySlug[s]; known {
				return Result{Slug: s, Score: 10}
			}
		}
	}
	return best
}

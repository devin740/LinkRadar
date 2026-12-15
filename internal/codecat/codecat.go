// Package codecat classifies open-source repositories into a three-level taxonomy (14 areas,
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
	"sync"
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
const Version = "codecat-v3"

var (
	All    []Category
	bySlug = map[string]*Category{}
	kids   = map[string][]string{}
	rules  []categoryRule
)

// Normalize the taxonomy once. Reclassifying a large library should spend time
// on project evidence, not on allocating the same aliases for every project.
type categoryRule struct {
	slug                   string
	depth                  int
	topics, phrases, names []string
}

func normalizedTerms(terms []string) []string {
	out := make([]string, 0, len(terms))
	for _, s := range terms {
		if v := norm(s); v != "" {
			out = append(out, v)
		}
	}
	return out
}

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
	for _, c := range All {
		rules = append(rules, categoryRule{
			slug: c.Slug, depth: len(Path(c.Slug)),
			topics:  normalizedTerms(append([]string{c.Slug}, c.Topics...)),
			phrases: normalizedTerms(c.Text),
			names:   normalizedTerms(append([]string{c.EN, c.ZH}, c.Aliases...)),
		})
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
	Slug    string
	Score   int
	Signals []string // Unique matched topics or phrases, in scoring order.
}

func norm(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == '-' || r == '_' || r == ' ' }), " ")
}

var wordCache sync.Map

func containsPhrase(hay, phrase string) bool {
	if phrase == "" || !strings.Contains(hay, phrase) {
		return false
	}
	if !isASCII(phrase) {
		return true
	}
	re, ok := wordCache.Load(phrase)
	if !ok {
		re = regexp.MustCompile(`(^|[^a-z0-9])` + regexp.QuoteMeta(phrase) + `($|[^a-z0-9])`)
		wordCache.Store(phrase, re)
	}
	return re.(*regexp.Regexp).MatchString(hay)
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
	// An owner's name can be unrelated to the project. Count a phrase
	// once, even if it appears as slug, topic and alias in the taxonomy.
	name := r.Name
	if _, repo, ok := strings.Cut(name, "/"); ok {
		name = repo
	}
	text := strings.ToLower(name + " " + r.Description)
	normText := norm(text)
	best := Result{}
	bestDepth, bestRaw := 0, 0
	for _, c := range rules {
		score := 0
		var signals []string
		seen := map[string]bool{}
		for _, k := range c.topics {
			if topics[k] && !seen[k] {
				signals = append(signals, "#"+strings.ReplaceAll(k, " ", "-"))
				seen[k] = true
				score += 100
			}
		}
		for _, k := range c.phrases {
			if !seen[k] && containsPhrase(normText, k) {
				signals = append(signals, k)
				seen[k] = true
				score += 50
			}
		}
		for _, a := range c.names {
			if !seen[a] && len([]rune(a)) >= 3 && containsPhrase(normText, a) {
				seen[a] = true
				signals = append(signals, a)
				score += 30
			}
		}
		if score == 0 {
			continue
		}
		depth := c.depth
		if score > bestRaw || (score == bestRaw && depth > bestDepth) {
			best, bestDepth, bestRaw = Result{Slug: c.slug, Score: min(score, 100), Signals: signals}, depth, score
		}
	}
	if best.Score == 0 {
		if s, ok := languageFallback[r.Language]; ok {
			if _, known := bySlug[s]; known {
				return Result{Slug: s, Score: 10, Signals: []string{r.Language}}
			}
		}
	}
	return best
}

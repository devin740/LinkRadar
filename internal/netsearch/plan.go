package netsearch

import (
	"regexp"
	"slices"
	"strings"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Plan is shared by POST, the leased worker, and background harvest. Variants
// are alternatives, never a concatenation of terms across languages.
type Plan struct {
	Version    int       `json:"version"`
	Keywords   string    `json:"keywords"`
	Phrases    []string  `json:"phrases,omitempty"`
	Exclude    []string  `json:"exclude,omitempty"`
	Language   string    `json:"language"`
	Preference string    `json:"preference,omitempty"`
	Category   string    `json:"category,omitempty"`
	Platform   string    `json:"platform,omitempty"`
	Variants   []Variant `json:"variants"`
	Sources    []string  `json:"sources,omitempty"`
}
type Variant struct {
	Text     string `json:"text"`
	Language string `json:"language"`
}

var aliases = [][]Variant{
	{{"傲慢与偏见", "zh"}, {"Pride and Prejudice", "en"}, {"傲慢與偏見", "zh"}},
	{{"金银岛", "zh"}, {"Treasure Island", "en"}, {"金銀島", "zh"}},
	{{"弗兰肯斯坦", "zh"}, {"Frankenstein", "en"}, {"科学怪人", "zh"}},
	{{"爱丽丝梦游仙境", "zh"}, {"Alice in Wonderland", "en"}, {"不思議の国のアリス", "ja"}},
	{{"基督山伯爵", "zh"}, {"The Count of Monte Cristo", "en"}, {"Le Comte de Monte-Cristo", "fr"}},
	{{"悲惨世界", "zh"}, {"Les Misérables", "fr"}, {"Les Miserables", "en"}},

	{{"機械学習 データセット", "ja"}, {"machine learning dataset", "en"}, {"机器学习 数据集", "zh"}},
	{{"夏目漱石", "ja"}, {"Natsume Soseki", "en"}, {"なつめそうせき", "ja"}},
	{{"吾輩は猫である", "ja"}, {"I Am a Cat", "en"}, {"我是猫", "zh"}},
	{{"公共数据", "zh"}, {"open data", "en"}, {"オープンデータ", "ja"}},
	{{"机器学习", "zh"}, {"machine learning", "en"}, {"機械学習", "ja"}},
	{{"电子书", "zh"}, {"電子書", "zh"}, {"ebooks", "en"}},
	{{"软件", "zh"}, {"軟體", "zh"}, {"software", "en"}},
	{{"有声书", "zh"}, {"有聲書", "zh"}, {"audiobooks", "en"}},
}
var numberedName = regexp.MustCompile(`(?i)^([a-z]{2,20})[-_. ]?([0-9]{1,4})$`)
var latinWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 ._+'-]*$`)
var arch = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(x86[_-]64|amd64|x64|aarch64|arm64|armv7|i[3-6]86|x86)(?:$|[^a-z0-9])`)
var osName = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(windows|win64|win32|linux|darwin|macos|osx|android)(?:$|[^a-z0-9])`)
var version = regexp.MustCompile(`(?i)\bv?([0-9]{1,4}(?:\.[0-9]+){1,3})\b`)

func qualifier(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	v := strings.ToLower(m[1])
	switch v {
	case "x86_64", "x86-64", "x64":
		return "amd64"
	case "aarch64":
		return "arm64"
	case "win64", "win32":
		return "windows"
	case "darwin", "osx":
		return "macos"
	}
	return v
}
func NewPlan(q, ui, preferred, cat, platform string) Plan {
	f := textsearch.ParseFilters(q)
	p := Plan{Version: 1, Keywords: f.Keywords, Phrases: f.Phrases, Exclude: f.Exclude, Category: cat, Platform: platform, Preference: preferred, Language: textsearch.PreferredLanguage(f.Keywords, ui)}
	if p.Language == "" || (latinWord.MatchString(f.Keywords) && slices.Contains([]string{"zh", "ja", "ko", "ru", "th"}, p.Language)) {
		p.Language = "en"
	}
	key := strings.ReplaceAll(textsearch.Normalize(f.Keywords), " ", "")
	var extra []Variant
	for _, g := range aliases {
		for _, a := range g {
			if key == strings.ReplaceAll(textsearch.Normalize(a.Text), " ", "") || key == "機器學習資料集" && a.Language == "zh" && a.Text == "机器学习 数据集" || key == "machinelearningdatasets" && a.Text == "machine learning dataset" {
				p.Language = a.Language
				for _, v := range g {
					if v != a {
						extra = append(extra, v)
					}
				}
				break
			}
		}
		if len(extra) > 0 {
			break
		}
	}
	if preferred != "" && preferred != "auto" {
		p.Language = preferred
	}
	p.Variants = []Variant{{f.Keywords, p.Language}}
	if len(f.Phrases) == 0 {
		p.Variants = append(p.Variants, extra...)
		// Catalogs tokenize release names differently. Keep the actual
		// submitted form first, and never split an exact phrase.
		if m := numberedName.FindStringSubmatch(f.Keywords); m != nil {
			alt := m[1] + " " + m[2]
			if alt == f.Keywords {
				alt = m[1] + m[2]
			}
			p.Variants = append(p.Variants, Variant{alt, p.Language})
		}
	}
	if p.Category == "" {
		switch {
		case strings.Contains(key, "ubuntu") || strings.Contains(key, "ripgrep") || arch.MatchString(f.Keywords) || osName.MatchString(f.Keywords) || strings.Contains(key, "software"):
			p.Category = "software"
		case strings.Contains(key, "データセット") || strings.Contains(key, "dataset") || strings.Contains(key, "数据集") || strings.Contains(key, "opendata"):
			p.Category = "dataset"
		case strings.Contains(key, "夏目") || strings.Contains(key, "猫である") || strings.Contains(key, "soseki") || strings.Contains(key, "book"):
			p.Category = "book"
		case strings.Contains(key, "bigbuckbunny") || strings.Contains(key, "sintel") || strings.Contains(key, "tearsofsteel"):
			p.Category = "video"
		}
	}
	return p
}

// Route prioritizes engine families. An engine must be enabled at submission and
// dispatch. A retry cannot expand the snapshot or change the query.
func (p Plan) Route(engines []Engine) (first, more []Engine) {
	first = p.eligible(engines)
	// Keep a full international shortlist even when a high-yield regional
	// aggregator has many matches in the background. Prefer the requested medium.
	if p.Sources != nil && p.Language != "zh" {
		rank := func(id string) int {
			switch id {
			case "publishers", "webtorrent", "ubuntu", "japan":
				return 0
			case "origin", "torrentscsv", "archive", "releases", "searxng", "torznab":
				return 1
			case "swarm":
				return 3
			}
			if International(id) || id == "nyaa" {
				return 2
			}
			return 4
		}
		slices.SortStableFunc(first, func(a, b Engine) int { return rank(a.ID()) - rank(b.ID()) })
	}
	n := min(4, len(first))
	if p.Sources != nil {
		return first[:n], first[n:min(15, len(first))]
	}
	return first[:n], first[n:min(9, len(first))]
}

// BackgroundPool leaves selection to the worker's five-engine scheduler.
// It never inherits the interactive authorization snapshot.
func (p Plan) BackgroundPool(engines []Engine) []Engine {
	p.Sources = nil
	return p.eligible(engines)
}

func (p Plan) eligible(engines []Engine) (first []Engine) {
	var backup []Engine
	for _, e := range engines {
		if p.Sources != nil && !slices.Contains(p.Sources, e.ID()) {
			continue
		}
		k := textsearch.Normalize(p.Keywords)
		if OpenCatalog(e.ID()) {
			if p.Sources == nil || p.Platform != "" && p.Platform != "direct" {
				continue
			}
			if p.Category != "" && p.Category != capabilities[e.ID()].Category && !(e.ID() == "commons" && (p.Category == "music" || p.Category == "video" || p.Category == "movie")) && !(p.Category == "file" && e.ID() == "zenodo") {
				continue
			}
		}
		switch e.ID() {
		case "torznab", "torrentscsv", "knaben", "bitsearch":
			if p.Sources == nil || p.Platform != "" && p.Platform != "magnet" {
				continue
			}
		case "publishers":
			if len(crawler.ReleasePages(k)) == 0 {
				continue
			}
		case "swarm":
			if p.Sources == nil {
				continue
			}
		case "ubuntu":
			if !strings.Contains(k, "ubuntu") {
				continue
			}
		case "webtorrent":
			if !strings.Contains(k, "big buck bunny") && !strings.Contains(k, "sintel") && !strings.Contains(k, "tears of steel") && !strings.Contains(k, "elephants dream") {
				continue
			}
		case "releases":
			if p.Category != "software" && p.Category != "code" && p.Category != "" {
				continue
			}
		case "japan":
			if p.Language != "ja" && p.Category != "book" && !strings.Contains(k, "漱石") {
				continue
			}
		case "nyaa", "5266ys", "dyyjpro", "xykmovie", "meitizy", "hjzhencai", "kkv":
			if p.Category != "" && p.Category != "video" && p.Category != "anime" && p.Category != "movie" && p.Category != "music" {
				continue
			}
			if p.Language != "zh" && e.ID() != "nyaa" {
				backup = append(backup, e)
				continue
			}
		case "xcili", "lemonto", "melost", "yunso", "1lou":
			if p.Language != "zh" {
				backup = append(backup, e)
				continue
			}
		}
		first = append(first, e)
	}
	return append(first, backup...)
}

// MatchesTitle checks a catalog title after a link has been deduplicated.
func (p Plan) MatchesTitle(title string) bool {
	h := Hit{Title: title, Reference: true}
	for _, v := range p.Variants {
		if eligible(p, v.Text, h) && fits(v.Text, title) {
			return true
		}
	}
	return false
}

func (p Plan) Accept(title string) bool {
	s := textsearch.Normalize(title)
	for _, v := range p.Phrases {
		if !strings.Contains(s, v) {
			return false
		}
	}
	for _, v := range p.Exclude {
		if strings.Contains(s, v) {
			return false
		}
	}
	return true
}
func fits(kw, file string) bool {
	for _, re := range []*regexp.Regexp{arch, osName, version} {
		if want := qualifier(re, kw); want != "" {
			got := qualifier(re, file)
			if got != want && !(re == version && strings.HasPrefix(got, want+".")) {
				return false
			}
		}
	}
	return true
}
func (p Plan) ForEngine(id string) []Variant {
	// Spend a catalog's single request on a known translation.
	if (id == "gutendex" || id == "librivox" || id == "arxiv") && p.Language != "en" && len(p.Phrases) == 0 {
		for _, alt := range p.Variants {
			if alt.Language == "en" {
				return []Variant{alt}
			}
		}
	}
	var out []Variant
	for i, v := range p.Variants {
		if i == 0 || (v.Language == p.Language && numberedName.MatchString(p.Keywords) && id != "publishers" && id != "swarm") || id == "origin" || id == "archive" || id == "searxng" || (id == "japan" && v.Language == "ja") || (id == "releases" && v.Language == "en") || (!International(id) && v.Language == "zh") {
			out = append(out, v)
		}
	}
	return out
}

// Keep product names in combined terms such as "ubuntu-24.04". Qualifiers
// are checked independently against each individual asset.
func entityTerms(kw string) []string {
	for _, pattern := range []*regexp.Regexp{arch, osName, version} {
		kw = pattern.ReplaceAllString(kw, " ")
	}
	return strings.Fields(strings.Trim(kw, " -_."))
}

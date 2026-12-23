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
	{{"维基百科", "zh"}, {"Wikipedia", "en"}, {"維基百科", "zh"}, {"ウィキペディア", "ja"}, {"Википедия", "ru"}, {"위키백과", "ko"}, {"Wikipédia", "fr"}, {"ويكيبيديا", "ar"}},
	{{"维基词典", "zh"}, {"Wiktionary", "en"}, {"維基詞典", "zh"}, {"ウィクショナリー", "ja"}, {"Викисловарь", "ru"}},
	{{"维基导游", "zh"}, {"Wikivoyage", "en"}, {"維基導遊", "zh"}},
	{{"维基教科书", "zh"}, {"Wikibooks", "en"}, {"維基教科書", "zh"}},
	{{"古腾堡计划", "zh"}, {"Project Gutenberg", "en"}, {"古騰堡計劃", "zh"}},
	{{"人工智能", "zh"}, {"artificial intelligence", "en"}, {"人工知能", "ja"}, {"인공지능", "ko"}, {"intelligence artificielle", "fr"}, {"inteligencia artificial", "es"}, {"künstliche intelligenz", "de"}, {"искусственный интеллект", "ru"}},
	{{"深度学习", "zh"}, {"deep learning", "en"}, {"深度學習", "zh"}, {"深層学習", "ja"}, {"딥러닝", "ko"}, {"aprendizaje profundo", "es"}, {"apprentissage profond", "fr"}},
	{{"计算机视觉", "zh"}, {"computer vision", "en"}, {"電腦視覺", "zh"}, {"コンピュータビジョン", "ja"}, {"컴퓨터 비전", "ko"}},
	{{"图神经网络", "zh"}, {"graph neural networks", "en"}, {"圖神經網路", "zh"}, {"グラフニューラルネットワーク", "ja"}},
	{{"自然语言处理", "zh"}, {"natural language processing", "en"}, {"自然語言處理", "zh"}, {"自然言語処理", "ja"}, {"자연어 처리", "ko"}},
	{{"气候变化", "zh"}, {"climate change", "en"}, {"氣候變遷", "zh"}, {"気候変動", "ja"}, {"cambio climático", "es"}, {"changement climatique", "fr"}, {"klimawandel", "de"}},
	{{"战争与和平", "zh"}, {"War and Peace", "en"}, {"Война и мир", "ru"}, {"戦争と平和", "ja"}, {"Guerre et Paix", "fr"}},
	{{"简爱", "zh"}, {"Jane Eyre", "en"}, {"簡愛", "zh"}, {"ジェーン・エア", "ja"}},
	{{"堂吉诃德", "zh"}, {"Don Quixote", "en"}, {"Don Quijote", "es"}, {"ドン・キホーテ", "ja"}},
	{{"福尔摩斯", "zh"}, {"Sherlock Holmes", "en"}, {"福爾摩斯", "zh"}, {"シャーロック・ホームズ", "ja"}, {"Шерлок Холмс", "ru"}},
	{{"傲慢与偏见", "zh"}, {"Pride and Prejudice", "en"}, {"傲慢與偏見", "zh"}},
	{{"金银岛", "zh"}, {"Treasure Island", "en"}, {"金銀島", "zh"}},
	{{"弗兰肯斯坦", "zh"}, {"Frankenstein", "en"}, {"科学怪人", "zh"}},
	{{"爱丽丝梦游仙境", "zh"}, {"Alice in Wonderland", "en"}, {"不思議の国のアリス", "ja"}},
	{{"基督山伯爵", "zh"}, {"The Count of Monte Cristo", "en"}, {"Le Comte de Monte-Cristo", "fr"}},
	{{"悲惨世界", "zh"}, {"Les Misérables", "fr"}, {"Les Miserables", "en"}},

	{{"機械学習 データセット", "ja"}, {"machine learning dataset", "en"}, {"机器学习 数据集", "zh"}},
	{{"夏目漱石", "ja"}, {"Natsume Soseki", "en"}, {"なつめそうせき", "ja"}},
	{{"吾輩は猫である", "ja"}, {"I Am a Cat", "en"}, {"我是猫", "zh"}},
	{{"公共数据", "zh"}, {"open data", "en"}, {"オープンデータ", "ja"}, {"开放数据", "zh"}, {"開放資料", "zh"}, {"datos abiertos", "es"}, {"dados abertos", "pt"}, {"données ouvertes", "fr"}, {"offene daten", "de"}, {"открытые данные", "ru"}},
	{{"机器学习", "zh"}, {"machine learning", "en"}, {"機械学習", "ja"}, {"機器學習", "zh"}, {"기계 학습", "ko"}, {"maschinelles lernen", "de"}, {"aprendizaje automático", "es"}, {"apprentissage automatique", "fr"}, {"машинное обучение", "ru"}, {"aprendizado de máquina", "pt"}, {"apprendimento automatico", "it"}},
	{{"电子书", "zh"}, {"電子書", "zh"}, {"ebooks", "en"}},
	{{"软件", "zh"}, {"軟體", "zh"}, {"software", "en"}},
	{{"有声书", "zh"}, {"有聲書", "zh"}, {"audiobooks", "en"}},
}

// The same plan is built by submission, lookup and live polling. Normalize
// the immutable vocabulary once, and never reorder its shared slices.
func aliasKey(s string) string {
	return strings.ReplaceAll(textsearch.Normalize(s), " ", "")
}

var byAlias = func() map[string][]Variant {
	out := make(map[string][]Variant)
	for _, group := range aliases {
		for _, v := range group {
			key := aliasKey(v.Text)
			out[key] = []Variant{v}
			for _, alt := range group {
				if alt != v {
					out[key] = append(out[key], alt)
				}
			}
		}
	}
	out["機器學習資料集"] = out["机器学习数据集"]
	out["machinelearningdatasets"] = out["machinelearningdataset"]
	return out
}()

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
	key := aliasKey(f.Keywords)
	var extra []Variant
	if group := byAlias[key]; len(group) > 0 {
		p.Language = group[0].Language
		extra = slices.Clone(group[1:])
	}
	if preferred != "" && preferred != "auto" {
		p.Language = preferred
	}
	p.Variants = []Variant{{f.Keywords, p.Language}}
	if len(f.Phrases) == 0 {
		// Never fan out to the whole dictionary. Prioritize the UI locale
		// and the two catalog languages, then fill the remaining slots.
		locale, _, _ := strings.Cut(ui, "-")
		if len(extra) > 3 {
			priority := func(v Variant) int {
				switch v.Language {
				case "en":
					return 0
				case locale:
					return 1
				case "zh":
					return 2
				}
				return 3
			}
			slices.SortStableFunc(extra, func(a, b Variant) int { return priority(a) - priority(b) })
			extra = extra[:3]
		}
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
			case "kiwix", "publishers", "webtorrent", "ubuntu", "japan":
				return 0
			case "origin", "hashcsv", "archive", "releases", "searxng", "torznab":
				return 1
			case "swarm":
				return 3
			}
			if International(id) || id == "hashrows" {
				return 2
			}
			return 4
		}
		slices.SortStableFunc(first, func(a, b Engine) int { return rank(a.ID()) - rank(b.ID()) })
	}
	// The first 15 eligible engines can otherwise be entirely general
	// catalogs, leaving no room for enabled cloud search adapters. Reserve
	// slots for the strongest such routes without broadening authorization.
	const routeLimit = 15
	if p.Sources != nil && len(first) > routeLimit && p.Platform == "" && p.Category == "" {
		cloud := func(e Engine) bool { return e.ID() == "melost" || e.ID() == "yunso" }
		for i := routeLimit; i < len(first); i++ {
			if !cloud(first[i]) {
				continue
			}
			for j := routeLimit - 1; j >= 4; j-- {
				if OpenCatalog(first[j].ID()) && first[j].ID() != "kiwix" {
					first[j], first[i] = first[i], first[j]
					break
				}
			}
		}
	}
	n := min(4, len(first))
	if p.Sources != nil {
		return first[:n], first[n:min(routeLimit, len(first))]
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
		case "torznab", "hashcsv", "hashquery", "hashindex":
			if p.Sources == nil || p.Platform != "" && p.Platform != "magnet" {
				continue
			}
		case "kiwix":
			if !kiwixQuery(p) {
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
		case "hashrows", "formlist", "postcards", "pathcards", "mediajson", "modulecards", "blogcards":
			if p.Category != "" && p.Category != "video" && p.Category != "anime" && p.Category != "movie" && p.Category != "music" {
				continue
			}
			if p.Language != "zh" && e.ID() != "hashrows" {
				backup = append(backup, e)
				continue
			}
		case "hashdetail", "hashcards", "diskjson", "sharejson", "threadjson":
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
	if (id == "kiwix" || id == "gutendex" || id == "librivox" || id == "zenodo" || id == "arxiv") && len(p.Phrases) == 0 {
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

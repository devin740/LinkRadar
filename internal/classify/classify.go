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
	needle   string // normalized once when loading literal keywords
}

type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Input is everything the classifier may look at. All of it is untrusted data.
type Input struct {
	Title        string       `json:"title"`
	Description  string       `json:"description"`
	NativeDHT    bool         `json:"native_dht,omitempty"`
	SourceHints  []string     `json:"source_hints,omitempty"`
	UpstreamType string       `json:"upstream_type,omitempty"`
	Files        []File       `json:"files,omitempty"`
	Profile      *FileProfile `json:"file_profile,omitempty"`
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
	site      bool
	rules     []Rule
	ageRules  []Rule
	ageParent bool
	parent    map[string]string // subcategory -> top-level category
	version   string
}

func NewEngine(rules []Rule) *Engine { return NewEngineWithTree(rules, nil) }

// NewEngineWithTree builds an engine aware of the category tree (child slug -> parent slug).
func NewEngineWithTree(rules []Rule, parents map[string]string) *Engine {
	return newEngine(rules, parents, false)
}

// NewSiteEngine restricts the vocabulary to site_categories. Resource features
// (e.g. Linux -> programming) can otherwise violate the directory foreign key.
func NewSiteEngine(rules []Rule, parents map[string]string) *Engine {
	return newEngine(rules, parents, true)
}

func newEngine(rules []Rule, parents map[string]string, site bool) *Engine {
	merged := map[string]string{}
	if !site {
		for k, v := range BuiltinParents {
			merged[k] = v
		}
	}
	for k, v := range parents { // the database tree wins
		merged[k] = v
	}
	parents = merged
	h := sha256.New()
	featureVersion := FeaturesVersion
	if site {
		// The site vocabulary is versioned separately below. Resource-only
		// changes should not invalidate the complete website directory.
		featureVersion = "features-v20"
	}
	fmt.Fprintf(h, "engine|site=%t|library=%.2f|tags-v3|%s\n", site, LibraryWeight, featureVersion)
	if site {
		fmt.Fprintln(h, "site-topics-v6")
	}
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
	var ageRules []Rule
	for i := range rules {
		r := &rules[i]
		r.Pattern = strings.TrimSpace(r.Pattern)
		if r.Kind == "keyword" && strings.HasPrefix(r.Pattern, "re:") {
			if re, err := regexp.Compile("(?i)" + strings.TrimPrefix(r.Pattern, "re:")); err == nil {
				r.re = re
			}
		}
		if r.Kind == "keyword" && r.re == nil {
			r.needle = textsearch.Normalize(r.Pattern)
		}
		if r.Category == "adult" {
			ageRules = append(ageRules, *r)
		}
		fmt.Fprintf(h, "%s|%s|%s|%.3f\n", r.Category, r.Kind, r.Pattern, r.Weight)
	}
	if parents == nil {
		parents = map[string]string{}
	}
	ageParent := false
	for _, parent := range parents {
		if parent == "adult" {
			ageParent = true
			break
		}
	}
	return &Engine{site: site, rules: rules, ageRules: ageRules, ageParent: ageParent, parent: parents, version: "rules-" + hex.EncodeToString(h.Sum(nil))[:12]}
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

var (
	educationExam    = regexp.MustCompile(`成人\s*(?:高考|自考|自学考试|本科|专科|大专|專科|大專|学历|學歷|文凭|文憑|专升本|函授|学位)`)
	educationContext = regexp.MustCompile(`(?i)成人\s*(?:继续教育|繼續教育|教育|培训|培訓|英语|英語|学习|學習|课程|課程)|\b(?:adult|sex)[ -](?:education|learning|literacy|training|courses?)\b`)
	adultMedia       = regexp.MustCompile(`(?i)成人\s*(?:视频|視頻|影片|电影|電影|影视|影視|色情|无码|無碼|写真|寫真|动漫|動漫|漫画|漫畫|网站|網站|直播|内容|內容)|色情(?:片|视频|網站|网站)|アダルト(?:動画|ビデオ)|成人向け|吃瓜\s*91\s*(?:视频|視頻)|91porn|(?:18禁|里番|福利姬)(?:视频|動畫|动画|合集|影片)|国产自拍|无码(?:视频|影片)|(?:性爱|性交)(?:视频|录像)|\b(?:nsfw|pornhub|xvideos|onlyfans|adult[- .]+(?:videos?|movies?|films?|content|porn)|porn(?:ographic)?|hentai|xxx[- .]+(?:videos?|movies?))\b`)
)

func (r *Rule) matches(text string) bool {
	if r.re != nil {
		return r.re.MatchString(text)
	}
	return r.needle != "" && containsToken(text, r.needle)
}

// ReferenceAdult only receives title and byline. No source hints, library,
// files or upstream types are supplied. Resolve possible rule hits through
// Classify so education exceptions, ties and custom overrides stay identical.
func (e *Engine) ReferenceAdult(title, byline string) bool {
	in := Input{Title: title, Description: byline}
	name := textsearch.Normalize(title)
	if explicitMedia(name) || (!e.site && catalogCode(name)) {
		return true
	}
	if e.ageParent || ext(strings.TrimSuffix(strings.TrimSpace(name), ".torrent")) != "" {
		return e.Classify(in).Adult
	}
	desc := normalizedDescription(byline)
	for _, r := range e.ageRules {
		if r.Kind == "keyword" && (r.matches(name) || r.matches(desc)) {
			return e.Classify(in).Adult
		}
	}
	return false
}

func normalizedDescription(text string) string {
	desc := textsearch.Normalize(text)
	if len([]rune(desc)) > 2000 {
		desc = string([]rune(desc)[:2000])
	}
	return desc
}

// Classify runs the rules. It never forces a category: below threshold or without a clear
// lead the result is 未分类 with the best guess kept as evidence.
func (e *Engine) Classify(in Input) Result {
	title := textsearch.Normalize(in.Title)
	desc := normalizedDescription(in.Description)
	scores := map[string]float64{}
	var ev []Evidence
	var files FileProfile
	if in.Profile != nil {
		files = *in.Profile
	} else {
		files = analyzeFiles(in.Files, false)
	}
	// Cloud shares often have only a display name. A real payload list wins
	// over a misleading label and is never counted twice.
	if !e.site && len(in.Files) == 0 && in.Profile == nil {
		name := strings.TrimSuffix(strings.TrimSpace(title), ".torrent")
		if ext(name) != "" {
			files = analyzeFiles([]File{{Path: name}}, false)
		}
	}
	education := educationContext.MatchString(title) || educationExam.MatchString(title)
	ageLabel := explicitMedia(title)
	catalog := !e.site && catalogCode(title)
	if !e.site && files.Representative != "" {
		file := textsearch.Normalize(files.Representative)
		ageLabel = ageLabel || explicitMedia(file)
		catalog = catalog || catalogCode(file)
	}
	extShare := files.Shares
	hints := map[string]bool{}
	for _, h := range in.SourceHints {
		for _, part := range strings.FieldsFunc(h, func(r rune) bool { return r == '/' || r == '>' || r == ',' || r == '|' }) {
			hints[strings.TrimSpace(part)] = true
		}
	}
	for _, r := range e.rules {
		var s float64
		// The DHT has no publisher-supplied subject headings. A stale
		// catalogue hint or an incidental PDF cannot establish a paper.
		if in.NativeDHT && r.Category == "paper" && (r.Kind == "source_hint" || r.Kind == "extension") {
			continue
		}
		switch r.Kind {
		case "keyword":
			if r.Category == "adult" && (r.Pattern == "成人" || r.Pattern == "sex") && (education || educationContext.MatchString(desc) || educationExam.MatchString(desc)) {
				continue
			}
			if r.matches(title) {
				s = r.Weight
			} else if r.matches(desc) {
				s = r.Weight / 2
			}
		case "source_hint":
			if education && r.Category == "adult" && r.Pattern == "成人" {
				continue
			}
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
	if education {
		cat := "course"
		if e.site {
			cat = "education"
		}
		if educationExam.MatchString(title) {
			cat = "exam"
			if e.site {
				cat = "edu-exam"
			}
		}
		scores[cat] += 1.25
		ev = append(ev, Evidence{cat, "context", "学历与继续教育", 1.25})
	}
	ev = append(ev, languageScores(e.site, title, scores)...)
	if e.site {
		ev = append(ev, siteScores(title, desc, hints, scores)...)
	} else {
		ev = append(ev, workScores(in, scores)...)
		format := distributionKind(in)
		if format != "" {
			// A specific artifact (e.g. an OS image) supersedes a generic
			// software feed. Don't let extension guesses erase an explicit game or course.
			const formatWeight = 12.0
			scores[format] += formatWeight
			ev = append(ev, Evidence{format, "file", "发行文件类型", formatWeight})
		}
		// Publisher manifest types disambiguate e.g. installation images from video.
		if cat, ok := strings.CutPrefix(in.UpstreamType, "release:"); ok {
			switch cat {
			case "paper", "software", "book", "audiobook", "document", "sourcecode", "course", "game", "pcgame", "mobilegame", "video", "music", "dataset":
				// Installer suffixes and OS names describe the platform of a game.
				// They must not collectively outvote the game's release catalogue.
				const releaseWeight = 5.0
				if format != "" {
					cat = format
				}
				scores[cat] += releaseWeight
				ev = append(ev, Evidence{cat, "upstream_type", in.UpstreamType, releaseWeight})
			}
		}
		if sub := publisherSubject(in); sub != "" && e.parent[sub] != "" {
			scores[sub] += 2.5
			ev = append(ev, Evidence{sub, "catalogue", "发布目录与主题", 2.5})
		}
		structural := in
		structural.Title = title
		ev = append(ev, featureScores(structural, scores)...)
		for _, v := range files.evidence() {
			// A container describes the medium, not the subject of a lesson or audiobook.
			if (v.Category == "music" || v.Category == "video") && (scores["course"] >= Threshold || scores["audiobook"] >= Threshold) {
				continue
			}
			scores[v.Category] += v.Score
			ev = append(ev, v)
		}
	}
	// Short names such as "old" or "sleep" collide with publication
	// titles. A name match is not scholarly evidence. For DHT metadata
	// in particular, require the content to support its own subject.
	if in.LibraryCategory != "" && in.LibraryCategory != Uncategorized && in.LibraryCategory != "paper" && !in.NativeDHT {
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
	// Only fall back to a format if no subject has convincing evidence.
	// Never label a whole archive from an ancillary PDF or album cover.
	if !e.site && res.Category == Uncategorized && (len(ranked) == 0 || ranked[0].v < Threshold) {
		share := files.Shares
		category, reason := "", ""
		switch {
		case share["pdf"] >= 0.95 && ext(strings.TrimSuffix(title, ".torrent")) == "pdf":
			category, reason = "document", "PDF 文档"
		case share["jpg"]+share["jpeg"]+share["png"]+share["webp"]+share["avif"] >= 0.95 && (files.PayloadCount >= 5 || (in.Profile != nil && len(in.Files) >= 5)):
			category, reason = "material", "图片集"
		case in.Profile != nil && share["mp4"]+share["mkv"]+share["webm"]+share["mov"] >= 0.65:
			category, reason = "video", "视频主体"
		}
		if category != "" {
			res.Category, res.BestGuess, res.Confidence = category, category, 0.7
			res.Scores[category] = 0.7
			res.Evidence = append(res.Evidence, Evidence{category, "files", reason, 0.7})
		}
	}
	// Explicit age labels outrank general site, anime and codec clues.
	// A site-derived hint may be stale after a directory correction.
	ageReason := ""
	switch {
	case !e.site && (strings.EqualFold(in.UpstreamType, "xxx") || strings.EqualFold(in.UpstreamType, "adult")):
		ageReason = "上游成人分类"
	case catalog:
		ageReason = "成人影视发行编号"
	case ageLabel:
		ageReason = "成人内容标识"
	case !e.site && (hints["成人"] || hints["成人内容"] || hints["Adult"] || hints["adult"] || hints["XXX"]) && !education:
		ageReason = "来源成人分类"
	}
	if ageReason != "" {
		res.Category, res.BestGuess, res.Confidence = "adult", "adult", 1
		res.Evidence = append(res.Evidence, Evidence{"adult", "explicit", ageReason, 1})
		res.Scores["adult"] = round(res.Scores["adult"] + 1)
	}
	res.Adult = res.Category == "adult"
	if e.site {
		return res
	}
	sec := res.Category
	if p := e.parent[sec]; p != "" {
		sec = p
	}
	tags := in
	if files.Representative != "" && !goKit.MatchString(in.Title) {
		tags.Title += " " + files.Representative
	}
	res.Tags = TagsFor(tags, sec)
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
		{"便携", "便携版"}, {"中文版", "中文版"}, {"蓝光", "蓝光"}, {"remux", "REMUX"},
	}
)

// Genres and Regions are the facet vocabularies (题材 / 地区) shown on category pages.
var Genres = []string{"剧情", "喜剧", "动作", "爱情", "科幻", "悬疑", "惊悚", "恐怖", "犯罪", "战争", "历史", "古装", "武侠", "奇幻",
	"冒险", "家庭", "传记", "音乐", "歌舞", "运动", "灾难", "动画", "青春", "都市", "校园", "谍战", "仙侠", "玄幻", "穿越", "甜宠", "职场", "西部", "纪录"}

var Regions = []string{"大陆", "香港", "台湾", "美国", "英国", "日本", "韩国", "泰国", "印度", "法国", "德国", "西班牙", "意大利", "加拿大", "澳大利亚", "俄罗斯"}

var (
	reYearLine   = regexp.MustCompile(`◎\s*年\s*代\s*((?:19|20)[0-9]{2})`)
	reGenreLine  = regexp.MustCompile(`(?:◎\s*类\s*别|(?:类型|类别|题材|分类)\s*[:：])\s*([^\n◎]{1,60})`)
	reRegionLine = regexp.MustCompile(`(?:◎\s*(?:产\s*地|国\s*家|地\s*区)|(?:产地|地区|国家)\s*[:：])\s*([^\n◎]{1,40})`)
	regionAlias  = map[string]string{"中国大陆": "大陆", "中国内地": "大陆", "内地": "大陆", "中国": "大陆", "国产": "大陆", "中国香港": "香港",
		"中国台湾": "台湾", "美国": "美国", "美剧": "美国", "英剧": "英国", "韩剧": "韩国", "日剧": "日本", "港剧": "香港", "台剧": "台湾", "泰剧": "泰国"}
	// title words that name a region by themselves
	regionTitle = []string{"国产剧", "美剧", "韩剧", "日剧", "港剧", "台剧", "泰剧", "英剧"}
)

// Tags extracts conservative descriptive tags: resolution, year, packaging, and for works the
// genres and production region a page states (e.g. "◎类别 剧情/爱情", "◎产地 中国大陆").
func Tags(in Input) []string {
	t := textsearch.Normalize(in.Title)
	desc := textsearch.Normalize(in.Description)
	if len(desc) > 4000 {
		desc = desc[:4000]
	}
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
	} else if m := reYearLine.FindStringSubmatch(desc); m != nil {
		add(m[1])
	}
	for _, r := range tagRule {
		if strings.Contains(t, r.needle) {
			add(r.tag)
		}
	}
	// genres: the stated genre line, else genre words in the title
	genreText := t
	if m := reGenreLine.FindStringSubmatch(desc); m != nil {
		genreText = m[1]
	}
	ng := 0
	for _, g := range Genres {
		if ng < 3 && strings.Contains(genreText, g) {
			add(g)
			ng++
		}
	}
	// region: the stated origin line, else a region word in the title
	region := ""
	if m := reRegionLine.FindStringSubmatch(desc); m != nil {
		first := strings.FieldsFunc(m[1], func(r rune) bool { return r == '/' || r == ' ' || r == ',' || r == '、' || r == '|' })
		if len(first) > 0 {
			region = first[0]
		}
	} else {
		for _, w := range regionTitle {
			if strings.Contains(t, w) {
				region = w
				break
			}
		}
	}
	if a, ok := regionAlias[region]; ok {
		region = a
	}
	for _, r := range Regions {
		if region == r {
			add(r)
			break
		}
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

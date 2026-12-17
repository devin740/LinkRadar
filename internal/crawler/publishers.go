package crawler

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// One set of first-party directories for every deployment. A locale change
// only changes browsing, never the set of publishers contacted by a worker.
var editions = []struct{ code, iso3, name string }{
	{"en", "eng", "English"}, {"ja", "jpn", "Japanese"}, {"ko", "kor", "Korean"},
	{"de", "deu", "German"}, {"es", "spa", "Spanish"}, {"fr", "fra", "French"},
	{"pt", "por", "Portuguese"}, {"it", "ita", "Italian"}, {"ru", "rus", "Russian"},
	{"th", "tha", "Thai"}, {"zh", "cmn", "Chinese"},
}

var publisherPages = func() []string {
	pages := []string{
		"https://archlinux.org/download/",
		"https://cdimage.debian.org/debian-cd/current/amd64/bt-cd/",
		"https://cdimage.debian.org/debian-cd/current/arm64/bt-cd/",
		"https://cdimage.ubuntu.com/kubuntu/releases/24.04/release/",
		"https://cdimage.ubuntu.com/releases/24.04/release/",
		"https://releases.ubuntu.com/24.04/",
		"https://www.manythings.org/anki/",
		"https://github.com/naver/bergen/blob/main/scripts/xprovence/readme.md",
		"https://github.com/longshangbang/UnrealText/blob/master/ReleaseNote.md",
		"https://github.com/indobenchmark/indonlu",
		"https://github.com/ai4bharat/IndicTrans2",
		"https://github.com/EleanorJiang/BlonDe",
		"https://github.com/esdurmus/Wikilingua",
		"https://github.com/xu1998hz/SEScore2",
		"https://github.com/MarvNC/yomitan-dictionaries",
		"https://www.openslr.org/12/", "https://www.openslr.org/94/",
		"https://data.statmt.org/cc-100/",
	}
	for _, e := range editions {
		pages = append(pages, "https://dumps.wikimedia.org/"+e.code+"wiki/latest/", "https://downloads.tatoeba.org/exports/per_language/"+e.iso3+"/")
	}
	for _, project := range strings.Fields("wikisource wikibooks wikiquote wiktionary wikivoyage wikiversity") {
		for _, e := range editions {
			pages = append(pages, "https://dumps.wikimedia.org/"+e.code+project+"/latest/")
		}
	}
	for _, project := range strings.Fields("wikipedia wikisource wikibooks wiktionary wikiquote wikivoyage wikiversity ted khanacademy gutenberg") {
		pages = append(pages, "https://lb.download.kiwix.org/zim/"+project+"/")
	}
	for _, r := range releasePages {
		if !slices.Contains(pages, r.page) {
			pages = append(pages, r.page)
		}
	}
	return pages
}()

var wikiArticle = regexp.MustCompile(`^([a-z]{2})(?:wiki(?:books|source|quote|voyage|versity)?|wiktionary)-latest-(?:pages-articles(?:-multistream)?\.xml\.bz2|all-titles-in-ns0\.gz|pages-meta-current\.xml\.bz2)$`)
var kiwixEdition = regexp.MustCompile(`^[a-z0-9-]+_([a-z]{2})_.+\.zim$`)

var sentencePair = regexp.MustCompile(`^([a-z]{3})-eng\.zip$`)

func pairedLanguage(file string) string {
	m := sentencePair.FindStringSubmatch(file)
	if m == nil {
		return ""
	}
	if m[1] == "cmn" {
		return "zh"
	}
	tag, err := language.Parse(m[1])
	if err != nil {
		return ""
	}
	b, _, _ := tag.Raw()
	return b.String()
}

// Keep complete editions ahead of shards, indexes and administrative data.
// The same global page cap still applies. On alphabetical Kiwix mirrors take
// one (latest) file per supported language before filling remaining slots.
func publisherLinks(base *url.URL, found []linkid.Found) []linkid.Found {
	if base == nil {
		return found
	}
	host := base.Hostname()
	kiwi := (host == "lb.download.kiwix.org" || host == "download.kiwix.org") && strings.HasPrefix(base.Path, "/zim/")
	wiki := host == "dumps.wikimedia.org" && strings.HasSuffix(base.Path, "/latest/")
	tatoeba := host == "downloads.tatoeba.org" && strings.HasPrefix(base.Path, "/exports/per_language/")
	paired := host == "www.manythings.org" && base.Path == "/anki/"
	if !kiwi && !wiki && !tatoeba && !paired {
		return found
	}
	best := map[string]int{}
	out := found[:0]
	for _, f := range found {
		if f.Link.Provider == linkid.Direct {
			name := linkid.FileName(f.Link)
			if wiki && !wikiArticle.MatchString(name) {
				continue
			}
			if tatoeba && !(strings.HasSuffix(name, "_sentences.tsv.bz2") || strings.HasSuffix(name, "_sentences_CC0.tsv.bz2") || strings.HasSuffix(name, "_sentences_with_audio.tsv.bz2")) {
				continue
			}
			f.Label, f.RowTitle = name, ""
			if paired {
				if code := pairedLanguage(name); code != "" {
					best[code] = len(out)
				}
			}
			if kiwi {
				if m := kiwixEdition.FindStringSubmatch(name); m != nil {
					if i, ok := best[m[1]]; !ok || name > out[i].Label {
						best[m[1]] = len(out)
					}
				}
			}
		}
		out = append(out, f)
	}
	if len(best) > 0 {
		first := make([]linkid.Found, 0, len(out))
		promoted := map[int]bool{}
		for _, e := range editions {
			if i, ok := best[e.code]; ok {
				first = append(first, out[i])
				promoted[i] = true
			}
		}
		for i, f := range out {
			if !promoted[i] {
				first = append(first, f)
			}
		}
		return first
	}
	return out
}

// Only a language attached to the file itself is resource evidence.
func publisherLanguage(f linkid.Found) string {
	if f.Link.Provider != linkid.Direct {
		return ""
	}
	u, err := url.Parse(f.Link.Canonical)
	if err != nil {
		return ""
	}
	name := linkid.FileName(f.Link)
	switch u.Hostname() {
	case "www.manythings.org":
		if strings.HasPrefix(u.Path, "/anki/") {
			return pairedLanguage(name)
		}
	case "dumps.wikimedia.org":
		if m := wikiArticle.FindStringSubmatch(name); m != nil {
			return m[1]
		}
	case "download.kiwix.org", "lb.download.kiwix.org":
		if m := kiwixEdition.FindStringSubmatch(name); m != nil {
			return m[1]
		}
	case "downloads.tatoeba.org":
		for _, e := range editions {
			if strings.HasPrefix(u.Path, "/exports/per_language/"+e.iso3+"/"+e.iso3+"_sentences") {
				return e.code
			}
		}
	case "dl.fbaipublicfiles.com":
		for _, e := range editions {
			if strings.HasPrefix(name, "mls_"+strings.ToLower(e.name)+".") {
				return e.code
			}
		}
	case "data.statmt.org":
		for _, e := range editions {
			if u.Path == "/cc-100/"+e.code+".txt.xz" {
				return e.code
			}
		}
	}
	return ""
}

func publisherItem(f linkid.Found, code string) (string, ingest.Meta) {
	title := linkid.FileName(f.Link)
	if sentencePair.MatchString(title) {
		name := display.Languages(language.English).Name(language.Make(code))
		if name == "" {
			name = code
		}
		return "Tatoeba · " + name + " / English · " + title, ingest.Meta{Languages: []ingest.LanguageEvidence{
			{Aspect: "resource", Language: code, Source: "publisher_filename", Confidence: 95},
			{Aspect: "resource", Language: "en", Source: "publisher_filename", Confidence: 95},
		}}
	}
	for _, e := range editions {
		if code != e.code {
			continue
		}
		switch {
		case strings.Contains(title, "_sentences"):
			title = "Tatoeba · " + e.name + " · " + title
		case strings.HasPrefix(title, "mls_"):
			title = "Multilingual LibriSpeech · " + e.name + " · " + title
		case strings.HasSuffix(title, ".txt.xz"):
			title = "CC-100 · " + e.name + " · " + title
		}
	}
	return title, ingest.Meta{Languages: []ingest.LanguageEvidence{{Aspect: "resource", Language: code, Source: "publisher_filename", Confidence: 95}}}
}

var publisherSet = func() map[string]bool {
	m := make(map[string]bool)
	for _, raw := range publisherPages {
		m[Normalize(nil, raw)] = true
	}
	return m
}()

// Kiwix publishes a short text magnet next to some archives. Only collection
// uses this route. The shared probe enforces robots, throttling, no redirects,
// response size and the existing two-request budget. Never invent infohashes.
func addKiwixMagnets(base *url.URL, items []ingest.Candidate, probe attachmentProbe, day int) {
	if probe == nil || base == nil || base.Scheme != "https" || base.Host != "lb.download.kiwix.org" || !strings.HasPrefix(base.Path, "/zim/") || len(items) == 0 {
		return
	}
	// The directory puts one archive per supported language first.
	n := min(len(items), len(editions))
	start := (2*day + len(base.Path)) % n
	for i := 0; i < min(n, 2); i++ {
		item := &items[(start+i)%n]
		if len(item.Links) != 1 {
			continue
		}
		u, err := url.Parse(item.Links[0].URI)
		if err != nil || u.Host != base.Host || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, base.Path) {
			continue
		}
		file := strings.TrimPrefix(u.Path, base.Path)
		if strings.Contains(file, "/") || !kiwixEdition.MatchString(file) {
			continue
		}
		u.Path += ".magnet"
		res := probe(u)
		if res == nil || res.Status != 200 || len(res.Body) > 4096 || !strings.HasPrefix(strings.ToLower(res.ContentType), "text/plain") {
			continue
		}
		uri := strings.TrimSpace(string(res.Body))
		m, err := linkid.ParseMagnet(uri)
		if err != nil || m.DisplayName != file || strings.ContainsAny(uri, "\r\n") {
			continue
		}
		item.Links = append(item.Links, ingest.CandidateLink{URI: uri, Label: file, Evidence: "crawler_publisher_magnet"})
	}
}

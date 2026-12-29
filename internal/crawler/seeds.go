package crawler

import (
	"net/url"
	"strings"
	"time"
)

// Both engines use the same roots and publisher feeds. Each applies its own extraction rules.
var DefaultSeeds = append([]string(nil), publisherPages...)
var seedLanguages = map[string]string{"curl.se": "en", "python.org": "en", "sqlite.org": "en"}

func hostLanguage(host, observed string) string {
	base, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(observed), "_", "-"), "-")
	if base != "" && base != "und" {
		return base
	}
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if code := seedLanguages[host]; code != "" {
		return code
	}
	first, rest, _ := strings.Cut(host, ".")
	switch rest {
	case "wikipedia.org", "wikibooks.org", "wikisource.org", "wikiversity.org", "wikimedia.org", "wiktionary.org", "wikivoyage.org", "wikiquote.org":
		if len(first) == 2 || len(first) == 3 {
			return first
		}
	}
	suffix := host[strings.LastIndexByte(host, '.')+1:]
	switch suffix {
	case "cn", "tw", "hk":
		return "zh"
	case "kr":
		return "ko"
	case "jp":
		return "ja"
	case "uk", "au", "nz", "us", "ie", "edu":
		return "en"
	case "br":
		return "pt"
	case "at":
		return "de"
	case "de", "fr", "es", "it", "pt", "ru", "th":
		return suffix
	}
	return ""
}

func (c Config) preferred(host, observed string) bool {
	return c.PreferredLanguage != "" && hostLanguage(host, observed) == c.PreferredLanguage
}

func seedLanguage(u *url.URL) string {
	// Classify an edition for scheduling only. Never infer the language
	// of a downloadable resource from the domain or translated interface.
	switch u.Hostname() {
	case "doaj.org", "zh.d2l.ai", "www.yearbook.gov.hk":
		return "zh"
	case "api.github.com":
		if strings.Contains(u.Path, "/hello-algo/") || strings.Contains(u.Path, "-zh/") {
			return "zh"
		}
	case "api.archives-ouvertes.fr":
		_, lang, _ := strings.Cut(u.Query().Get("q"), "language_s:")
		return lang
	case "www.ebi.ac.uk":
		return paperLanguages[rawLanguage(u.Query().Get("query"))]
	case "search.worldbank.org":
		return spoken[u.Query().Get("lang_exact")]
	case "store.steampowered.com":
		if u.Query().Get("supportedlang") == "schinese" {
			return "zh"
		}
	case "docs.blender.org":
		if parts := strings.Split(u.Path, "/"); len(parts) > 2 {
			lang, _, _ := strings.Cut(parts[2], "-")
			return lang
		}
	case "docs.python.org", "www.storybookscanada.ca":
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) > 1 {
			locale := parts[0]
			if locale == "stories" {
				locale = parts[1]
			}
			if code, _, _ := strings.Cut(locale, "-"); len(code) == 2 {
				return code
			}
			if locale == "3" {
				return "en"
			}
		}
	case "dumps.wikimedia.org", "downloads.tatoeba.org":
		for _, ed := range editions {
			if strings.HasPrefix(u.Path, "/"+ed.code+"wiki") || strings.HasSuffix(u.Path, "/"+ed.iso3+"/") {
				return ed.code
			}
		}
	}
	return hostLanguage(u.Hostname(), "")
}

func (c Config) preferredSeed(u *url.URL) bool {
	return c.PreferredLanguage != "" && seedLanguage(u) == c.PreferredLanguage
}

// SeedLanguageCounts reports entry URLs, not a count of independent hosts.
func (c Config) SeedLanguageCounts(observed map[string]string) map[string]int {
	counts := map[string]int{}
	for _, raw := range c.AllSeeds() {
		code := ""
		if u, err := url.Parse(raw); err == nil {
			code = seedLanguage(u)
			// Preserve explicit path and subdomain editions. For general
			// entries prefer the observed homepage to the domain hint.
			key := HostKey(u)
			if code == "" || code == hostLanguage(key, "") {
				code = hostLanguage(key, observed[key])
			}
		}
		if code == "" {
			code = "und"
		}
		counts[code]++
	}
	return counts
}

const RotationHours = 7 * 24
const ManagedSeedLimit = 2000

func (c Config) seedsAt(now time.Time) []string {
	seeds := c.CustomSeeds()
	// Every administrator-managed list fits the admission query. Only
	// oversized legacy inventories need the weekly rotation.
	if len(seeds) > ManagedSeedLimit {
		i := int(now.UTC().Unix() / 3600 % RotationHours)
		seeds = seeds[i*len(seeds)/RotationHours : (i+1)*len(seeds)/RotationHours]
	}
	if c.PreferredLanguage == "" {
		return seeds
	}
	// Spread each class through the bounded admission window. Keep
	// English present even if the selected language has a large backlog.
	var chosen, english, other []string
	for _, raw := range seeds {
		u, err := url.Parse(raw)
		lang := ""
		if err == nil {
			lang = seedLanguage(u)
		}
		switch lang {
		case c.PreferredLanguage:
			chosen = append(chosen, raw)
		case "en":
			english = append(english, raw)
		default:
			other = append(other, raw)
		}
	}
	out := make([]string, 0, len(seeds))
	for len(out) < len(seeds) {
		n := min(2, len(chosen))
		out = append(out, chosen[:n]...)
		chosen = chosen[n:]
		if len(english) > 0 {
			out = append(out, english[0])
			english = english[1:]
		}
		if len(other) > 0 {
			out = append(out, other[0])
			other = other[1:]
		}
	}
	return out
}

func (c Config) CustomSeeds() []string { return c.Seeds }

func concat(lists ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lists {
		for _, s := range l {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// HomepageSeed distinguishes generic homepage checks from pages that
// have an explicit catalogue reader, including readers installed at "/".
func HomepageSeed(raw string) bool {
	return isSiteRoot[raw] && worldIndexes[raw] == nil && publicIndexes[raw] == nil
}

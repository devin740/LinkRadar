package codecat

import (
	"github.com/devin740/LinkRadar/internal/textsearch"
	"net/url"
	"strings"
)

type platformTags struct {
	Key   string
	Terms []string
}

var Platforms = []platformTags{
	{"Windows", []string{"windows", "win32", "winui", "windows-10", "windows-11", "windows-desktop"}},
	{"macOS", []string{"macos", "osx", "mac", "macos-app", "macosx"}},
	{"Linux", []string{"linux", "linux-desktop", "ubuntu", "debian", "linux-app"}},
	{"Android", []string{"android", "android-app", "android-library", "android-studio"}},
	{"iOS", []string{"ios", "iphone", "ios-app", "ipados", "ios-swift"}},
	{"HarmonyOS", []string{"harmonyos", "openharmony", "harmonyos-next"}},
	{"Web", []string{"web", "web-app", "webapp", "pwa", "web-application", "web-based"}},
	{"Extensions", []string{"browser-extension", "chrome-extension", "firefox-extension", "webextension", "edge-extension", "safari-extension"}},
}

// DirectoryFilters is shared by the public web directory and desktop API.
// arg binds request values to the caller's statement, including pagination.
func DirectoryFilters(cat, language, target, topic, q string, arg func(any) string) ([]string, string) {
	filters := []string{"NOT r.is_fork"}
	if cat != "" {
		filters = append(filters, "r.cat_path @> ARRAY["+arg(cat)+"]::text[]")
	}
	if language != "" {
		filters = append(filters, "r.language="+arg(language))
	}
	var platform string
	for _, p := range Platforms {
		if p.Key == target {
			platform = p.Key
			filters = append(filters, "r.topics && "+arg(p.Terms)+"::text[]")
		}
	}
	topic = strings.TrimSpace(topic)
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
	return filters, platform
}

// WeeklyStarGains uses only intervals fully observed in the rolling window.
// Both clients rank by net change (including losses), not the last cached sample.
const WeeklyStarGains = `SELECT repo_id,sum(delta) gain FROM repo_star_steps
 WHERE prior_day>=current_date-7 AND day<=current_date
 GROUP BY repo_id HAVING sum(delta)>0`

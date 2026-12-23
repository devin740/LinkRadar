package crawler

import "strings"

var releasePages = []struct{ terms, page string }{
	{"python", "https://www.python.org/downloads/source/"},
	{"curl", "https://curl.se/download.html"},
	{"sqlite", "https://www.sqlite.org/download.html"},
}

// ReleasePages returns at most one fixed page per host for a given topic.
// No part of the submitted text becomes a URL, parameter, or request header.
func ReleasePages(kw string) []string {
	key := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(kw))
	var pages []string
	for _, r := range releasePages {
		for _, term := range strings.Fields(r.terms) {
			if strings.Contains(key, term) {
				pages = append(pages, r.page)
				break
			}
		}
	}
	return pages
}

package textsearch

import (
	"regexp"
	"strings"
)

// Filters keeps phrase and exclusion syntax local. An embedded hyphen in
// "web-dl" is a separator, not the start of an exclusion.
type Filters struct {
	Keywords         string
	Phrases, Exclude []string
}

func (f Filters) Advanced() bool { return len(f.Phrases)+len(f.Exclude) > 0 }

var queryPart = regexp.MustCompile(`(^|\s)(-?)(?:"([^"]+)"|(\S+))`)

// A dash before a closing bracket or a second dash is part of the
// release title. In particular, "-」「..." must not exclude the artist.
var titleSeparator = regexp.MustCompile(`^[-\p{Pe}\p{Pf}]`)

func ParseFilters(q string) Filters {
	var out Filters
	q = strings.NewReplacer("“", "\"", "”", "\"", "　", " ").Replace(q)
	var words []string
	for _, m := range queryPart.FindAllStringSubmatch(q, -1) {
		word := strings.TrimSpace(m[3] + m[4])
		if word == "" {
			continue
		}
		switch {
		case m[2] == "-" && m[3] == "" && titleSeparator.MatchString(word):
			words = append(words, "-"+word)
		case m[2] == "-":
			out.Exclude = append(out.Exclude, Normalize(word))
		default:
			if m[3] != "" {
				out.Phrases = append(out.Phrases, Normalize(word))
			}
			words = append(words, word)
		}
	}
	out.Keywords = strings.Join(words, " ")
	return out
}

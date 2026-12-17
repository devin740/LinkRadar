// Package textsearch implements a dependency-free mixed Chinese/English tokenizer used to
// build PostgreSQL tsvectors (via array_to_tsvector) and tsqueries.
//
// Stock PostgreSQL has no Chinese word segmentation and its default parser behaviour for CJK
// depends on the database locale. Instead of relying on that, CJK runs are indexed as
// overlapping bigrams plus unigrams (the CJK-bigram approach used by Lucene's CJKAnalyzer),
// and Latin/digit runs as lower-cased words. Queries use the same tokenizer, so the
// behaviour is identical regardless of server locale.
package textsearch

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"
)

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) || unicode.Is(unicode.Thai, r)
}

func isWord(r rune) bool {
	return (unicode.IsLetter(r) || unicode.IsDigit(r)) && !isCJK(r)
}

// Normalize folds width (全角→半角), applies NFKC and lower-cases.
func Normalize(s string) string {
	s = width.Fold.String(s)
	s = norm.NFKC.String(s)
	return strings.ToLower(s)
}

type run struct {
	cjk   bool
	runes []rune
}

func runs(s string) []run {
	var out []run
	var cur *run
	for _, r := range Normalize(s) {
		switch {
		case isCJK(r):
			if cur == nil || !cur.cjk {
				out = append(out, run{cjk: true})
				cur = &out[len(out)-1]
			}
			cur.runes = append(cur.runes, r)
		case isWord(r):
			if cur == nil || cur.cjk {
				out = append(out, run{cjk: false})
				cur = &out[len(out)-1]
			}
			cur.runes = append(cur.runes, r)
		default:
			cur = nil
		}
	}
	return out
}

// DocTokens returns index tokens: CJK unigrams+bigrams and Latin words (max 64 runes).
func DocTokens(s string) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(t string) {
		if t == "" {
			return
		}
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	for _, r := range runs(s) {
		if r.cjk {
			for i := range r.runes {
				add(string(r.runes[i : i+1]))
				if i+1 < len(r.runes) {
					add(string(r.runes[i : i+2]))
				}
			}
			continue
		}
		if len(r.runes) <= 64 {
			word := string(r.runes)
			add(word)
			add(foldLetters(word))
			if strings.ContainsAny(word, "äöüß") {
				add(strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(word))
			}
			// Compound boundaries common in German metadata, without stemming identifiers.
			for _, suffix := range []string{"sdaten", "sdokumentation", "sbuch", "sarchiv"} {
				if len(word) > len(suffix)+3 && strings.HasSuffix(word, suffix) {
					add(strings.TrimSuffix(word, suffix))
					add(suffix[1:])
				}
			}
		}
		// Split letter/digit boundaries too ("s01e02" -> "s", "01", "e", "02", "x264" -> "x", "264")
		for _, part := range splitAlphaNum(r.runes) {
			if len(part) >= 2 {
				add(part)
			}
		}
	}
	return out
}

func splitAlphaNum(rs []rune) []string {
	var out []string
	start := 0
	for i := 1; i <= len(rs); i++ {
		if i == len(rs) || unicode.IsDigit(rs[i]) != unicode.IsDigit(rs[i-1]) {
			if start > 0 || i < len(rs) {
				out = append(out, string(rs[start:i]))
			}
			start = i
		}
	}
	return out
}

// Query is a parsed user query.
type Query struct {
	Terms  []string // all terms must match (AND)
	Prefix string   // last Latin term, matched as prefix
}

// ParseQuery tokenizes user input. CJK runs of length>=2 become bigrams (AND), single
// CJK characters stay unigrams; the last Latin word is a prefix match.
func ParseQuery(q string) Query {
	var res Query
	rs := runs(q)
	seen := map[string]struct{}{}
	add := func(t string) {
		if _, ok := seen[t]; ok || t == "" {
			return
		}
		seen[t] = struct{}{}
		res.Terms = append(res.Terms, t)
	}
	for i, r := range rs {
		if r.cjk {
			if len(r.runes) == 1 {
				word := string(r.runes)
				add(word)
				add(foldLetters(word))
				if strings.ContainsAny(word, "äöüß") {
					add(strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(word))
				}
				// Compound boundaries common in German metadata, without stemming identifiers.
				for _, suffix := range []string{"sdaten", "sdokumentation", "sbuch", "sarchiv"} {
					if len(word) > len(suffix)+3 && strings.HasSuffix(word, suffix) {
						add(strings.TrimSuffix(word, suffix))
						add(suffix[1:])
					}
				}
				continue
			}
			for j := 0; j+1 < len(r.runes); j++ {
				add(string(r.runes[j : j+2]))
			}
			continue
		}
		w := string(r.runes)
		if i == len(rs)-1 {
			res.Prefix = w
			continue
		}
		add(w)
	}
	return res
}

// Empty reports whether the query has no searchable terms.
func (q Query) Empty() bool { return len(q.Terms) == 0 && q.Prefix == "" }

// TSQuery renders the query in PostgreSQL tsquery literal syntax with quoted lexemes,
// to be passed as a parameter and cast with ::tsquery (no parser/locale involvement).
func (q Query) TSQuery() string {
	var parts []string
	for _, t := range q.Terms {
		parts = append(parts, quoteLexeme(t))
	}
	if q.Prefix != "" {
		parts = append(parts, quoteLexeme(q.Prefix)+":*")
	}
	return strings.Join(parts, " & ")
}

func quoteLexeme(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `''`)
	return "'" + s + "'"
}

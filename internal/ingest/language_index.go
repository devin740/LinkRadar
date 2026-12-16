package ingest

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5/pgxpool"
)

var explicitLanguages = []struct {
	code string
	re   *regexp.Regexp
}{
	{"zh", regexp.MustCompile(`(?i)简体中文|繁體中文|中文版|国语配音|中文配音|中文原版|\bmandarin\b`)},
	{"en", regexp.MustCompile(`(?i)英文原版|英语配音|英文版|英语原声|\benglish (edition|audio|version)\b`)},
	{"ja", regexp.MustCompile(`(?i)日语原声|日文版|日本語版|日语配音|\bjapanese (edition|audio|version)\b`)},
	{"ko", regexp.MustCompile(`韩语原声|韩文版|한국어판`)},
}

// Short book titles are below the prose detector's confidence threshold.
// Require two distinct clues and leave ties (e.g. shared Romance words) unknown.
var titleWords = map[string][]string{
	"en": strings.Fields("the for and with of from into your how guide manual introduction handbook tutorial edition beginners about book learning advanced to in developer user programming"),
	"fr": strings.Fields("le les une des du pour avec dans sur aux guide pratique français française manuel cours programmation apprentissage"),
	"de": strings.Fields("der die das ein eine für und mit im des zur zum auf von einführung handbuch grundlagen programmierung anfänger"),
	"es": strings.Fields("el la los las una para con del en sobre guía español española introducción programación aprendizaje práctico práctica"),
	"it": strings.Fields("il gli della delle alla per con nel sulla italiano italiana guida introduzione programmazione apprendimento pratico pratica"),
	"pt": strings.Fields("os uma para com dos das do da em no na português portuguesa guia introdução programação aprendizagem prático prática"),
}

func shortTitleLanguage(title string) string {
	words := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) }) {
		words[word] = true
	}
	best, lang := 1, ""
	for code, hints := range titleWords {
		score := 0
		for _, w := range hints {
			if words[w] {
				score++
			}
		}
		if score > best {
			best, lang = score, code
		} else if score == best {
			lang = ""
		}
	}
	return lang
}

var zhClues = regexp.MustCompile(`中文|简体|简中|简繁|繁中|国语|教程|入门|全集|电影|电子书|学习|小说|数据|课程|实战|指南|基础|汉化|語音包`)

// Retrieval evidence only. Never infer a file's language from the page,
// download platform, user's locale, or the presence of translated subtitles.
func languageCodes(title string, m Meta) []string {
	out := []string{}
	add := func(code string) {
		code, _, _ = strings.Cut(strings.ToLower(code), "-")
		if len(code) == 2 && code[0] >= 'a' && code[0] <= 'z' && code[1] >= 'a' && code[1] <= 'z' && !slices.Contains(out, code) && len(out) < 32 {
			out = append(out, code)
		}
	}
	for _, e := range m.Languages {
		if e.Aspect == "resource" || e.Aspect == "audio" {
			add(e.Language)
		}
	}
	for _, tag := range languageTag.FindAllStringSubmatch(title, 12) {
		if strings.EqualFold(tag[1], "language") || strings.EqualFold(tag[1], "audio") {
			add(tag[2])
		}
	}
	for _, v := range explicitLanguages {
		if v.re.MatchString(title) {
			add(v.code)
		}
	}
	if len(out) == 0 {
		// No explicit evidence. A useful title is a weaker, searchable signal.
		var han, kana, hangul, thai, cyrillic, latin int
		for _, r := range title {
			switch {
			case unicode.In(r, unicode.Hiragana, unicode.Katakana):
				kana++
			case unicode.Is(unicode.Han, r):
				han++
			case unicode.Is(unicode.Hangul, r):
				hangul++
			case unicode.Is(unicode.Thai, r):
				thai++
			case unicode.Is(unicode.Cyrillic, r):
				cyrillic++
			case unicode.Is(unicode.Latin, r):
				latin++
			}
		}
		if kana > 0 {
			add("ja")
		}
		if hangul >= 2 {
			add("ko")
		}
		if thai >= 3 {
			add("th")
		}
		if han > 0 && kana == 0 && hangul == 0 && (han >= 5 || zhClues.MatchString(title)) {
			add("zh")
		}
		if len(out) == 0 {
			add(m.TitleLanguage)
			if len(out) == 0 {
				add(textsearch.ProseLanguage(title))
			}
			if len(out) == 0 && cyrillic >= 4 && !strings.ContainsAny(title, "іІїЇєЄґҐўЎ") {
				add("ru")
			}
			if len(out) == 0 && latin >= 9 {
				add(shortTitleLanguage(title))
			}
		}
	}
	slices.Sort(out)
	return out
}

// Backfill only missing rows. The normal ingestion transaction wins any race.
// Keep the working set bounded and avoid updates to large resources JSON.
func IndexLanguages(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	var last, total int64
	for {
		rows, err := pool.Query(ctx, `SELECT r.id,r.title,coalesce(meta->>'title_language',''),coalesce(meta->'languages','[]')
    FROM resources r LEFT JOIN resource_languages a ON a.resource_id=r.id
    WHERE r.id>$1 AND a.resource_id IS NULL ORDER BY r.id LIMIT 1500`, last)
		if err != nil {
			return total, err
		}
		var ids []int64
		var codes []string
		for rows.Next() {
			var title string
			var m Meta
			if err := rows.Scan(&last, &title, &m.TitleLanguage, &m.Languages); err != nil {
				rows.Close()
				return total, err
			}
			ids = append(ids, last)
			codes = append(codes, strings.Join(languageCodes(title, m), ","))
		}
		rows.Close()
		if rows.Err() != nil || len(ids) == 0 {
			return total, rows.Err()
		}
		n, err := pool.Exec(ctx, `INSERT INTO resource_languages SELECT x.id,string_to_array(x.val,',')
   FROM unnest($1::bigint[],$2::text[]) x(id,val) JOIN resources r ON r.id=x.id ON CONFLICT DO NOTHING`, ids, codes)
		if err != nil {
			return total, err
		}
		total += n.RowsAffected()
	}
}

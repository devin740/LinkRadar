package ingest

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/devin740/LinkRadar/internal/classify"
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
	{"ko", regexp.MustCompile(`(?i)韩语原声|韩文版|한국어판|korean (audio|edition|version)`)},
	{"fr", regexp.MustCompile(`(?i)法语版|法文版|édition française|version française|french (audio|edition|version)`)},
	{"de", regexp.MustCompile(`(?i)德语版|德文版|deutsche (ausgabe|fassung)|german (audio|edition|version)`)},
	{"it", regexp.MustCompile(`(?i)意大利语版|edizione italiana|italian (audio|edition|version)`)},
	{"es", regexp.MustCompile(`(?i)西班牙语版|edición en español|spanish (audio|edition|version)`)},
	{"ru", regexp.MustCompile(`(?i)俄语版|俄文版|русская версия|russian (audio|edition|version)`)},
	{"pt", regexp.MustCompile(`(?i)葡萄牙语版|edição em português|portuguese (audio|edition|version)`)},
	{"th", regexp.MustCompile(`(?i)泰语版|ฉบับภาษาไทย|thai (audio|edition|version)`)},
}

// Short book titles are below the prose detector's confidence threshold.
// Require two distinct clues and leave ties (e.g. shared Romance words) unknown.
var titleWords = map[string][]string{
	"en": strings.Fields("the for and with of from into your how guide manual introduction handbook tutorial edition beginners about book history theory science dictionary complete modern practical world foundations course data analysis archive learning advanced to in developer user programming my his her their you our this that these those why when what where who which they are was were have has but can not before after without under over between through behind inside story last little great first only family journey adventures tales making using research thesis dissertation studies methods approach applications principles design engineering mathematics physics computing statistical statistics language economics economic microeconomics macroeconomics econometrics econometric macroeconomic microeconomic markets policy optimization algorithms nonlinear monetary financial chemistry biology algebra environmental reader reading writing explained understanding"),
	"fr": strings.Fields("le les une des du pour avec dans sur aux guide pratique français française manuel cours programmation apprentissage thèse doctorat recherche études méthodes données statistiques physique mathématiques"),
	"de": strings.Fields("der die das ein eine für und mit im des zur zum auf von wie ist was über nach aus dem den durch geschichte einführung handbuch grundlagen programmierung anfänger forschung studien methoden daten statistik physik mathematik"),
	"es": strings.Fields("el la los las una para con del en sobre guía español española que como por historia introducción programación aprendizaje práctico práctica tesis investigación estudios métodos datos estadísticas física matemáticas"),
	"it": strings.Fields("il gli della delle alla per con nel sulla italiano italiana guida introduzione programmazione apprendimento pratico pratica tesi ricerca studi metodi dati statistiche fisica matematica"),
	"pt": strings.Fields("os uma para com dos das do da em no na português portuguesa guia introdução programação aprendizagem prático prática tese pesquisa estudos métodos dados estatísticas física matemática"),
}

// ShortTitleLanguage is a weak scheduling hint. Explicit publisher evidence wins.
func ShortTitleLanguage(title string) string {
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

var zhClues = regexp.MustCompile(`中文|简体|简中|简繁|繁中|国语|教程|入门|全集|电影|电子书|学习|小说|数据|课程|实战|指南|基础|汉化|語音包|名著|解密|诗词|诗歌|散文|文集|经典|文学|名家|论文|行业|报告|简历|课件|讲义|[书语词学组诗选编题]|文學|詩詞|經典|簡歷`)

// Explicit filenames from multilingual publishers. A directory language or
// a random two-letter word in an arbitrary filename is not evidence.
var editionName = regexp.MustCompile(`(?i)\b(?:wikipedia|wiktionary|wikisource|wikibooks|wikiquote|wikivoyage|wikiversity|wikinews|wikihow|gutenberg|ted|teded|khanacademy|vikidia|wikimed|wikikids)_([a-z]{2})[_-]`)
var audioCode = regexp.MustCompile(`(?i)\b(eng|jpn|kor|rus|fra|fre|deu|ger|esp|spa|ita|por|tha|zho|chi|chs|cht|english|japanese|korean|russian|french|german|spanish|italian|portuguese|thai|chinese)[. -]+(?:aac|flac|ac3|dts|audio|dub(?:bed)?|eac3|ddp?|truehd|atmos|opus)(?:[0-9](?:[.]?[0-9])?)?\b`)
var audioPrefix = regexp.MustCompile(`(?i)\b(?:audio|dubbed|dub|voice)[. :-]+(eng|jpn|kor|rus|fra|fre|deu|ger|esp|spa|ita|por|tha|zho|chi|chs|cht|english|japanese|korean|russian|french|german|spanish|italian|portuguese|thai|chinese)\b`)
var audioNames = map[string]string{
	"english": "en", "chinese": "zh", "japanese": "ja", "korean": "ko", "french": "fr", "russian": "ru", "german": "de", "spanish": "es", "italian": "it", "portuguese": "pt", "thai": "th", "eng": "en", "jpn": "ja", "kor": "ko", "rus": "ru", "fra": "fr", "fre": "fr", "deu": "de", "ger": "de", "esp": "es", "spa": "es", "ita": "it", "por": "pt", "tha": "th", "zho": "zh", "chi": "zh", "chs": "zh", "cht": "zh"}

// A localized product listing can specify a different edition than the
// language of its catalog, e.g. "(japonais/Macintosh)" on a French page.
var platformEdition = regexp.MustCompile(`(?i)\((anglais|français|allemand|japonais|espagnol|italien|portugais|russe|chinois|coréen)/(?:macintosh|windows|dos|amiga|linux)\)\s*$`)
var catalogLanguages = map[string]string{"anglais": "en", "français": "fr", "allemand": "de", "japonais": "ja", "espagnol": "es", "italien": "it", "portugais": "pt", "russe": "ru", "chinois": "zh", "coréen": "ko"}
var textPayload = regexp.MustCompile(`(?i)\.(?:cbz|cbr|epub|pdf|mobi|azw3|fb2|djvu)(?:\.(?:zip|rar|torrent))?$`)
var translation = regexp.MustCompile(`(?i)\[(english|chinese|japanese|korean|french|german|spanish|italian|russian|portuguese|thai)\]`)
var sceneMetadata = regexp.MustCompile(`(?i)\[(?:digital|scanlation|raw|translated)\]|(?:^|[ ._-])(?:web-?dl|bluray|bdrip|remux|x26[45]|hevc)(?:$|[ ._-])`)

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
	project, export := classify.WikiExport(title)
	catalogOnly := false
	for _, e := range m.Languages {
		if e.Aspect == "catalog" && (e.Source == "opds_language" || e.Source == "dataset_catalogue") || e.Source == "publisher_filename" && e.Language == "mul" {
			catalogOnly = true
		}
		if export && e.Source == "publisher_filename" {
			continue
		}
		if e.Aspect == "resource" || e.Aspect == "audio" || e.Aspect == "journal" {
			add(e.Language)
		}
	}
	for _, tag := range languageTag.FindAllStringSubmatch(title, 12) {
		if strings.EqualFold(tag[1], "language") || strings.EqualFold(tag[1], "audio") {
			add(tag[2])
		}
	}
	if catalogOnly {
		slices.Sort(out)
		return out
	}
	if export {
		add(project)
		slices.Sort(out)
		return out
	}
	if match := editionName.FindStringSubmatch(title); match != nil {
		add(match[1])
	}
	audio := func(s string) {
		s = strings.ReplaceAll(s, "_", " ")
		for _, re := range []*regexp.Regexp{audioCode, audioPrefix} {
			for _, match := range re.FindAllStringSubmatch(s, 8) {
				add(audioNames[strings.ToLower(match[1])])
			}
		}
	}
	audio(title)
	if len(out) == 0 {
		if platform := platformEdition.FindStringSubmatch(title); platform != nil {
			add(catalogLanguages[strings.ToLower(platform[1])])
		} else if textPayload.MatchString(title) || strings.HasSuffix(strings.ToLower(title), "[digital].zip") {
			for _, m := range translation.FindAllStringSubmatch(title, 8) {
				add(audioNames[strings.ToLower(m[1])])
			}
		}
	}
	// Consider only actual media basenames. Subtitle files, directory
	// names, translated descriptions and page locale are not audio.
	if m.Upstream == "native-dht" {
		for _, f := range m.Files[:min(len(m.Files), 100)] {
			if f.Size <= 0 {
				continue
			}
			switch strings.ToLower(path.Ext(f.Path)) {
			case ".mkv", ".mp4", ".avi", ".m4v", ".webm", ".m4a", ".mp3", ".flac", ".aac", ".ac3", ".eac3", ".opus":
				audio(path.Base(f.Path))
			}
		}
	}
	for _, v := range explicitLanguages {
		if v.re.MatchString(title) {
			add(v.code)
		}
	}
	if len(out) == 0 {
		out = titleCodes(title, m.TitleLanguage)
	}
	slices.Sort(out)
	return out
}

// Detect the displayed title independently of the publication record. These
// estimates are only used for ordering and to explain the language filter.
func titleCodes(title, previous string) []string {
	out := []string{}
	add := func(code string) {
		if code = languageCode(code); code != "" && !slices.Contains(out, code) {
			out = append(out, code)
		}
	}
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
	if han > 0 && kana == 0 && hangul == 0 && (han >= 5 || (han >= 2 && zhClues.MatchString(title))) {
		add("zh")
	}
	if len(out) == 0 && sceneMetadata.MatchString(title) {
		// A detector trained on prose misreads long strings of release
		// groups and codecs. Keep explicit audio and script evidence above.
		if latin >= 9 {
			add(ShortTitleLanguage(title))
		}
		if cyrillic == 0 {
			return out
		}
	}
	if len(out) == 0 {
		if cyrillic >= 4 && strings.ContainsAny(title, "їЇєЄґҐ") {
			add("uk")
		}
		if cyrillic >= 4 && strings.ContainsAny(title, "ўЎ") {
			add("be")
		}
		if len(out) == 0 {
			add(previous)
		}
		if len(out) == 0 {
			add(textsearch.ProseLanguage(title))
		}
		if len(out) == 0 && cyrillic >= 4 && !strings.ContainsAny(title, "іІїЇєЄґҐўЎ") {
			add("ru")
		}
		if len(out) == 0 && latin >= 9 {
			add(ShortTitleLanguage(title))
		}
	}
	return out
}

// Backfill missing rows, old unknowns and project-prefixed dump names. The normal ingestion transaction wins any race.
// Keep the working set bounded and avoid updates to large resources JSON.
func IndexLanguages(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	var last, total int64
	for {
		rows, err := pool.Query(ctx, `SELECT r.id,r.title,coalesce(meta->>'title_language',''),coalesce(meta->'languages','[]'),coalesce(meta->>'upstream',''),
    CASE WHEN meta->>'upstream'='native-dht' THEN coalesce(meta->'files','[]') ELSE '[]'::jsonb END
    FROM resources r LEFT JOIN resource_languages a ON a.resource_id=r.id
    WHERE r.id>$1 AND (a.resource_id IS NULL OR (a.revision<3 AND cardinality(a.codes)=0)
      OR (a.revision<4 AND r.title ILIKE '%wik%' AND r.title ~* '^[a-z_-]{2,24}(wiki[a-z]*|wiktionary)-(latest|[0-9]{8})-')) ORDER BY r.id LIMIT 1500`, last)
		if err != nil {
			return total, err
		}
		var ids []int64
		var codes []string
		for rows.Next() {
			var title string
			var m Meta
			if err := rows.Scan(&last, &title, &m.TitleLanguage, &m.Languages, &m.Upstream, &m.Files); err != nil {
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
		n, err := pool.Exec(ctx, `INSERT INTO resource_languages(resource_id,codes) SELECT x.id,string_to_array(x.val,',')
   FROM unnest($1::bigint[],$2::text[]) x(id,val) JOIN resources r ON r.id=x.id ON CONFLICT(resource_id) DO UPDATE SET codes=excluded.codes,revision=excluded.revision
    WHERE resource_languages.revision<4`, ids, codes)
		if err != nil {
			return total, err
		}
		total += n.RowsAffected()
	}
}

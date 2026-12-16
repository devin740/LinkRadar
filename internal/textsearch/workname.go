package textsearch

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	reBookTitle  = regexp.MustCompile(`《([^》]{1,40})》`)
	reLeadTag    = regexp.MustCompile(`^\s*(\[([^\]]*)\]|【([^】]*)】)\s*`)
	reTopicCut   = regexp.MustCompile(`[\[【(（/|｜:：,，.·_\s]`)
	reSeasonTail = regexp.MustCompile(`(第[0-9一二三四五六七八九十百]+[季部]|[0-9]{4}年?|全[0-9]+集|[sS][0-9]{1,2})$`)
	reYearHead   = regexp.MustCompile(`^(19|20)[0-9]{2}年?`)
	reHasCJK     = regexp.MustCompile(`\p{Han}`)
	reLatinWord  = regexp.MustCompile(`[A-Za-z]{3,}`)
)

// genericTopic are words that name a kind of content rather than a work.
var genericTopic = map[string]bool{"电影": true, "电视剧": true, "动漫": true, "综艺": true, "纪录片": true, "短剧": true, "合集": true,
	"高清": true, "国语": true, "中字": true, "蓝光": true, "软件": true, "游戏": true, "更新": true, "完结": true,
	"其它": true, "其他": true, "其它版本": true, "其他版本": true, "全集": true, "版本": true}

// WorkName extracts the name of a work from a collected title (used to search other netdisk
// sources for the same work and to match a resource to known works in the library): "2024年剧情《某某》BD国语中字" -> "某某",
// "某某.2024.HD1080P.国语中字" -> "某某", "某某第二季[更新至10集]" -> "某某". It returns ""
// when no plausible name (2-20 characters, CJK or a real word) is found.
func WorkName(title string) string {
	t := strings.TrimSpace(title)
	if m := reBookTitle.FindStringSubmatch(t); m != nil {
		return cleanTopic(m[1])
	}
	// Leading bracket groups are usually tags ("[电视剧] 名字"); when nothing usable follows,
	// the first group itself may be the name ("【名字】1080P").
	rest, first := t, ""
	for {
		m := reLeadTag.FindStringSubmatch(rest)
		if m == nil {
			break
		}
		if first == "" {
			first = m[2] + m[3]
		}
		rest = rest[len(m[0]):]
	}
	if c := cleanTopic(rest); c != "" {
		return c
	}
	return cleanTopic(first)
}

func cleanTopic(t string) string {
	t = strings.TrimSpace(t)
	t = reYearHead.ReplaceAllString(t, "")
	if loc := reTopicCut.FindStringIndex(t); loc != nil && loc[0] > 0 {
		t = t[:loc[0]]
	}
	for i := 0; i < 2; i++ {
		t = strings.TrimSpace(reSeasonTail.ReplaceAllString(strings.TrimSpace(t), ""))
	}
	t = strings.Trim(t, " -_.:：、!！?？")
	n := len([]rune(t))
	if n < 2 || n > 20 || genericTopic[t] {
		return ""
	}
	if !reHasCJK.MatchString(t) && !reLatinWord.MatchString(t) {
		return ""
	}
	return t
}

var releaseSuffix = regexp.MustCompile(`(?i)(?:[ ._\[(\-]+(?:19\d{2}|20\d{2}|s\d{1,2}(?:e\d{1,3})?|(?:720|1080|2160)p|web[- .]?dl|blu[- .]?ray|remux|x26[45])\b|\.(?:mp[34]|m4[av]|flac|mkv|avi|mov|webm|epub|pdf|torrent)$)`)

// NameKey is for same-work voting. WorkName may be just one word of an
// English title, useful for search but unsafe as a cross-source identity.
func NameKey(title string) string {
	n := WorkName(title)
	if n == "" {
		return ""
	}
	if !reHasCJK.MatchString(n) && reLatinWord.MatchString(n) {
		full := strings.TrimSpace(Normalize(title))
		for {
			tag := reLeadTag.FindString(full)
			if tag == "" {
				break
			}
			full = full[len(tag):]
		}
		if loc := releaseSuffix.FindStringIndex(full); loc != nil {
			full = full[:loc[0]]
		}
		full = strings.Trim(full, " -_.:：、!！?？")
		// Include word boundaries. A generic first word ("there", "the",
		// "free", …) must never identify every title beginning with it.
		words := strings.FieldsFunc(full, func(r rune) bool {
			return r == '.' || r == '_' || r == ' ' || r == '\t' || r == '\n'
		})
		if len(words) > 1 {
			if len([]rune(full)) > 100 {
				return ""
			}
			return strings.Join(words, " ")
		}
	}
	return strings.Join(strings.Fields(Normalize(n)), "")
}

var sensitive = regexp.MustCompile(`(?i)(?:https?[:/]|://|www\.|magnet:|ed2k:|bt[im]h:|提取码|访问码|解压码|密[码碼]|password|passcode|access[_ -]?code|api[_ -]?key|提取[碼码]|解壓碼|bearer\s|secret|token|pwd\s*[:=]|[?&=]|(?:^|\s)[\da-f]{32,128}(?:\s|$)|[\w.-]+\.[a-z]{2,}/)`)

// SensitiveKeyword applies the same exclusion to interactive searches and
// automatically derived titles before any of the words leave this instance.
func SensitiveKeyword(s string) bool {
	return sensitive.MatchString(strings.Join(strings.Fields(Normalize(s)), " "))
}

var topicSep = regexp.MustCompile(`[._\s]+`)
var topicNoise = regexp.MustCompile(`[\[【(（/|｜:：,，·]`)

// HarvestTopic preserves words in international titles without changing the
// key used to merge, classify or vote on existing works.
func HarvestTopic(title string) string {
	if SensitiveKeyword(title) || strings.ContainsAny(title, "@\\") {
		return ""
	}
	if m := reBookTitle.FindStringSubmatch(title); m != nil {
		title = m[1]
	}
	title = strings.TrimSpace(title)
	for {
		tag := reLeadTag.FindString(title)
		if tag == "" {
			break
		}
		title = title[len(tag):]
	}
	if i := releaseSuffix.FindStringIndex(title); i != nil {
		title = title[:i[0]]
	}
	if i := topicNoise.FindStringIndex(title); i != nil {
		title = title[:i[0]]
	}
	t := strings.Trim(topicSep.ReplaceAllString(title, " "), " -!！?？")
	if reHasCJK.MatchString(t) && !strings.ContainsFunc(t, func(r rune) bool { return unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul) }) {
		return WorkName(t)
	}
	if len([]rune(t)) > 60 || len(strings.Fields(t)) > 10 {
		return ""
	}
	letters := 0
	for _, r := range t {
		if unicode.IsLetter(r) {
			letters++
			continue
		}
		if !unicode.IsDigit(r) && !unicode.IsMark(r) && !strings.ContainsRune(" -'’+", r) {
			return ""
		}
	}
	if letters < 2 || (letters < 3 && !strings.ContainsFunc(t, isCJK)) {
		return ""
	}
	return t
}

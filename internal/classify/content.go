package classify

import (
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Rating is a visibility signal, not a topic. A locked movie, for example,
// can still be excluded from the public feed without changing its category.
type Rating string

const (
	Adult     Rating = "adult"
	Sensitive Rating = "sensitive"
	Spam      Rating = "spam"
)

func (r Rating) Hidden(hideAdult bool) bool {
	return r == Spam || hideAdult && r != ""
}

var (
	inviteSpam = regexp.MustCompile(`(?:扫码|掃碼|加微(?:信)?|加群|进群|入群|私聊|关注公众号|关注公眾號).{0,12}(?:领取|領取|获取|獲取|资源|資源|福利|赚钱|賺錢|全集|下载|下載)|(?:博彩|棋牌|赌场|賭場|娱乐城).{0,10}(?:充值|送彩金|返利|开户)|日赚[0-9]{2,}|(?:vx|微信|qq[群]?|telegram)[ :：=@-]+[a-z0-9_]{5,}|(?:t[.]me/|discord[.]gg/)[a-z0-9_-]{4,}|\b(?:guaranteed profits?|earn money fast|free casino bonus|join (?:our )?(?:telegram|whatsapp) group)\b`)
	// A bare phrase like "adult education", a common acronym or a year
	// is insufficient. Require a release context or an explicit marker.
	suspectMedia   = regexp.MustCompile(`福利姬|無碼(?:合集|中字)|无码(?:合集|中字)|色情(?:直播|合集)|成人(?:动漫|動畫|游戏|遊戲|资源|資源)|大尺度.{0,12}(?:福利|流出|合集|视频|视频集)|(?:私密|私拍|主播|网红|網紅|自拍|国产|國產).{0,16}(?:裸照|裸聊|露点|露點|流出|外泄|性爱|大秀|无码|尊享福利)|(?:中出し|無修正|エロ動画|アダルトビデオ)|\b(?:xxx|porn[o]?|nsfw|hentai|onlyfans|fansly|xhamster|pornhub|xvideos|jav[- .]+(?:hd|uncensored|subbed)|(?:nude|naked)[ .-]+(?:videos?|photos?|leaks?)|sex[ .-]+(?:videos?|movies?|tapes?)|(?:18[+]|adult)[ .-]+(?:leaks?|collection|packs?|movies?|videos?))\b`)
	embeddedSeries = regexp.MustCompile(`(?:^|[^a-z0-9])(?:(?:` + adultSeries + `)[-‐‑–—_. ]?0?[0-9]{3}|fc2[-_ .]?ppv[-_ .]?[0-9]{5,8})(?:$|[^a-z0-9])`)
	mediaContext   = regexp.MustCompile(`(?:中字|字幕|无码|無碼|無修正|未删减|未刪減|[ぁ-ヿ]|\b(?:jav|uncensored|2160p|1080p|720p|4k|mkv|mp4|wmv|avi)\b)`)
)

// TitleRating is also applied to reads. Old records and imported backups
// therefore do not depend on completion of the background reclassifier.
func TitleRating(title string) Rating {
	if title == "" {
		return ""
	}
	name := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		if r == '_' {
			return ' '
		}
		return r
	}, textsearch.Normalize(title))
	switch {
	case inviteSpam.MatchString(name):
		return Spam
	case explicitMedia(name), catalogCode(name):
		return Adult
	case suspectMedia.MatchString(name), embeddedSeries.MatchString(name) && mediaContext.MatchString(name):
		return Sensitive
	}
	return ""
}

// ContentRating checks the material that may be displayed on a public
// card or in the file list. Limit work on untrusted archive manifests.
func ContentRating(in Input) Rating {
	rating := TitleRating(in.Title)
	if rating == Spam {
		return Spam
	}
	if strings.EqualFold(in.UpstreamType, "xxx") || strings.EqualFold(in.UpstreamType, "adult") {
		rating = Adult
	}
	check := func(name string) {
		if v := TitleRating(name); v == Spam || rating == "" || v == Adult && rating != Spam {
			rating = v
		}
	}
	if in.Profile != nil {
		check(in.Profile.Representative)
	}
	for _, f := range in.Files[:min(len(in.Files), 100)] {
		if f.Path != in.Title && (in.Profile == nil || f.Path != in.Profile.Representative) {
			check(path.Base(strings.ReplaceAll(f.Path, "\\", "/")))
		}
		if rating == Spam {
			return Spam
		}
	}
	return rating
}

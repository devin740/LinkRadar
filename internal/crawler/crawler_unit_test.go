package crawler

import (
	"testing"

	"github.com/devin740/LinkRadar/internal/linkid"
)

func TestListingAndNavFilters(t *testing.T) {
	for u, want := range map[string]bool{
		"https://gamehe.com/developer/pugsley-llc":     true,
		"https://example.com/tag/rpg":                  true,
		"https://example.com/category/movie/page/3":    true,
		"https://example.com/en/publishers/sega":       true,
		"https://example.com/p/12345.html":             false,
		"https://example.com/movie/12345.html":         false,
		"https://example.com/series/breaking-bad.html": false,
	} {
		if got := reListingPath.MatchString(u); got != want {
			t.Errorf("listing %s = %v, want %v", u, got, want)
		}
	}
	for s, want := range map[string]bool{"友情链接": true, "人民网": true, "4大网盘影视": true, "移动云盘每星期对口令抽好礼": true, "流浪地球2": false, "人民的名义": false} {
		if got := reNavTitle.MatchString(s); got != want {
			t.Errorf("nav %q = %v, want %v", s, got, want)
		}
	}
	for _, s := range []string{"s390x", "amd64", "MP3 (320 kbps)"} {
		if !reFormatLabel.MatchString(s) {
			t.Errorf("format label %q not recognised", s)
		}
	}
}

func TestDirectHint(t *testing.T) {
	mk := func(urls ...string) []linkid.Found {
		var out []linkid.Found
		for _, u := range urls {
			l, ok := linkid.ParseDirect(u)
			if !ok {
				t.Fatalf("not direct: %s", u)
			}
			out = append(out, linkid.Found{Link: l})
		}
		return out
	}
	if h := directHint(mk("https://a.com/x/song.mp3", "https://a.com/x/song.flac")); h != "音乐" {
		t.Errorf("audio hint = %q", h)
	}
	if h := directHint(mk("https://a.com/x/song.mp3", "https://a.com/x/app.apk")); h != "" {
		t.Errorf("mixed hint = %q", h)
	}
}

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"真幌站前(记得返回文章点点末尾的小广告~)": "真幌站前",
		"罪案痕迹-无稽公子(1)(1)":       "罪案痕迹-无稽公子",
		"流浪地球(2)":               "流浪地球(2)",
		"209.《画界心动》(61集)":       "《画界心动》(61集)",
		"2046":                  "2046",
	} {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

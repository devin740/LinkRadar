package web

import "testing"

func TestCompactCounts(t *testing.T) {
	for lang, want := range map[string]string{
		"zh-CN": "127.4万", "zh-TW": "127.4萬", "ja": "127.4万", "ko": "127.4만",
		"en": "1.3M", "fr": "1,3 M", "de": "1,3 Mio.", "ru": "1,3 млн", "es": "1,3 M",
		"it": "1,3 Mln", "pt-BR": "1,3 mi", "th": "1.3 ล้าน",
	} {
		if got := compactIn(lang, 1274000); got != want {
			t.Errorf("%s: %s, want %s", lang, got, want)
		}
	}
	for _, tc := range []struct {
		lang string
		n    int
		want string
	}{
		{"zh-CN", 1089623, "109万"}, {"zh-CN", 311296, "31.1万"}, {"zh-CN", 1000000, "100万"}, {"zh-CN", 458852, "45.9万"}, {"zh-CN", 1089345, "108.9万"},
		{"zh-CN", 99999500, "1亿"}, {"en", 999950, "1M"}, {"ko", 100000000, "1억"}, {"zh-TW", 10000, "1萬"}, {"en", 5420, "5420"},
	} {
		if got := compactIn(tc.lang, tc.n); got != tc.want {
			t.Errorf("%s %d: %q, want %q", tc.lang, tc.n, got, tc.want)
		}
	}
}

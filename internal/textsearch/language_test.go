package textsearch

import "testing"

func TestPreferredLanguage(t *testing.T) {
	for _, tt := range []struct{ query, locale, want string }{
		{"", "zh-TW", "zh"}, {"2026", "ja", "ja"}, {"Ubuntu", "en-US", "en"}, {"Ubuntu", "pt-BR", "pt"},
		{"夏目漱石", "en", "en"}, {"日本語の本", "en", "ja"}, {"電子書", "ja", "ja"}, {"中文教程", "fr", "zh"}, {"한국어", "zh-CN", "ko"},
		{"учебники", "en", "ru"}, {"ข้อมูลเปิด", "en", "th"}, {"Linux Mint", "", "en"}, {"", "", ""},
	} {
		if got := PreferredLanguage(tt.query, tt.locale); got != tt.want {
			t.Errorf("(%q,%q) = %q want %q", tt.query, tt.locale, got, tt.want)
		}
	}
}

func TestProseLanguage(t *testing.T) {
	for sample, want := range map[string]string{
		"Linux Mint": "",
		"This is a collection of free textbooks and teaching materials for students who want to learn how to write computer programs.":         "en",
		"Cette collection de livres est destinée aux personnes qui souhaitent apprendre à programmer et à créer des applications pour le web.": "fr",
	} {
		if got := ProseLanguage(sample); got != want {
			t.Errorf("detected %q want %q", got, want)
		}
	}
}

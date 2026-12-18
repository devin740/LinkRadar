package i18n

import "testing"

func TestMatch(t *testing.T) {
	for in, want := range map[string]string{
		"zh-CN,zh;q=0.9": "zh-CN", "zh-TW": "zh-TW", "zh-HK,en;q=0.5": "zh-TW", "zh-Hant-TW": "zh-TW",
		"ja;q=0,fr;q=0": "", "zhx,ptx": "", "ja;q=1.5,de;q=0.8": "de", "zh-Hant-HK ;q=1": "zh-TW",
		"en-US,en;q=0.9": "en", "ja-JP": "ja", "pt-PT": "pt-BR", "fr;q=0.4,de;q=0.8": "de", "xx": "", "": "",
	} {
		if got := Match(in); got != want {
			t.Errorf("Match(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTranslateFallback(t *testing.T) {
	if T("zh-CN", "首页") != "首页" || T("en", "首页") != "Home" || T("ja", "首页") != "ホーム" {
		t.Fatal("basic lookup")
	}
	if T("ko", "不存在的字符串") != "不存在的字符串" {
		t.Fatal("unknown string should fall back to source")
	}
	if Tf("en", "%d 分钟前", 5) != "5 min ago" {
		t.Fatal(Tf("en", "%d 分钟前", 5))
	}
}

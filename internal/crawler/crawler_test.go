package crawler

import (
	"net/url"
	"testing"
)

func TestRobots(t *testing.T) {
	body := `
User-agent: *
Disallow: /private/
Disallow: /*.php$
Allow: /private/open
Crawl-delay: 5

User-agent: BadBot
Disallow: /

User-agent: LinkRadar
User-agent: other
Disallow: /only-us/
`
	r := ParseRobots(body, "linkradar")
	if !r.Allowed("/private/x") || r.Allowed("/only-us/a") {
		t.Fatal("specific group must replace *")
	}
	s := ParseRobots(body, "somebot")
	cases := map[string]bool{"/": true, "/private/x": false, "/private/open/1": true, "/a.php": false, "/a.php?x=1": true, "/x": true}
	for p, want := range cases {
		if got := s.Allowed(p); got != want {
			t.Errorf("%s: %v want %v", p, got, want)
		}
	}
	if s.CrawlDelay.Seconds() != 5 {
		t.Errorf("crawl-delay %v", s.CrawlDelay)
	}
	if ParseRobots("", "x").Allowed("/a") != true || DisallowAll.Allowed("/a") {
		t.Fatal("defaults")
	}
}

func TestNormalize(t *testing.T) {
	base, _ := url.Parse("https://Example.com/dir/page.html")
	cases := map[string]string{
		"../a?utm_source=x&b=2&a=1#frag": "https://example.com/a?a=1&b=2",
		"//www.Other.cn:443":             "https://www.other.cn/",
		"javascript:void(0)":             "",
		"mailto:a@b.c":                   "",
		"/img/x.JPG":                     "",
		"magnet:?xt=urn:btih:abc":        "",
		"http://user:pw@x.com/":          "",
		"/s?q=1":                         "https://example.com/s?q=1",
	}
	for in, want := range cases {
		if got := Normalize(base, in); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
	u, _ := url.Parse("https://www.Example.com:8443/x")
	if HostKey(u) != "example.com:8443" || HomeURL(u) != "https://www.example.com:8443/" {
		t.Fatalf("%s %s", HostKey(u), HomeURL(u))
	}
	for _, h := range []string{"https://pan.baidu.com/s/1x", "https://10.0.0.1/", "https://intranet/"} {
		u, _ := url.Parse(h)
		if Crawlable(u) {
			t.Errorf("%s crawlable", h)
		}
	}
	for in, want := range map[string]string{"https://news.163.com/x": "163.com", "https://a.b.gov.cn/": "b.gov.cn", "https://me.github.io/": "me.github.io", "http://127.0.0.1:8080/": "127.0.0.1:8080"} {
		u, _ := url.Parse(in)
		if got := HostKey(u); got != want {
			t.Errorf("HostKey(%s) = %s, want %s", in, got, want)
		}
	}
	if got := TLDHints("www.beijing.gov.cn"); len(got) != 1 || got[0] != "tld:gov.cn" {
		t.Fatal(got)
	}
}

func TestCleanLabel(t *testing.T) {
	for in, want := range map[string]string{
		"初中 学而思七大能力 - 提取码：rk9y":         "初中 学而思七大能力",
		"高中 刘勖雯地理（百度云）提取码: 4Gb3":        "高中 刘勖雯地理",
		"流浪地球 https://pan.quark.cn/s/x": "流浪地球",
	} {
		if got := cleanLabel(in); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}

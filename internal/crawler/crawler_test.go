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

func TestSitemapParsing(t *testing.T) {
	idx := `<?xml version="1.0" encoding="UTF-8"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
	<sitemap><loc>https://ex.com/sitemap-1.xml</loc></sitemap><sitemap><loc> https://ex.com/sitemap-2.xml </loc></sitemap></sitemapindex>`
	if p, c := ParseSitemap([]byte(idx)); len(p) != 0 || len(c) != 2 || c[1] != "https://ex.com/sitemap-2.xml" {
		t.Fatalf("index: %v %v", p, c)
	}
	set := `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>https://ex.com/a.html</loc><lastmod>2026-01-01</lastmod></url><url><loc>https://ex.com/b.html</loc></url></urlset>`
	if p, _ := ParseSitemap([]byte(set)); len(p) != 2 || p[0] != "https://ex.com/a.html" {
		t.Fatalf("urlset: %v", p)
	}
	if p, _ := ParseSitemap([]byte("https://ex.com/1\nhttps://ex.com/2\n")); len(p) != 2 {
		t.Fatalf("text: %v", p)
	}
	rb := ParseRobots("Sitemap: https://ex.com/s.xml\nUser-agent: *\nDisallow: /admin\nSitemap: https://ex.com/s2.xml\n", "linkradar")
	if len(rb.Sitemaps) != 2 || rb.Allowed("/admin/x") {
		t.Fatalf("robots sitemaps: %+v", rb)
	}
	if rb := ParseRobots("Sitemap: https://ex.com/only.xml\n", "linkradar"); len(rb.Sitemaps) != 1 || !rb.Allowed("/x") {
		t.Fatal("sitemap-only robots")
	}
}

func TestFeedParsing(t *testing.T) {
	rss := `<rss><channel><link>https://ex.com/</link><item><title>a</title><link><![CDATA[ https://ex.com/p/1 ]]></link></item><item><link>https://ex.com/p/2</link></item></channel></rss>`
	if p := ParseFeed([]byte(rss)); len(p) != 2 || p[0] != "https://ex.com/p/1" {
		t.Fatalf("rss: %v", p)
	}
	atom := `<feed><link href="https://ex.com/"/><entry><link rel="alternate" href="https://ex.com/e/1"/></entry></feed>`
	if p := ParseFeed([]byte(atom)); len(p) != 1 || p[0] != "https://ex.com/e/1" {
		t.Fatalf("atom: %v", p)
	}
}

func TestTrapURLs(t *testing.T) {
	for _, u := range []string{
		"https://bgrdh.com/login/?redirect_to=https%3A%2F%2Fwww.bgrdh.com", "https://ex.com/wp-login.php?action=lostpassword",
		"https://ex.com/a/b/a/b/a/b/x", "https://ex.com/forum.php?mod=logging&action=login",
		"https://ex.com/user/register", "https://ex.com/feed/",
	} {
		if Normalize(nil, u) != "" {
			t.Errorf("trap not filtered: %s", u)
		}
	}
	for _, u := range []string{"https://ex.com/post/123.html", "https://ex.com/tag/movie/page/2", "https://ex.com/forum.php?mod=viewthread&tid=1",
		"https://ex.com/login-free-software.html", "https://ex.com/?s=cad"} {
		if Normalize(nil, u) == "" {
			t.Errorf("good URL filtered: %s", u)
		}
	}
	if n := Normalize(nil, "https://ex.com/post/1?replytocom=55"); n != "https://ex.com/post/1" {
		t.Errorf("comment variant not collapsed: %s", n)
	}
	if n := Normalize(nil, "https://ex.com/p/1?from=timeline&id=3"); n != "https://ex.com/p/1?id=3" {
		t.Errorf("tracking param kept: %s", n)
	}
}

func TestFormatLabels(t *testing.T) {
	for _, l := range []string{"MP3 (320 kbps)", "WAV (1411 kbps)", "Download x64", "下载 64位", "mp3"} {
		if !reFormatLabel.MatchString(l) {
			t.Errorf("format label not recognised: %q", l)
		}
	}
	for _, l := range []string{"Sound Booster 1.11", "三体 全集", "Windows 11 24H2 ISO"} {
		if reFormatLabel.MatchString(l) {
			t.Errorf("real title taken for a format label: %q", l)
		}
	}
	for _, tt := range []string{"Nothing here yet...", "This profile's section is private", "_Varyag_'s reviews on GOG.com"} {
		if !reJunkPage.MatchString(tt) {
			t.Errorf("junk page title not recognised: %q", tt)
		}
	}
}

func TestTrustedDomainLabels(t *testing.T) {
	for host, want := range map[string]string{"www.gov.uk": "site:gov", "stats.go.jp": "site:gov", "catalogue.ac.uk": "site:edu-school", "book.readthedocs.io": "site:tech-dev", "gov.uk.invalid.com": "", "fakegov.br": ""} {
		got := TLDHints(host)
		if len(got) == 0 && want != "" || len(got) > 0 && got[0] != want {
			t.Errorf("%s => %v", host, got)
		}
	}
}

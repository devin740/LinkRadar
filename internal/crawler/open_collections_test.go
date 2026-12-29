package crawler

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestOpenCollectionBoundaries(t *testing.T) {
	for _, tc := range []struct{ raw, body, want, lang string }{
		{ntuCourses + "?page=2", `<a href="/courses/114S201"><div class=course-card__title>普通化學</div></a><a href="https://else.example/courses/114S202"><h3>外部</h3></a>`, "release:course", "zh"},
		{nthuCourses + "1", `<div class="filtr-item" onclick="window.open('https://ocw.nthu.edu.tw/courses/338');"><h3>文學</h3></div><div class="filtr-item" onclick="window.open('https://ocw.nthu.edu.tw/courses/339');run()"><h3>外部</h3></div>`, "release:course", "zh"},
		{jmlrBase + "26/", `<dl><dt>Title</dt><dd><a href="/papers/v26/23-43.html">abs</a><a href="/papers/volume26/23-43/23-43.pdf">pdf</a></dd><dt>Missing</dt><dd><a href="/papers/v26/23-44.html">abs</a></dd></dl>`, "release:paper", "en"},
		{statsYearbooks, `<a href="/sj/ndsj/2024/indexch.htm">2024年</a><a href="/sj/ndsj/2022/indexch.htm">2023年</a>`, "release:document", "zh"},
		{whitePapers, `<a href="../202511/content_7047492.htm">环境白皮书</a><a href="/login">登录</a>`, "release:document", "zh"},
		{"https://www.yearbook.gov.hk/2024/sc/", `<a href="pdf/SC01.pdf">行政</a><a href="pdf/Credits.pdf">鸣谢</a><a href="https://example.org/document.pdf">外部</a>`, "release:document", "zh"},
		{"https://www.mot.gov.cn/shuju/", `<a href="./tongjishuju/minhang/202612/P020261221548096418240.pdf">中国民航主要生产指标统计</a><a href="./notice/202612/P020261221548096418240.pdf">统计</a>`, "release:document", "zh"},
		{"https://www.nsfc.gov.cn/", `<a href="/u/cms/www/202601/190844586k0w.pdf">2026年度申请规定</a><a href="/u/cms/www/202601/190844586k0x.pdf">公告</a>`, "release:document", "zh"},
		{"https://zh.d2l.ai/", `<a href="./pdf/Dive-into-Deep-Learning-pytorch.pdf">PyTorch</a><a href="/book.pdf">Other</a>`, "release:book", "zh"},
		{"https://www.debian.org/doc/user-manuals.zh-cn.html", `<a href="manuals/refcard/refcard.zh_CN.pdf">PDF</a><a rel="NOFOLLOW" href="manuals/refcard/refcard.de.pdf">PDF</a>`, "release:document", "zh"},
	} {
		u, _ := url.Parse(tc.raw)
		c, e := readCatalogue(u, []byte(tc.body))
		if e != nil || len(c.items) != 1 || c.items[0].Meta.UpstreamType != tc.want || len(c.items[0].Meta.Languages) != 1 || c.items[0].Meta.Languages[0].Language != tc.lang {
			t.Errorf("%s items=%d err=%v", tc.raw, len(c.items), e)
		}
		if c, e = readCatalogue(u, []byte(`<meta name="Robots" content="NOINDEX">`+tc.body)); e != nil || len(c.items) > 0 {
			t.Errorf("ignored policy on %s", u)
		}
	}
}
func TestDOAJSearchWindow(t *testing.T) {
	// A previous version scheduled pages 21–80. Even a due retry in its
	// persisted cursor must not request a page beyond the API window.
	old := visits{doajFeed + "21": {Failures: 6}, doajFeed + "80": {Failures: 5}}
	pages := 0
	for _, raw := range old.pages() {
		if !strings.HasPrefix(raw, doajFeed) {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		size, _ := strconv.Atoi(u.Query().Get("pageSize"))
		page, _ := strconv.Atoi(u.Query().Get("page"))
		if size <= 0 || page <= 0 || size*page > 1000 {
			t.Fatalf("invalid DOAJ page %d with size %d", page, size)
		}
		pages++
	}
	if pages != 20 || worldIndexes[doajFeed+"20"] == nil {
		t.Fatalf("expected the full accessible window, got %d pages", pages)
	}
}

func TestDOAJRequiresFullTextAndJournalLanguage(t *testing.T) {
	const row = `{"id":"0123456789abcdef0123456789abcdef","bibjson":{"journal":{"title":"开放期刊","language":["ZH"]},"title":"题目","year":"2025","link":[{"type":"fulltext","url":"https://example.org/paper"}],"identifier":[{"type":"doi","id":"10.1234/Item.08"}]}}`
	for _, tc := range []struct {
		data string
		n    int
	}{{row, 1}, {strings.Replace(row, "fulltext", "abstract", 1), 0}, {strings.Replace(row, "Item.08", "../a", 1), 0}, {strings.Replace(row, `"ZH"`, `"ZH","EN"`, 1), 0}} {
		u, _ := url.Parse(doajFeed + "1")
		c, e := readCatalogue(u, []byte(`{"total":2,"results":[`+tc.data+","+tc.data+"]}"))
		if e != nil || len(c.items) != tc.n {
			t.Fatalf("got %v %d", e, len(c.items))
		}
		if tc.n == 1 && (c.items[0].ItemKey != "https://doi.org/10.1234/item.08" || len(c.items[0].Meta.Languages) != 1 || c.items[0].Meta.Languages[0].Language != "zh" || c.items[0].Meta.Languages[0].Aspect != "journal" || c.items[0].Meta.UpstreamType != "release:paper") {
			t.Fatal(c.items[0])
		}
	}
}
func TestRawTherapeeRelease(t *testing.T) {
	u, _ := url.Parse("https://rawtherapee.com/")
	const archive = "/shared/builds/mac/RawTherapee_MacOS_26.0_Universal_5.13.zip"
	c, err := readCatalogue(u, []byte(`<a href="`+archive+`">macOS</a><a href="https://else.example`+archive+`">mirror</a><a href="/any.zip"></a>`))
	if err != nil || len(c.items) != 1 || c.items[0].Meta.UpstreamType != "release:software" || HomepageSeed(u.String()) {
		t.Fatalf("unexpected release: %v %v", c.items, err)
	}
}

func TestHomeScope(t *testing.T) {
	u, _ := url.Parse("https://www.gov.cn/")
	for _, raw := range []string{"https://other.example/zh/", "http://www.gov.cn/en", "https://www.gov.cn/index.php?user=1", "https://www.gov.cn/blog/a", "https://user@www.gov.cn/en", "https://www.gov.cn/wiki/.."} {
		v, _ := url.Parse(raw)
		if safeHomeRedirect(u, v) {
			t.Fatal(raw)
		}
	}
	v, _ := u.Parse("/zh-cn/")
	if !safeHomeRedirect(u, v) || !HomepageSeed(u.String()) || HomepageSeed(mlRoot) {
		t.Fatal("home page scope")
	}
	c, e := readCatalogue(u, []byte(`<a href="/info.pdf">免费下载</a><a href="/x.geojson">开放数据集</a><a href="/forums/info.exe" rel="NOFOLLOW">免费下载</a>`))
	if e != nil || len(c.items) != 1 || c.items[0].Meta.UpstreamType != "release:dataset" {
		t.Fatal(e, c.items)
	}
}

func TestPromotedCatalogueRechecksUnchangedHomepageOnce(t *testing.T) {
	const raw = "https://rawtherapee.com/"
	const plain = "https://www.fudan.edu.cn/"
	if !HomepageSeed(plain) || HomepageSeed(raw) {
		t.Fatal("invalid homepage fixtures")
	}
	old := visit{ETag: "v1", Modified: "before", Digest: "cached", Due: 99}
	for _, tc := range []struct {
		change func(*visit)
		due    int64
		keep   bool
	}{
		{func(*visit) {}, 0, false},
		{func(v *visit) { v.Failures = 1 }, 99, false},
		{func(v *visit) { v.Deferred = true }, 99, false},
		{func(v *visit) { v.Offset = 120 }, 99, true},
		{func(v *visit) { v.Catalogue = true }, 99, true},
	} {
		page := old
		tc.change(&page)
		v := visits{raw: page, plain: old, pgBooks: old}
		v.refreshPromotedCatalogues()
		got := v[raw]
		if got.Due != tc.due || (got.Digest != "") != tc.keep || (got.ETag != "") != tc.keep || (got.Modified != "") != tc.keep || v[plain].Digest != "cached" || v[pgBooks].Digest != "cached" {
			t.Fatal(v)
		}
		got.Digest = "reread"
		v[raw] = got
		v.refreshPromotedCatalogues()
		if v[raw].Digest != "reread" {
			t.Fatal("repeated invalidation")
		}
	}
}

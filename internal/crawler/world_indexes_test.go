package crawler

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorldPublishers(t *testing.T) {
	for _, tt := range []struct{ raw, body, key, kind, lang string }{
		{cbeta, `[{"work":"T0001","title":"長阿含經"},{"work":"../T0002","title":"bad"}]`, cbRoot + "epub/T/T0001.epub", "book", "zh"},
		{stories + "zh/", `<a href="/stories/zh/0087/"><h3 class="card-title">我喜欢看书</h3></a><a href="/stories/en/0001/"><h3 class="card-title">skip</h3></a>`, "https://www.storybookscanada.ca/pdf/zh/zh-0087_read.pdf", "book", "zh"},
		{reportPage("Chinese", 0), `{"documents":{"D1":{"lang":"Chinese","docna":{"0":{"docna":"中文标题"}},"pdfurl":"http://documents.worldbank.org/curated/en/012345678901234567/pdf/report.pdf"},"D2":{"lang":"Chinese","docna":{"0":{"docna":"bad"}},"pdfurl":"https://example.org/curated/en/012345678901234567/pdf/report.pdf"},"facets":{}}}`, "https://documents.worldbank.org/curated/en/012345678901234567/pdf/report.pdf", "document", "zh"},
		{voices + "0", `{"books":[{"title":"Test book","language":"English","url_librivox":"https://librivox.org/test-book/","url_zip_file":"x"},{"title":"No recording","url_librivox":"https://librivox.org/empty/"}]}`, "https://librivox.org/test-book/", "audiobook", "en"},
	} {
		u, err := url.Parse(tt.raw)
		if err != nil {
			t.Fatal(err)
		}
		l, err := readCatalogue(u, []byte(tt.body))
		if err != nil || len(l.items) != 1 {
			t.Fatalf("%s: %d items, %v", tt.raw, len(l.items), err)
		}
		c := l.items[0]
		if c.ItemKey != tt.key || c.Meta.UpstreamType != "release:"+tt.kind || len(c.Meta.Languages) != 1 || c.Meta.Languages[0].Language != tt.lang {
			t.Errorf("%s: %+v", tt.raw, c)
		}
	}
}

func TestHKPublisherListAndDetail(t *testing.T) {
	const root = "https://data.gov.hk/tc-data/api/3/action/package_list"
	const detail = "https://data.gov.hk/tc-data/api/3/action/package_show?id=sample"
	const legacy = "https://data.gov.hk/tc-data/api/3/action/package_search?rows=100&start=0&sort=name%20asc&fq=num_resources%3A%5B1%20TO%20%2A%5D"
	u, _ := url.Parse(root)
	l, err := readCatalogue(u, []byte(`{"success":true,"result":["sample","../path","sample","next_1","bad&sort=id","https://example.org/"]}`))
	if err != nil || !slices.Equal(l.dirs, []string{"sample", "next_1"}) || len(l.items) != 0 || !slices.Contains(publisherPages, root) {
		t.Fatalf("catalogue list: %v %v", l.dirs, err)
	}
	now := time.Now()
	v := visits{legacy: {Failures: 7}}
	for _, page := range publisherPages {
		if strings.HasPrefix(page, "https://data.gov.hk/tc-data/api/3/action/package_search") {
			t.Fatalf("unsupported search endpoint %s", page)
		}
		v[page] = visit{Due: now.Add(time.Hour).Unix()}
	}
	v[root] = visit{Due: now.Add(time.Hour).Unix(), Children: append(l.dirs, "bad&id=injected")}
	due, _, pending := (&Crawler{}).duePages(v, now, 15)
	if len(due) != 1 || due[0].String() != detail || pending != 2 {
		t.Fatalf("unexpected requests %v, pending %d", due, pending)
	}
	const valid = `{"success":true,"result":{"name":"sample","title":"公開資料","license_id":null,"state":"active","private":false,"resources":[{"state":"active","url":"https://example.org/file","inLanguage":"tc, en"}]}}`
	got, err := readCatalogue(due[0], []byte(valid))
	if err != nil || len(got.items) != 1 || got.items[0].ItemKey != "https://data.gov.hk/tc-data/dataset/sample" || len(got.items[0].Meta.Languages) != 3 {
		t.Fatalf("%v %v", got.items, err)
	}
	for _, bad := range []string{strings.Replace(valid, "false", "true", 1), strings.Replace(valid, "null", `"restricted"`, 1), strings.ReplaceAll(valid, "active", "deleted"), strings.Replace(valid, `"url"`, `"not_url"`, 1)} {
		if v, e := readCatalogue(due[0], []byte(bad)); e != nil || !v.validEmpty || len(v.items) > 0 {
			t.Fatal("ineligible record", v, e)
		}
	}
	if _, err := readCatalogue(due[0], []byte(strings.Replace(valid, "sample", "unrelated", 1))); err == nil {
		t.Fatal("accepted mismatched record")
	}
	if _, err := readCatalogue(u, []byte(`{"success":true}`)); err == nil {
		t.Fatal("accepted missing list")
	}
}

func TestWorldPublicRecords(t *testing.T) {
	l := catalogue{seen: make(map[string]bool)}
	err := hkPortal.read(&l, []byte(`{"success":true,"result":{"results":[{"name":"sample","title":"開放資料","state":"active"},{"name":"hidden","title":"private","private":true,"state":"active"},{"name":"restricted","title":"restricted","license_id":"restricted","state":"active"}]}}`))
	if err != nil || len(l.items) != 1 || l.items[0].ItemKey != "https://data.gov.hk/tc-data/dataset/sample" || l.items[0].Meta.Languages[0].Language != "und" {
		t.Fatalf("%+v %v", l.items, err)
	}
}

func TestWorldAndroidResume(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("index.xml")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(w, "<fdroid>")
	for i := 0; i < 241; i++ {
		fmt.Fprintf(w, `<application><id>org.test.p%d</id><name>P</name><marketvercode>1</marketvercode><categories>Puzzle Game</categories><package><versioncode>1</versioncode><apkname>org.test.p%d_1.apk</apkname></package></application>`, i, i)
	}
	fmt.Fprint(w, "</fdroid>")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(fdroid)
	a, err := readCatalogue(u, buf.Bytes())
	if err != nil || len(a.items) != 240 || a.nextOffset <= 0 {
		t.Fatalf("first batch: %d, %d, %v", len(a.items), a.nextOffset, err)
	}
	b, err := readCatalogueBatch(u, buf.Bytes(), a.nextOffset)
	if err != nil || len(b.items) != 1 || b.nextOffset != 0 || b.items[0].ItemKey != "https://f-droid.org/repo/org.test.p240_1.apk" || b.items[0].Meta.UpstreamType != "release:mobilegame" {
		t.Fatalf("last batch: %+v, %v", b, err)
	}
}

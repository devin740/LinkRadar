package linkid

import (
	"github.com/PuerkitoBio/goquery"
	"net/url"
	"strings"
	"testing"
)

func TestAdditionalShareRoutes(t *testing.T) {
	for provider, raw := range map[string]string{
		"gofile": "https://gofile.io/d/9HvnTg", "pixeldrain": "https://pixeldrain.com/u/abcdef",
		"mediafire": "https://www.mediafire.com/file/abcdef12345/file.zip/file", "box": "https://app.box.com/s/fileabcdefghijklmnopqrstuvwxyz",
		"yandex": "https://yadi.sk/d/12345678", "terabox": "https://www.1024tera.com/s/1abcd_9",
		"4shared": "https://www.4shared.com/zip/asd3fgt/to.html", "huang1111": "https://pan.huang1111.cn/s/r2dk7",
		"sendcm": "https://send.cm/1234abcd", "wormhole": "https://wormhole.app/abcde#key", "pcloud": "https://u.pcloud.link/publink/show?code=ABCDEFG1234",
		GDrive:  "https://docs.google.com/spreadsheets/d/ID_123456789/edit",
		Dropbox: "https://www.dropbox.com/scl/fi/abc123456/test.zip?rlkey=abcdefg",
	} {
		f := ExtractText("资料 " + raw + " 。")
		if len(f) != 1 || f[0].Link.Provider != provider || ProviderNames[provider] == "" {
			t.Errorf("%s: %+v", raw, f)
			continue
		}
		l, err := Parse(f[0].Link.Canonical)
		if err != nil || l.Identity != f[0].Link.Identity || l.Provider != provider {
			t.Errorf("canonical: %s -> %+v", raw, l)
		}
	}
	for _, bad := range []string{"https://evilyun.139.com/w/i/abc123", "https://gofile.io/account", "https://wormhole.app/abcde", "https://app.box.com.evil.org/s/123456789", "https://user:pwd@gofile.io/d/abcde"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestAdjacentHTMLItems(t *testing.T) {
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<ul><li><h2>Work A</h2><a href="//pan.quark.cn/s/123abc">下载</a><a href="https://pan.quark.cn/s/234abc">下载</a> 提取码 3b9k</li>
 <li><h2>Work B</h2><button data-clipboard-text="https://gofile.io/d/abcde" data-code="ABCD">复制</button></li></ul>
 <script>https://gofile.io/d/secret</script><div>https://gofile.io/d/plain1</div><div>https://gofile.io/d/plain2</div>`))
	f := ExtractHTML(doc.Find("body"))
	if len(f) != 5 || f[0].RowTitle != "Work A" || f[0].Code != "" || f[1].Code != "3b9k" || f[2].RowTitle != "Work B" || f[2].Code != "ABCD" {
		t.Fatalf("%+v", f)
	}
}
func TestConflictingHashAndSize(t *testing.T) {
	const m = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"
	if _, err := ParseMagnet(m + "&xt.1=urn:btih:0123456789abcdef0123456789abcdef01234568"); err == nil {
		t.Error("conflicting hashes")
	}
	if x, err := ParseMagnet(m + "&xl=999999999999999999999999"); err != nil || x.ExactLength != 0 {
		t.Errorf("%+v %v", x, err)
	}
}

func TestLazyDownloadControls(t *testing.T) {
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<main><button data-download-url="/download/linux.iso">File</button>
	<button data-file-url="../download/linux.iso">File</button><button data-share-url="https://pan.quark.cn/s/0a1b2c3d4e5f">Share</button>
	<button data-href="javascript:alert(1)">ignored</button></main>`))
	base, _ := url.Parse("https://example.org/page/1")
	got := ExtractPage(doc.Find("body"), base)
	if len(got) != 2 || got[0].Link.Canonical != "https://example.org/download/linux.iso" || got[1].Link.Provider != Quark {
		t.Fatalf("%+v", got)
	}
}

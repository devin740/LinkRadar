package linkid

import (
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestInternationalTextLinks(t *testing.T) {
	for provider, raw := range map[string]string{
		"mailru":        "https://cloud.mail.ru/public/ABCD/efghi123",
		"swisstransfer": "https://www.swisstransfer.com/d/00000000-0000-0000-0000-000000000000",
		"wetransfer":    "https://we.tl/t-AbcD123456",
		"protondrive":   "https://drive.proton.me/urls/1234567890#abcd",
		"koofr":         "https://koofr.eu/links/12345678",
		"workupload":    "https://workupload.com/file/ABCDEFGH",
		"icloud":        "https://www.icloud.com/iclouddrive/abcdef01234567",
		Direct:          "https://example.org/日本語.webm",
		ED2K:            "ed2k://%7Cfile%7Csample video.mp4%7C200%7C0123456789abcdef0123456789abcdef%7C/",
		Magnet:          url.PathEscape("magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=abc%20name"),
	} {
		fs := ExtractText("Télécharger " + raw + " 条目")
		if len(fs) != 1 || fs[0].Link.Provider != provider {
			t.Errorf("%s %+v", provider, fs)
			continue
		}
		l, err := Parse(fs[0].Link.Canonical)
		if err != nil || l.Identity != fs[0].Link.Identity {
			t.Error(provider, err)
		}
	}
	if got := ExtractText("https://cloud.mail.ru/account https://fakewe.tl/t-abcdefgh https://workupload.com/login https://example.org/home"); len(got) != 0 {
		t.Error(got)
	}
	got := ExtractText("https://pan.baidu.com/s/1abcDEF contraseña: A12b")
	if len(got) != 1 || got[0].Code != "A12b" {
		t.Error(got)
	}
}

func TestInternationalIconLinks(t *testing.T) {
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<area href="https://we.tl/t-123abcde" alt="Записи">
    <a href="https://example.org/b.epub" download="Bibliothèque.epub">Télécharger</a>
    <button data-url="https://workupload.com/file/12345678" aria-label="教材"></button>
    <footer>https://example.org/banner.zip</footer>`))
	u, _ := url.Parse("https://example.org/")
	fs := ExtractPage(doc.Find("body"), u)
	if len(fs) != 3 || fs[0].Label != "Записи" || fs[1].Label != "Bibliothèque.epub" || fs[2].Label != "教材" {
		t.Fatalf("%+v", fs)
	}
}

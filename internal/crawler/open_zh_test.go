package crawler

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestOpenDatasetEligibilityAndResume(t *testing.T) {
	var input bytes.Buffer
	g := gzip.NewWriter(&input)
	fmt.Fprintln(g, "\ufeff資料集識別碼,資料集名稱,資料提供屬性,服務分類,檔案格式,資料下載網址,主要欄位說明,授權方式,計費方式,聯絡資料")
	row := "%d,交通統計,檔案資料,交通及通訊,CSV;CSV,https://data.example.org/map.csv,里程,政府資料開放授權條款-第1版,免費,private\n"
	for i, bad := range []string{strings.Replace(row, "免費", "付費", 1), strings.Replace(row, "開放", "其他", 1), strings.Replace(row, "https://data.example.org", "http://127.0.0.1", 1)} {
		fmt.Fprintf(g, bad, 900+i)
	}
	for i := 1; i <= 401; i++ {
		fmt.Fprintf(g, row, i)
	}
	g.Close()
	raw, err := compactTW(input.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(twIndex)
	l, err := readCatalogueBatch(u, raw, 0)
	if err != nil || len(l.items) != 400 || l.nextOffset <= 0 {
		t.Fatal(len(l.items), l.nextOffset, err)
	}
	if link := l.items[0]; link.PageURL != "https://data.gov.tw/dataset/1" || strings.Contains(link.Description, "private") || len(link.Meta.Languages) != 2 {
		t.Fatal(link)
	}
	tail, err := readCatalogueBatch(u, raw, l.nextOffset)
	if err != nil || len(tail.items) != 1 || tail.nextOffset != 0 || tail.items[0].PageURL != "https://data.gov.tw/dataset/401" {
		t.Fatal(len(tail.items), err)
	}
}
func TestDictionaryEdition(t *testing.T) {
	u, _ := url.Parse(dictionaryRoot + "dict_mini_download.html")
	l, err := readCatalogue(u, []byte("<a href='download/dict_mini_2019_20240201.zip'></a><a href='download/dict_mini_2019_20250201.zip'></a><a href='https://other.org/dict_mini_2019_20270201.zip'></a>"))
	if err != nil || len(l.items) != 1 || !strings.HasSuffix(l.items[0].ItemKey, "20250201.zip") {
		t.Fatal(l, err)
	}
}

func TestFlathubTranslationEvidence(t *testing.T) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	fmt.Fprint(z, `<components><component type="desktop-application"><id>org.kde.krita</id><name>Krita</name><project_license>GPL-3.0-only</project_license><bundle>app/org.kde.krita/x86_64/stable</bundle><languages><lang percentage="90">zh_CN</lang><lang percentage="98">zh_TW</lang><lang percentage="12">fr</lang><lang percentage="invalid">es</lang><lang percentage="80">de</lang></languages></component></components>`)
	z.Close()
	u, _ := url.Parse(flatIndex)
	l, err := readCatalogue(u, buf.Bytes())
	if err != nil || len(l.items) != 1 {
		t.Fatal(l, err)
	}
	evidence := l.items[0].Meta.Languages
	if len(evidence) != 2 || evidence[0].Language != "zh" || evidence[1].Language != "de" {
		t.Fatal(evidence)
	}
}

func TestManagedSeedsNotRotated(t *testing.T) {
	cfg := Config{Seeds: make([]string, 2000)}
	if got := len(cfg.seedsAt(time.Unix(0, 0))); got != 2000 {
		t.Fatal(got)
	}
}

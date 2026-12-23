package crawler

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
)

const (
	twIndex        = "https://data.gov.tw/datasets/export/csv"
	dictionaryRoot = "https://language.moe.gov.tw/001/Upload/Files/site_content/M0001/respub/"
	manualRoot     = "https://docs.blender.org/manual/"
)

var twID = regexp.MustCompile("^[1-9][0-9]{0,9}$")

// Keep the catalogue columns needed for search, never the contact fields or
// third-party URLs. Store a compact manifest so continuation pages can reuse
// the existing 6 MiB cache, digest validation and byte-offset checkpoint.
func compactTW(raw []byte) ([]byte, error) {
	var input io.Reader = bytes.NewReader(raw)
	if bytes.HasPrefix(raw, []byte{0x1f, 0x8b}) {
		gz, err := gzip.NewReader(input)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		input = gz
	}
	limit := &io.LimitedReader{R: input, N: 96 << 20}
	buf := bufio.NewReader(limit)
	if b, _ := buf.Peek(3); bytes.Equal(b, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = buf.Discard(3)
	}
	r := csv.NewReader(buf)
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	fields := []string{"資料集識別碼", "資料集名稱", "資料提供屬性", "服務分類", "檔案格式", "資料下載網址", "主要欄位說明", "授權方式", "計費方式"}
	pos := make([]int, len(fields))
	for i, k := range fields {
		pos[i] = slices.Index(header, k)
		if pos[i] < 0 {
			return nil, fmt.Errorf("missing catalogue field %s", k)
		}
	}
	var dst bytes.Buffer
	z := gzip.NewWriter(&dst)
	seen := make(map[string]bool)
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		id, kind, license, cost := row[pos[0]], row[pos[2]], row[pos[7]], row[pos[8]]
		if !twID.MatchString(id) || seen[id] || kind != "檔案資料" || cost != "免費" {
			continue
		}
		switch license {
		case "政府資料開放授權條款-第1版", "創作共用 姓名標示(CC BY 4.0)", "公眾領域貢獻宣告(CC0)", "創作共用 姓名標示-相同方式分享(CC BY-SA 4.0)":
		default:
			continue
		}
		title := strings.Join(strings.Fields(row[pos[1]]), " ")
		service := strings.Join(strings.Fields(row[pos[3]]), " ")
		if title == "" || len(title) > 450 || len(service) > 70 || strings.ContainsRune(title+service, 0) {
			continue
		}
		available := false
		for _, rawURL := range strings.Split(row[pos[5]], ";") {
			u, err := url.Parse(strings.TrimSpace(rawURL))
			if err == nil && u.Scheme == "https" && u.User == nil && u.Port() == "" && Crawlable(u) {
				available = true
				break
			}
		}
		if !available {
			continue
		}
		var formats []string
		for _, ext := range strings.Split(strings.ToUpper(row[pos[4]]), ";") {
			switch ext {
			case "CSV", "JSON", "XML", "XLS", "XLSX", "ODS", "PDF", "ZIP", "GEOJSON", "KML", "SHP", "TXT":
				if !slices.Contains(formats, ext) {
					formats = append(formats, ext)
				}
			}
		}
		if len(formats) == 0 {
			continue
		}
		// Require Chinese column metadata in addition to a Chinese catalogue title.
		lang := ""
		if strings.ContainsFunc(title, isHan) && strings.ContainsFunc(row[pos[6]], isHan) {
			lang = "zh"
		}
		seen[id] = true
		if _, err := fmt.Fprintf(z, "%s\t%s\t%s\t%s\t%s\t%s\n", id, title, service, strings.Join(formats, " "), license, lang); err != nil {
			return nil, err
		}
		if dst.Len() > 6<<20 {
			return nil, errors.New("catalogue too large")
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	if limit.N == 0 || dst.Len() > 6<<20 || len(seen) == 0 {
		return nil, errors.New("invalid catalogue size")
	}
	return dst.Bytes(), nil
}
func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

func (l *catalogue) taiwan(body []byte, offset int) error {
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer gz.Close()
	const max = 48 << 20
	reader := bufio.NewReader(io.LimitReader(gz, max+1))
	if offset < 0 || offset > max {
		return errors.New("invalid dataset offset")
	}
	if _, err := reader.Discard(offset); err != nil {
		return err
	}
	for {
		line, err := reader.ReadString('\n')
		if err == io.EOF && line == "" {
			return nil
		}
		if err != nil {
			return err
		}
		offset += len(line)
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(f) != 6 || !twID.MatchString(f[0]) || offset > max {
			return errors.New("invalid cached dataset")
		}
		page := "https://data.gov.tw/dataset/" + f[0]
		n := len(l.items)
		l.localized(page, page, f[1], "政府資料開放平臺 · "+f[2]+" · "+f[4]+" · Formats: "+f[3], "dataset", "")
		if len(l.items) > n {
			l.items[n].Meta.Languages = []ingest.LanguageEvidence{{Aspect: "catalog", Source: "dataset_catalogue", Language: "und", Confidence: 95}}
			if f[5] == "zh" {
				l.language("zh", "publisher_catalogue")
			}
		}
		if len(l.items) >= 400 {
			if _, err := reader.Peek(1); err == nil {
				l.nextOffset = offset
			} else if err != io.EOF {
				return err
			}
			return nil
		}
	}
}

func addLearningPages(m map[string]func(*catalogue, []byte) error) {
	for slug, title := range map[string]string{"reviseddict": "重編國語辭典修訂本", "concised": "國語辭典簡編本", "mini": "國語小字典", "idiomsdict": "成語典"} {
		page := dictionaryRoot + "dict_" + slug + "_download.html"
		id := strings.TrimSuffix(slug, "dict")
		match := regexp.MustCompile("^download/dict_" + id + "_[0-9]{4}_[0-9]{8}[.]zip$")
		m[page] = func(l *catalogue, b []byte) error {
			doc, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
			if err != nil {
				return err
			}
			best := ""
			doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
				s := a.AttrOr("href", "")
				if match.MatchString(s) && s > best {
					best = s
				}
			})
			if best != "" {
				l.localized(page, dictionaryRoot+best, title, "教育部國語辭典 · 文字資料 · CC BY-ND 3.0 TW", "document", "zh")
			}
			return nil
		}
	}
	for locale, title := range map[string]string{"zh-hans": "Blender 中文手册", "en": "Blender Manual", "ja": "Blender マニュアル", "ko": "Blender 매뉴얼", "de": "Blender Handbuch", "fr": "Manuel de Blender", "es": "Manual de Blender", "it": "Manuale di Blender", "ru": "Руководство Blender", "pt": "Manual do Blender"} {
		page := manualRoot + locale + "/latest/"
		m[page] = func(l *catalogue, b []byte) error {
			doc, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
			if err != nil {
				return err
			}
			for _, kind := range []string{"epub", "html"} {
				file := "blender_manual_" + kind + ".zip"
				if doc.Find("a[href='"+file+"']").Length() > 0 {
					lang, _, _ := strings.Cut(locale, "-")
					l.localized(page, page+file, title+" · "+strings.ToUpper(kind), "Blender Foundation · 3D", "document", lang)
				}
			}
			return nil
		}
	}
}

package crawler

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"github.com/abadojack/whatlanggo"
	"golang.org/x/text/language"
)

// Prefer an explicit BCP 47 tag. Only infer a language from sufficiently
// long prose, never from a hostname or file extension.
func pageLanguage(doc *goquery.Document, m pageMeta) string {
	for _, v := range []string{
		doc.Find("html").AttrOr("lang", ""), doc.Find("html").AttrOr("xml:lang", ""),
		doc.Find("meta[property='og:locale']").First().AttrOr("content", ""),
		doc.Find("meta[http-equiv='content-language'],meta[http-equiv='Content-Language']").First().AttrOr("content", ""),
		doc.Find("body").AttrOr("lang", ""), doc.Find("main[lang],article[lang]").First().AttrOr("lang", ""),
	} {
		v, _, _ = strings.Cut(v, ",")
		v = strings.ReplaceAll(strings.TrimSpace(v), "_", "-")
		if v == "" || len(v) > 20 {
			continue
		}
		if tag, err := language.Parse(v); err == nil && tag != language.Und {
			return tag.String()
		}
	}
	sample := cut(m.Title+" "+m.Description+" "+m.Text, 1000)
	letters := 0
	for _, r := range sample {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters >= 48 {
		info := whatlanggo.Detect(sample)
		if info.IsReliable() {
			return info.Lang.Iso6391()
		}
	}
	return ""
}

// Shared by the ranking and title filters. A localized download button
// should lead to a file, never become its title.
const downloadWords = `下载|下載|ダウンロード|다운로드|download(?:s| now)?|herunterladen|télécharg(?:er|ements?)|descarga(?:r|s)?|baixar|scarica(?:re)?|скачать|загрузить|завантажити|pobierz|stáhnout|\bindir\b|unduh|tải xuống|ดาวน์โหลด|تحميل|تنزيل|دانلود|डाउनलोड|ডাউনলোড|λήψη|descărcare|ladda ner|télécharger gratuitement|pobierz plik|preuzmi|prenesi|stiahnuť|letöltés|descarcă|lataa|hent fil|last ned|baixar arquivo|muat turun|uzmi|изтегли|преузми|звантажити|κατεβάστε|הורדה|بارگیری|ڈاؤن لوڈ|பதிவிறக்கம்|డౌన్‌లోడ్|ഡൗൺലോഡ്|ডাউনলোড করুন|pakua|télécharger le fichier|(?:baixe|descargar) ahora`

var downloadAction = regexp.MustCompile(`(?i)^\s*(?:` + downloadWords + `)(?:\s+(?:gratis|grátis|gratuit|бесплатно|file|now|zip|mp3|mp4|torrent))?\s*$`)
var resourceText = regexp.MustCompile(`(?i)` + downloadWords + `|磁[力链]|网盘|云盘|资源|合集|[0-9]{3,4}p|magnet|ed2k|torrent|release|dataset|ebook|epub|软件|开源|分享|データセット|電子書籍|공유 링크|토렌트|торрент|магнитная ссылка|enlace magnético|lien magnet|رابط التحميل|tệp đính kèm|wolne lektury|otwarte dane|opendata|öppna data|avoimet aineistot|otvorené dáta|buku elektronik|e-kirja|नि:शुल्क|βιβλία|下載檔案`)
var nextLabel = regexp.MustCompile(`(?i)^(?:next(?: page)?|下一页|下一頁|次へ|次のページ|다음|siguiente|suivant[e]?|weiter|nächste|próxim[ao]|successiv[ao]|далее|следующая|następna|sonraki|berikutnya|tiếp theo|التالي|بعدی|अगला|ถัดไป|další|ďalšia|următoarea|volgende|nästa|neste|næste|seuraava|következő|επόμενη|наступна|следваща|sljedeća|seterusnya|הבא|পরবর্তী|اگلا|அடுத்து|inayofuata)$`)

func downloadTarget(u *url.URL, a *goquery.Selection) bool {
	return resourceText.MatchString(u.Path) || resourceText.MatchString(a.Text()) || resourceText.MatchString(a.AttrOr("title", "")) || resourceText.MatchString(a.AttrOr("aria-label", ""))
}

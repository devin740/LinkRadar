package classify

import (
	"regexp"
	"strings"
)

// Go's \b is ASCII-only. Keep combining marks inside words, and let
// unsegmented scripts use complete phrases without a space on either side.
func vocab(separated, contiguous string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^\pL\pM\pN])(?:` + separated + `)(?:$|[^\pL\pM\pN])|(?:` + contiguous + `)`)
}

var chapterContainer = regexp.MustCompile(`(?i)(?:^| )(?:epub|mobi|azw3|m4b|cbz|cbr|fb2|pdf)(?: |$)|マンガ|漫画|小說|小説|웹툰`)
var titleSeparators = strings.NewReplacer("_", " ", ".", " ", "　", " ")

var international = []struct {
	resource, website string
	pattern           *regexp.Regexp
}{
	{"document", "tech-dev", vocab(`manuel (?:technique|d’utilisation|utilisateur)|manual (?:del usuario|de usuario|do usuário)|manuale (?:utente|di istruzioni)|benutzerhandbuch|bedienungsanleitung|руководство пользователя|دليل المستخدم|hướng dẫn sử dụng|kullanım kılavuzu|panduan pengguna`, `取扱説明書|使用手冊|使用说明书|사용자 설명서|คู่มือการใช้งาน`)},
	{"paper", "research", vocab(`artículo científico|article scientifique|artigo científico|articolo scientifico|wissenschaftliche arbeit|научная статья|بحث علمي|bilimsel makale|bài báo khoa học`, `学術論文|學術論文|学术论文|학술 논문|บทความวิจัย`)},
	{"audiobook", "read-ebook", vocab(`audiolibros?|livres? audio|hörbücher|hörbuch|audiolibr[oi]|livros? falados?|livres? sonores?|аудиокниг[аи]|аудіокниг[аи]|كتاب صوتي|کتاب صوتی|sesli kitap|sách nói|buku audio|audioboek|ljudbok|lydbok|äänikirja|książka audio|audiokniha|hangoskönyv|ηχητικό βιβλίο|ऑडियोबुक|অডিওবুক|ஒலிப்புத்தகம்`, `オーディオブック|오디오북|หนังสือเสียง`)},
	{"book", "read-ebook", vocab(`libros? electrónicos?|livres? numériques?|e-bücher|livros? digitais|электронн(?:ая книга|ые книги)|كتاب إلكتروني|كتب إلكترونية|e-kitap|sách điện tử|buku digital|buku elektronik|książk[ia] elektroniczn[ae]|e-kniha|elektronická kniha|e-kirja|e-bok|ηλεκτρονικό βιβλίο|електронна книга|ספר דיגיטלי|ই-বুক|மின்னூல்|ई-पुस्तक`, `電子書籍|電子図書館|전자책|電子書庫|หนังสืออิเล็กทรอนิกส์`)},
	{"course", "edu-course", vocab(`cursos? (?:de|en línea|online)|cours (?:de|en ligne)|online-kurs|videokurs|corso di|видеоурок(?:и)?|видеокурс|онлайн-курс|درس آموزشی|دورة تدريبية|دورات تعليمية|kursu|khóa học|kursus online|kurs online|kurz online|online cursus|videolektion|verkkokurssi|онлайн курс|μάθημα|অনলাইন কোর্স|ऑनलाइन पाठ्यक्रम|آن لائن کورس|kozi mtandaoni|ऑनलाइन कोर्स|(?:урок|lección|leçon|aula|lektion|درس|पाठ|bài học|lekcja|lekce|lezione|lição|oppitunti|பாடம்|পাঠ|somo)[ .-]*\pN+`, `網路課程|線上課程|オンライン授業|オンライン講座|第[0-9]+講|온라인 ?(?:강좌|강의|수업)|동영상 강의|หลักสูตรออนไลน์|บทเรียน(?:ที่)?[ .-]*\pN+`)},
	{"documentary", "video", vocab(`documentary|documentaries|documental(?:es)?|documentaire(?:s)?|dokumentarfilm|documentário|documentario|документальный фильм|фيلم وثائقي|مستند علمی|belgesel|phim tài liệu|film dokumenter|film dokumentalny|dokumentární film|dokumentärfilm|dokumenttielokuva|ντοκιμαντέρ|документален филм|ডকুমেন্টারি|ஆவணப்படம்|वृत्तचित्र`, `紀錄片|紀録片|ドキュメンタリー|다큐멘터리|สารคดี`)},
	{"tv", "video", vocab(`(?:temporada|episodio|épisode|saison|staffel|folge|сезон|серия|серія|sezon|bölüm|الحلقة|قسمت|एपिसोड|tập|musim|odcinek|avsnitt|aflevering|episodul|jakso|επεισόδιο|епізод|capítulo|episódio|puntata|பாகம்|পর্ব|ตอน)[ .-]*\pN+`, `시즌 ?[0-9]+|ตอนที่ ?[0-9]+`)},
	{"dataset", "resource", vocab(`open data (?:corpus|portal|repository)|research corpus|data repository|conjunto de da[dt]os|datos abiertos|dados abertos|données ouvertes|jeu de données|offene daten|datensatz|открытые данные|набор данных|відкриті дані|البيانات المفتوحة|مجموعة بيانات|açık veri|bộ dữ liệu|data terbuka|otwarte dane|zbiór danych|otevřená data|opendataportaal|öppna data|avoimet aineistot|åpne data|åbne data|ανοικτά δεδομένα|date deschise|otvoreni podaci|открити данни|відкритий набір даних|کھلا ڈیٹا|উন্মুক্ত উপাত্ত|திறந்த தரவு|डेटासेट`, `データセット|オープンデータ|공공데이터|데이터셋|資料集下載|ชุดข้อมูล`)},
	{"software", "res-soft", vocab(`logiciel libre|télécharger des logiciels|programas para windows|programmi gratuiti|kostenlose software|software livre|software gratuito|бесплатные программы|программы для windows|تحميل برامج|دانلود نرم افزار|phần mềm miễn phí|perangkat lunak|सॉफ्टवेयर डाउनलोड`, `フリーソフト|ソフトウェア配布|소프트웨어 다운로드|โปรแกรมฟรี`)},
	{"pcgame", "game-download", vocab(`pc games?|juegos para pc|jeux pc|jogos para pc|pc-spiele|игр[аы] для пк|ألعاب الكمبيوتر|bilgisayar oyunları|trò chơi máy tính`, `パソコンゲーム|PCゲーム|PC 게임|เกมพีซี`)},
	{"music", "music", vocab(`álbum musical|musique libre|álbum completo|musica gratuita|музыкальный альбом|скачать музыку|ألبوم موسيقي|دانلود آهنگ|albüm indir|tải nhạc`, `專輯下載|音楽配信|音楽アルバム|음악 앨범|ดาวน์โหลดเพลง`)},
	{"sourcecode", "tech-oss", vocab(`código (?:fuente|fonte)|code source|quellcode|исходный код|вихідний код|كود المصدر|kaynak kodu|mã nguồn|kode sumber|kod źródłowy|zdrojový kód|broncode|källkod|lähdekoodi|πηγαίος κώδικας|קוד מקור|सोर्स कोड|সোর্স কোড|மூலக் குறியீடு`, `ซอร์สโค้ด|原始碼|ソースコード|소스 코드`)},
}

// Classify only complete catalogue names from known series. An arbitrary
// ABC-123, year, model number, URL or mention in prose is not an age label.
// Both title and representative basename have already been width-folded.
const adultSeries = `dsod|ssis|ssni|sspd|sone|ipx|ipzz|midv|mide|stars|abp|abw|abf|pred|pppd|juq|jul|jux|juy|meyd|miae|mimk|dasd|dass|fsdss|snis|oksn|ebod|hmn|hnd|wanz|ure|venu|ipz|adn|atid|rbd|shkd|sdjs|sdde|dvdms|urec|mird|miaa|miab|cawd|mogi|sivr|ipvr|kawd|kame|pbd|jufe|focs|nacr|gana|mium|siro|s-cute`

var adultNumber = regexp.MustCompile(`^(?:[[(【] *)?(?:(?:` + adultSeries + `)[-‐‑–—_. ]?0?[0-9]{3}|fc2[-_ .]?ppv[-_ .]?[0-9]{5,8})(?: *[\])】])?(?:[-_ .]+(?:c|uc|ch|sub|hd|4k|uhd|720p|1080p|2160p|x26[45]|h26[45]|uncensored|字幕|中字|中文字幕|part[0-9]{1,2}))*(?:\.(?:mp4|mkv|avi|wmv|mov|m4v|ts|webm))?$`)

func catalogCode(name string) bool {
	if len(name) > 192 || !strings.ContainsAny(name, "0123456789") {
		return false
	}
	name = strings.TrimSuffix(strings.TrimSpace(name), ".torrent")
	return adultNumber.MatchString(name)
}

var explicitInternational = vocab(`films? (?:pour adultes|pornographiques?)|películas? (?:para adultos|porno)|filmes? (?:para adultos|pornográficos?)|film per adulti|erotikfilme?|pornofilme?|filme? für erwachsene|фильмы для взрослых|порнофильм[ы]?|أفلام إباحية|phim người lớn`, `成人電影|成人動畫|成人向け動画|アダルト映画|성인 영화|성인 동영상|หนังผู้ใหญ่`)

// Single brand mentions, clothing, dance and medical terms are ambiguous.
// Require a release context or two independent explicit signals. Match only
// titles and representative filenames, never a page footer or link URL.
var streamBrand = regexp.MustCompile(`\b(?:strip[ .-]?chat|chaturbate|bongacams|livejasmin|myfreecams|jvid)\b`)
var explicitDanceContext = regexp.MustCompile(`(?:网红|網紅|主播|直播|福利|录屏|錄屏|合集|热舞|熱舞|私拍|全裸|平台|秀场|秀場|露点|露點|脱衣|脫衣|裸聊|抖音|大秀|激情|性感|\bbj\b)`)
var streamRelease = regexp.MustCompile(`裸舞|裸聊|全裸|自拍|女神|錄播|录播|写真|寫真|露點|露点|福利|内衣|內衣|秀场|合集|无码|無碼|無遮|无遮|大秀|私拍|主播|直播|錄屏|录屏|流出|外流|情趣|性愛|性爱|\b(?:camshows?|webcam|cam[ .-]?(?:show|recording)|nudes?|uncensored|leaked)\b`)
var explicitPair = regexp.MustCompile(`(?:口爆|口交|深喉|顏射|颜射|中出|内射|內射)[ .·+/-]{0,4}(?:吞精|潮吹)|潮吹[ .·+/-]{0,4}(?:口爆|口交|顏射|颜射|中出|内射|內射)|全裸[ .-]*(?:無遮|无遮|無碼|无码)|(?:無碼|无码)(?:性愛|性爱|性交)|(?:網紅|网红|主播|直播|bj)[ .-]*(?:bj)?裸舞|(?:裸舞|裸聊)[ .-]*(?:直播|大秀|合集)|(?:야동|성인물)[ .-]*(?:모음|영상)|(?:無修正|無碼)(?:エロ動画|動画集)`)

// Match a release phrase, not an isolated platform, garment or occupation.
var explicitRelease = regexp.MustCompile(`(?:[约約]炮[ .·-]*(?:ai[ .·-]*)?色[剧劇]|色[剧劇]吃瓜[网網]|套路直播.{0,65}(?:模[拟擬]榨|足榨|耳光道具|踢[档襠裆]sp|人型狗|[调調]教|裸聊)|[骚騷][货貨].{0,20}(?:反差婊|黑[丝絲]|露[点點])|大尺度.{0,5}(?:[写寫]真集|私拍|裸照)|(?:[绿綠]帽|肉便器|ntr).{0,18}(?:淫妻|母狗|肉便器)|成年コミック|成人向け同人誌|\b(?:pussy[ .-]+fuck(?:ing)?|xxx[ .-]+(?:imageset|web[ .-]?dl|mp4|porn)|(?:hypnosis[ .-]+)?sex with .{1,48}\d+ (?:pics|photos)|(?:nude|naked)[ .-]+(?:camshow|leaks?|photoset)|seduced for sex)\b)`)

// A catalog ID inside a longer title needs independent release context.
var describedRelease = regexp.MustCompile(`^(?:\[(?:hd|fhd|4k|1080p|中文字幕)\] *)?(?:` + adultSeries + `)[-. ]?0?[0-9]{3}\b.{0,120}(?:オナニー|中出し|無修正|アダルト|エロ動画|痴漢|絶頂|无码|無碼)`)
var releaseSeparators = strings.NewReplacer("_", " ", "\u200b", "", "\ufeff", "")

var explicitDistribution = regexp.MustCompile(`(?i)\b(?:brazzers|bangbros|pornhub|xhamster|redtube|chaturbate|pornstars?|pornclips?|sex[- .]?tapes?|hardcore[- .]sex|csam)\b|色情合集|成人资源合集|成人資源合集|未成年.{0,8}(?:裸照|色情|性爱视频|性影片)|児童ポルノ|無修正(?:動画|流出)|成人视频`)

func explicitMedia(name string) bool {
	name = releaseSeparators.Replace(name)
	return explicitDistribution.MatchString(name) || describedRelease.MatchString(name) || explicitRelease.MatchString(name) || adultMedia.MatchString(name) || explicitInternational.MatchString(name) || explicitPair.MatchString(name) || (strings.Contains(name, "裸舞") && explicitDanceContext.MatchString(name)) || (streamBrand.MatchString(name) && streamRelease.MatchString(name))
}

func languageScores(site bool, title string, scores map[string]float64) []Evidence {
	var matches []Evidence
	title = titleSeparators.Replace(title)
	for _, rule := range international {
		cat := rule.resource
		if site {
			cat = rule.website
		}
		if term := rule.pattern.FindString(title); term != "" {
			// An episode-like chapter number in a book or comic is weak evidence.
			if !site && cat == "tv" && chapterContainer.MatchString(title) {
				continue
			}
			const weight = 1.05
			scores[cat] += weight
			matches = append(matches, Evidence{cat, "feature", strings.TrimSpace(term), weight})
		}
	}
	return matches
}

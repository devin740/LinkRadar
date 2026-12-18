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
	{"audiobook", "read-ebook", vocab(`audiolibros?|livres? audio|hörbücher|hörbuch|audiolibri|аудиокниг[аи]|аудіокниг[аи]|كتاب صوتي|کتاب صوتی|sesli kitap|sách nói|buku audio|audioboek|ljudbok|lydbok|äänikirja|książka audio|audiokniha|hangoskönyv|ηχητικό βιβλίο|ऑडियोबुक|অডিওবুক|ஒலிப்புத்தகம்`, `オーディオブック|오디오북|หนังสือเสียง`)},
	{"book", "read-ebook", vocab(`libros? electrónicos?|livres? numériques?|e-bücher|livros? digitais|электронн(?:ая книга|ые книги)|كتاب إلكتروني|كتب إلكترونية|e-kitap|sách điện tử|buku digital|buku elektronik|książk[ia] elektroniczn[ae]|e-kniha|elektronická kniha|e-kirja|e-bok|ηλεκτρονικό βιβλίο|електронна книга|ספר דיגיטלי|ই-বুক|மின்னூல்|ई-पुस्तक`, `電子書籍|電子図書館|전자책|電子書庫|หนังสืออิเล็กทรอนิกส์`)},
	{"course", "edu-course", vocab(`cursos? (?:de|en línea|online)|cours (?:de|en ligne)|online-kurs|videokurs|corso di|видеоурок(?:и)?|видеокурс|онлайн-курс|درس آموزشی|دورة تدريبية|دورات تعليمية|kursu|khóa học|kursus online|kurs online|kurz online|online cursus|videolektion|verkkokurssi|онлайн курс|μάθημα|অনলাইন কোর্স|ऑनलाइन पाठ्यक्रम|آن لائن کورس|kozi mtandaoni|ऑनलाइन कोर्स|(?:урок|lección|leçon|aula|lektion|درس|पाठ|bài học|lekcja|lekce|lezione|lição|oppitunti|பாடம்|পাঠ|somo)[ .-]*\pN+`, `オンライン講座|第[0-9]+講|온라인 강좌|동영상 강의|หลักสูตรออนไลน์`)},
	{"documentary", "video", vocab(`documentary|documentaries|documental(?:es)?|documentaire(?:s)?|dokumentarfilm|documentário|documentario|документальный фильм|фيلم وثائقي|مستند علمی|belgesel|phim tài liệu|film dokumenter|film dokumentalny|dokumentární film|dokumentärfilm|dokumenttielokuva|ντοκιμαντέρ|документален филм|ডকুমেন্টারি|ஆவணப்படம்|वृत्तचित्र`, `ドキュメンタリー|다큐멘터리|สารคดี`)},
	{"tv", "video", vocab(`(?:temporada|episodio|épisode|saison|staffel|folge|сезон|серия|серія|sezon|bölüm|الحلقة|قسمت|एपिसोड|tập|musim|odcinek|avsnitt|aflevering|episodul|jakso|επεισόδιο|епізод|capítulo|episódio|puntata|பாகம்|পর্ব|ตอน)[ .-]*\pN+`, `시즌 ?[0-9]+|ตอนที่ ?[0-9]+`)},
	{"dataset", "resource", vocab(`open data (?:corpus|portal|repository)|research corpus|data repository|conjunto de da[dt]os|datos abiertos|dados abertos|données ouvertes|jeu de données|offene daten|datensatz|открытые данные|набор данных|відкриті дані|البيانات المفتوحة|مجموعة بيانات|açık veri|bộ dữ liệu|data terbuka|otwarte dane|zbiór danych|otevřená data|opendataportaal|öppna data|avoimet aineistot|åpne data|åbne data|ανοικτά δεδομένα|date deschise|otvoreni podaci|открити данни|відкритий набір даних|کھلا ڈیٹا|উন্মুক্ত উপাত্ত|திறந்த தரவு|डेटासेट`, `データセット|オープンデータ|공공데이터|데이터셋|ชุดข้อมูล`)},
	{"software", "res-soft", vocab(`logiciel libre|télécharger des logiciels|programas para windows|software livre|software gratuito|бесплатные программы|программы для windows|تحميل برامج|دانلود نرم افزار|phần mềm miễn phí|perangkat lunak|सॉफ्टवेयर डाउनलोड`, `フリーソフト|ソフトウェア配布|소프트웨어 다운로드|โปรแกรมฟรี`)},
	{"pcgame", "game-download", vocab(`pc games?|juegos para pc|jeux pc|jogos para pc|pc-spiele|игр[аы] для пк|ألعاب الكمبيوتر|bilgisayar oyunları|trò chơi máy tính`, `パソコンゲーム|PCゲーム|PC 게임`)},
	{"music", "music", vocab(`álbum musical|musique libre|álbum completo|musica gratuita|музыкальный альбом|скачать музыку|ألبوم موسيقي|دانلود آهنگ|albüm indir|tải nhạc`, `音楽配信|音楽アルバム|음악 앨범|ดาวน์โหลดเพลง`)},
	{"sourcecode", "tech-oss", vocab(`código (?:fuente|fonte)|code source|quellcode|исходный код|вихідний код|كود المصدر|kaynak kodu|mã nguồn|kode sumber|kod źródłowy|zdrojový kód|broncode|källkod|lähdekoodi|πηγαίος κώδικας|קוד מקור|सोर्स कोड|সোর্স কোড|மூலக் குறியீடு`, `ソースコード|소스 코드`)},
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

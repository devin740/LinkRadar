package classify

import "strings"

// A link to a download is common on otherwise unrelated sites. Prefer
// explicit subject evidence and leave the crawl decision to the crawler.
var siteTopics = []feature{
	f("ai", 2, "AI 工具", `\b(?:ai (?:tools?|assistants?|agents?|models?)|generative ai|ai[- ]powered (?:tools?|apps?)|outils d.ia)\b|人工智能工具|生成式人工智能|生成aiツール|인공지능 도구`),
	f("portal", 1.3, "工具与应用目录", `\b(?:(?:tools?|saas|products?|website|software|apps?|startup|business) director(?:y|ies)|product launch platform|discover the best tools|submit your website|annuaire de sites|directorio de sitios)\b|工具导航|站点导航|サイト集`),
	f("portal", 1.35, "数据门户", `\b(?:geoportals?|open ?data ?portals?|portale open ?data|geoportail|geodatenportal|portal de datos abiertos|portale cartografico|opendataportaal|geodatenatlas)\b|地理信息公共服务平台|开放数据门户|オープンデータポータル`),
	f("gov", 1.6, "公共机构", `\b(?:comune di|stadtverwaltung|ayuntamiento de|mairie de|municipality of|ministry of|ministerio de|ministère de|government of|gouvernement du)\b|人民政府|行政审批局|交通运输部|市役所|県庁`),
	f("tools-online", 1.4, "在线工具", `\b(?:online (?:converters?|calculators?|tools?|editor)|domain rating checker|unit converter|pdf converter|online file conversion|convertisseur en ligne)\b|在线转换器|在线计算器|オンライン変換`),
	f("shopping", 1.45, "网络商店", `\b(?:online (?:shop|store|marketplace)|boutique en ligne|tienda en línea|loja (?:virtual|online)|negozio online|onlineshop)\b|オンラインショップ|网上商城|线上商城|網路商店|인터넷 쇼핑몰`),
	f("video-online", 1.45, "视频平台", `\b(?:video sharing platform|watch videos online|video streaming service|videos on tiktok)\b|在线视频平台|動画共有サービス`),
	f("tech-oss", 1.9, "开源项目与发行版", `\b(?:free and open[ -]source|open[ -]source (?:software|projects?|applications?|technologies|communities|repositories|code hosting)|linux distributions?|linux distro|almalinux|opensuse|netbsd|freebsd|f-droid|debian|fedora project|arch linux)\b|开源社区|开源项目|オープンソース`),
	f("tech-dev", 1.4, "开发文档", `\b(?:developer documentation|read the docs|developer center|api reference|software development|programming languages?|developer tools|developers portal)\b|开发者文档|開発者向け|개발자 센터`),
	f("reading", 1.6, "图书馆与藏书", `\b(?:digital library|public library|national library|bibliothèque nationale|biblioteca digital|bibliothèque numérique|digital collections)\b|数字图书馆|国立国会図書館|도서관`),
	f("read-ebook", 1.7, "有声书与电子书", `\b(?:audiobooks?|audio books?|librivox|digitalbook|e-?books?)\b|有声读物|有聲書`),
	f("music", 1.8, "授权音乐与音效", `\b(?:stock music|royalty[ -]free music|music production|sound effects|no copyright music|music streaming|independent music)\b|音效素材|音楽素材`),
	f("education", 1.35, "大学与研究机构", `\b(?:university (?:of|press)|university$|research institute|université de|universidad de|universidade de|hochschule)\b|大学校|大学官网|大学ホームページ|研究所`),
	f("edu-course", 1.45, "开放课程", `\b(?:open courseware|opencourseware|online courses|e-learning|online learning|learning platform|cours en ligne)\b|公开课程|在线课程`),
	f("design-asset", 1.4, "设计资源", `\b(?:stock photos?|stock images?|vector illustrations?|free icons?|graphic assets?|stock footage)\b|设计素材|フリー素材`),
	f("news", 1.2, "新闻报道", `\b(?:breaking news|latest news|daily news|world news|noticias de hoy|dernières actualités|aktuelle nachrichten)\b|最新ニュース|国际新闻|即時新聞`),
	f("tech-security", 1.4, "信息安全", `\b(?:cybersecurity|cyber security|information security|network security)\b|网络安全|情報セキュリティ`),
	f("res-bt", 1.6, "种子索引", `\b(?:torrent tracker|torrent search|torrent index|bittorrent community|anime torrents)\b`),
	f("adult", 3, "明确成人站点", `\b(?:porn videos?|adult (?:movies|videos|photos)|xxx videos?|amateur porn|pornography site|(?:this )?website is for adults only)\b`),
}

func siteScores(title, desc string, scores map[string]float64) []Evidence {
	var evidence []Evidence
	for _, ft := range siteTopics {
		w := ft.weight
		if !ft.re.MatchString(title) {
			if !ft.re.MatchString(desc) {
				continue
			}
			w *= .74
		}
		scores[ft.cat] += w
		evidence = append(evidence, Evidence{ft.cat, "topic", ft.name, round(w)})
	}
	return evidence
}

func workScores(in Input, scores map[string]float64) []Evidence {
	if strings.EqualFold(in.UpstreamType, "arxiv") {
		scores["paper"] += 1.6
		return []Evidence{{"paper", "upstream_type", "arxiv", 1.6}}
	}
	return nil
}

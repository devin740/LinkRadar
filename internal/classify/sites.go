package classify

import "strings"

// A link to a download is common on otherwise unrelated sites. Prefer
// explicit subject evidence and leave the crawl decision to the crawler.
var siteTopics = []feature{
	f("research", 1.25, "开放数据服务", `^opendata(?: [a-z]{2,8})?$`).unless(`portal`),
	f("research", 1.55, "科研与数据机构", `\b(?:research (?:institute|council|foundation)|science (?:institute|foundation)|scientific (?:institute|society)|data observatory|digital repository|institut de recherche|centro de investigación|instituto de pesquisa|forschungsinstitut)\b|研究資料庫|科学研究所|科學研究所|研究開発機構|研究データ|연구 데이터|научный институт`),
	f("travel", 1.65, "机票与酒店比价", `\b(?:flight comparison|compare flights|cheap flights|compare hotel prices|flugsuche|comparateur de vols|vuelos baratos)\b|机票比价|機票比價|航空券比較|항공권 검색`),
	f("reading", 1.5, "电子图书馆", `\b(?:biblioteca digital|bibliothèque numérique|biblioteca virtual|digitale bibliothek|biblioteca digitale|digital libraries)\b|электронная библиотека|電子図書館|電子圖書館|数字图书馆|디지털 도서관|ห้องสมุดดิจิทัล`),
	f("research", 1.65, "研究数据与学术出版", `\b(?:entryscape catalog|open data|open datasets?|open science|research (?:data|group|lab|center|centre|network|projects?|portal|articles?)|data(?:set)? (?:repository|catalog(?:ue)?|archive|collections?|hub|bank)|institutional repository|dspace|dataverse|peer.reviewed|scientific (?:journal|research|publications?)|academic journals?|journal of|preprints?|données de recherche|datos abiertos|dados abertos|offene daten|dati aperti|forschungsdaten|repositorio institucional)\b|科研数据|科研成果|学术期刊|科学研究|数据开放|オープンデータ|学術情報|연구소|открытые данные|بيانات مفتوحة`),
	f("research", 1.45, "地理与气象数据", `\b(?:geoserver|arcgis|maptiler server|geonode|geodata portal|geo ?data|geospatial|geonetwork|spatial data|geoinformation|gis (?:data|portal|services)|earth observation|meteorological|climate data|wis 2\.0 in a box|geodaten|datos geográficos)\b|地理信息系统|气象数据|地理空間情報`),
	f("company", 1.15, "企业名称与品牌", `有限公司|有限责任公司|股份公司|企业集团|股份有限|集团公司|株式会社|合同会社|주식회사|\b(?:co[., ]+ltd|corporate (?:website|profile)|company profile|gmbh|corporation|pte ltd|limited company|official brand site|industrial solutions|manufacturer of)\b`),
	f("culture", 1.45, "博物馆与文化机构", `\b(?:museums?|musée|museo|museu|art gallery|gallery of art|art institute|cultural heritage|performing arts|opera house|national archives|kunsthalle|bibliothèque patrimoniale)\b|博物[馆館]|美[术術][馆館]|艺术中心|文化遗产|문화재|미술관|музей`),
	f("tech-dev", 1.35, "软件开发与文档", `\b(?:api docs|api documentation|developer portal|developers? guide|documentation(?: home| site)?|documentation (?:for|of)|software library|package registry|web framework|programming tutorials?|software engineering|source code|programmers?|documentation technique)\b|技术文档|接口文档|開発者|プログラミング|개발자|документация`),
	f("tech-oss", 1.4, "自由软件与社区", `\b(?:open.source|free software|gnu linux|linux kernel|linux users|foss community|linux foundation|software libre|logiciel libre|software livre|freie software)\b|自由软件|开源软件|自由軟體|オープンソース|오픈 소스`),
	f("tech-cloud", 1.35, "主机与托管", `\b(?:cloud computing|cloud hosting|web hosting|vps hosting|dedicated servers?|managed hosting|cloud infrastructure|hébergement web)\b|云主机|云平台|クラウドサービス`),
	f("education", 1.4, "高等教育", `\b(?:university|universities|universidad|universidade|universität|université|universiteit|college of|institute of technology|faculty of|graduate school|polytechnic|universitas|politecnico di)\b|高等学校|大学院|대학교|университет|جامعة `),
	f("gov", 1.45, "公共服务", `\b(?:city of|county of|municipal government|municipal council|city council|federal administration|public administration|statistics office|official government|ville de|gemeente|prefeitura de|pemerintah|dipartimento della)\b|区人民政府|自治体|市公式|公共服务网|人民法院|人民检察院|공공기관`),
	f("health", 1.35, "医疗与保健", `\b(?:healthcare|health care|public health|health services|hospitals?|medical (?:center|centre|association|school)|patient care|klinikum|hôpital|sanidad|saúde)\b|综合医院|人民医院|医疗服务|卫生健康|医療法人|病院|병원|больница`),
	f("finance", 1.35, "金融服务", `\b(?:online banking|financial (?:services|markets)|investment management|credit union|central bank|stock exchange|banque|banca online)\b|证券交易|投资管理|银行股份|金融服务|証券取引`),
	f("life-job", 1.4, "招聘", `\b(?:job (?:search|board|openings)|find jobs|career opportunities|stellenangebote|offres d.emploi|ofertas de empleo)\b|人才招聘|求职招聘|求人情報`),
	f("travel", 1.4, "旅行与旅游", `\b(?:travel (?:guide|blog|deals)|flights and hotels|hotel bookings?|official tourism|tourist information|tourisme|turismo|reiseführer)\b|旅游攻略|旅行社|観光情報|観光協会|관광정보`),
	f("news", 1.3, "新闻媒体", `\b(?:news (?:and|headlines|today|agency|updates)|newspaper|press agency|noticias|notícias|actualités|nachrichten|giornale|berita terkini)\b|新聞社|新闻中心|ニュースサイト|最新消息|новости|أخبار`),
	f("blog", 1.15, "独立博客", `\b(?:personal (?:blog|website)|my blog|tech blog|weblog|blog (?:de|of)|['’]s blog|blog personnel)\b|个人主页|个人博客|個人部落格|技術ブログ|公式ブログ`),
	f("comm-social", 1.3, "社交网络", `\b(?:social network|social media platform|fediverse|mastodon server|online community|discussion board|discussion forum)\b|社交网络|コミュニティサイト`),
	f("reading", 1.35, "图书与出版", `\b(?:library catalog|libraries|university library|publishing house|book publishers?|bookstore|biblioteca|bibliothek|bibliothèque|livres en ligne)\b|出版社|図書館|图书馆|圖書館|书店|библиотека`),
	f("sports", 1.35, "体育赛事", `\b(?:football club|baseball league|basketball league|sports news|live scores|olympic games|premier league)\b|体育赛事|足球俱乐部|スポーツニュース`),
	f("ai", 2, "AI 工具", `\b(?:ai (?:tools?|assistants?|agents?|models?)|generative ai|ai[- ]powered (?:tools?|apps?)|outils d.ia)\b|人工智能工具|生成式人工智能|生成aiツール|인공지능 도구`),
	f("portal", 1.3, "工具与应用目录", `\b(?:(?:tools?|saas|products?|website|software|apps?|startup|business) director(?:y|ies)|product launch platform|discover the best tools|submit your website|annuaire de sites|directorio de sitios)\b|工具导航|站点导航|サイト集`),
	f("portal", 1.35, "数据门户", `\b(?:geoportals?|open ?data ?portals?|portale open ?data|geoportail|geodatenportal|portal de datos abiertos|portale cartografico|opendataportaal|geodatenatlas)\b|地理信息公共服务平台|开放数据门户|オープンデータポータル`),
	f("gov", 2.05, "公共机构", `\b(?:comune di|stadtverwaltung|ayuntamiento de|mairie de|municipality of|ministry of|ministerio de|ministère de|government of|gouvernement du)\b|人民政府|行政审批局|交通运输部|市役所|県庁`),
	f("tools-online", 1.4, "在线工具", `\b(?:online (?:converters?|calculators?|tools?|editor)|domain rating checker|unit converter|pdf converter|online file conversion|convertisseur en ligne)\b|在线转换器|在线计算器|オンライン変換`),
	f("shopping", 1.9, "网络商店", `\b(?:online (?:shop|store|marketplace)|boutique en ligne|tienda en línea|loja (?:virtual|online)|negozio online|onlineshop)\b|オンラインショップ|网上商城|线上商城|網路商店|인터넷 쇼핑몰`),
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

func siteScores(title, desc string, hints map[string]bool, scores map[string]float64) []Evidence {
	var evidence []Evidence
	for _, cat := range []string{"tech-dev", "blog", "research", "edu-school", "gov"} {
		if hints["site:"+cat] {
			scores[cat] += 1.1
			evidence = append(evidence, Evidence{cat, "domain", "site:" + cat, 1.1})
		}
	}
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

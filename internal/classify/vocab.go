package classify

import (
	"regexp"
	"strings"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Facet vocabularies per top-level category: every section has its own dimensions (a film
// has 题材/地区/年份, software has 用途/版本, a game 类型/特性 …), so a section never shows
// another section's values (no "动作" under 软件).

// Dimension is one facet row of a section.
type Dimension struct {
	Key   string // query parameter: genre | region | year | fmt
	Label string // row label (translated in the UI)
	Terms []Term
}

// Term is one facet value and how it is recognised in a title or description.
type Term struct {
	Tag string
	re  *regexp.Regexp
}

func terms(pairs ...string) []Term {
	out := make([]Term, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, Term{Tag: pairs[i], re: regexp.MustCompile("(?i)" + pairs[i+1])})
	}
	return out
}

// Titles and publisher service categories supply topics independently of
// language detection. A Traditional Chinese title alone is not file evidence.
var datasetTopics = terms(
	"交通", `交通|運輸|运输|旅客|航班|航運|渡輪|渡轮|港口|航线|船舶|航線|行車|巴士站|駕駛|客運量|空運|航空|貨運|貨櫃|客運|車輛|車站|铁路|鐵路|停車|巴士|空港|道路|항공|교통|\b(?:transports?|traffic|transit|railways?|airports?|vehicles?|parking|buses|verkehr|transporte)\b`,
	"环境", `環境|环境|能源|電力|電力|降雨|溫度|潮汐|濕度|海面|廢物|風速|波浪|回收|海水|污水|水位|廢棄物|氣象|氣溫|天氣|气象|氣候|氣質素|空氣|空气|水質|雨量|污染|排放|気象|環保|환경|\b(?:environment|climate|weather|air quality|pollution|emissions|rainfall|umwelt|environnement|clima)\b`,
	"医学健康", `醫療|医疗|醫院|医院|衛生|卫生|健康|疾[病患]|疫苗|診所|保健|薬局|의료|\b(?:health|healthcare|hospitals?|clinics?|disease|mortality|santé|gesundheit|salud)\b`,
	"教育", `教育|學校|学校|獎學金|奖学金|學位|學費|學科|學[生院]|課程|课程|大学|大學|教師|幼稚園|幼兒園|교육|\b(?:education|schools?|universities|students?|éducation|bildung|educación)\b`,
	"经济", `經濟|经济|工資|工时|工時|僱員|雇员|薪酬|薪金|失业|就业|勞工|貧窮|財經|企業|公司註冊|商業登記|行業|業務表現|業務展望|信貸|工業生產|統計處物價|零售|商品進口|商品出口|物業價格|物業租金|生產總值|本地生產|收支平衡|通脹|貨幣|銀行|財務|金融|貿易|贸易|物價|物价|消費|進出口|稅收|財政|預算|勞動|就業|失業|経済|경제|\b(?:economy|economic|employment|unemployment|trade|finance|budget|economía|économie|wirtschaft)\b`,
	"人口", `人口|戶籍|户籍|出生人數|婚姻|普查|인구|\b(?:populations?|demographics?|census|households?|población|bevölkerung)\b`,
	"公共安全", `公共安全|治安|犯罪|火警|消防|救援|災害|刑事|警察|범죄|\b(?:public safety|crime|emergency services|police)\b`,
	"文化", `文化|藝術|艺术|音樂|器樂|戲劇|古物|文化遺產|圖書館|图书馆|博物館|博物馆|古蹟|文物|문화|\b(?:culture|cultural|heritage|museums?|libraries)\b`,
	"城市规划", `城市規劃|城市规划|市區重建|都市計畫|都市計劃|法定圖則|規劃申請|土地利用|土地使用|樓宇|房屋|租住房|房地產|建築物|住宅|樓面面積|\b(?:urban planning|land use|zoning|housing)\b`,
	"旅游休闲", `旅遊|旅游|遊客|觀光|观光|公園|风景区|旅館|酒店|體育|游泳池|運動場|戶外康樂|\b(?:tourism|visitors|national parks?|recreation|hotels?)\b`,
	"地理", `地理|地圖|地图|地形|地籍|空間數據|空間資料|地址搜尋|地標|測繪|坐標|座標|地質|地政|지도|\b(?:geospatial|topographic|geological|gis|maps?|cartography)\b`,
)

// These are filename signals, not MIME assertions. Keep the underlying
// format visible alongside the compression format on the combined Files page.
var datasetFormat = Dimension{Key: "fmt", Label: "格式", Terms: terms(
	"XLSX", `\.xlsx\b`, "XLS", `\.xls\b`, "ODS", `\.ods\b`, "PDF", `\.pdf\b`, "ZIP", `\.zip\b`,
	"KML", `\.kml\b`, "SHP", `\.shp\b`,
	"SQL", `\.sql\b`, "SQLite", `\.sqlite3?\b`, "DuckDB", `\.duckdb\b`,
	"JSONL", `\.(?:jsonl|ndjson)\b`, "JSON", `\.json\b`,
	"XML", `\.xml\b`, "TXT", `\.txt\b`, "CSV", `\.csv\b`, "TSV", `\.tsv\b`,
	"Parquet", `\.parquet\b`, "Arrow", `\.arrow\b`, "HDF5", `\.(?:h5|hdf5)\b`,
	"GeoJSON", `\.geojson\b`, "GeoPackage", `\.gpkg\b`, "ZIM", `\.zim\b`,
	"GZIP", `\.gz\b`, "BZIP2", `\.bz2\b`, "Zstandard", `\.zst\b`, "XZ", `\.xz\b`, "7z", `\.7z\b`,
)}

var materialGenres = terms(
	"壁纸", `壁纸|wallpaper`, "头像", `头像|avatar`, "表情包", `表情包`, "字体", `字体|font`, "PR模板", `pr\s*模板|premiere`,
	"AE模板", `ae\s*模板|after\s*effects|\.aep\b`, "PPT模板", `ppt\s*模板`, "LUT调色", `\blut\b|调色预设`, "音效", `音效|sfx|sound effect`,
	"图标", `图标|icon`, "插画", `插画|illustration`, "3D模型", `3d模型|c4d|模型|blender|\.(?:blend|glb|gltf|fbx|stl)\b`, "PSD", `psd|ps素材`, "免抠", `免抠|png`,
)

// Sections maps a top-level category slug to its facet dimensions. Video's 题材/地区 come
// from videoTags (stated ◎类别/◎产地 lines first), so only their vocabulary is listed here.
var Sections = map[string][]Dimension{
	"video": {
		{Key: "genre", Label: "题材"}, {Key: "region", Label: "地区"}, {Key: "year", Label: "年份"},
	},
	"software": {
		{Key: "genre", Label: "用途", Terms: terms(
			"办公", `\b(?:office|wps|word|excel|libreoffice|onlyoffice|productivity|spreadsheet|draw[.]io)\b|ppt|pdf|办公|文档|表格|思维导图|xmind`,
			"图像", `\b(?:graphics|gimp|inkscape|krita|image editor|photo editor|image viewer|screenshot)\b|photoshop|\bps\b|lightroom|图片|图像|影像編輯|画像編集|修图|抠图|看图|截图|画图|illustrator|\bai\b绘图|coreldraw|cad|3d\s*max|blender|maya`,
			"视频", `\b(?:webcam|video thumbnails?|video converter|video capture|videobearbeitung|video editor|video editing|shotcut|kdenlive|handbrake|screen recorder)\b|premiere|\bpr\b|after\s*effects|\bae\b|剪辑|剪映|视频编辑|视频缩略图|摄像头|攝影機|視訊攝影|影片剪輯|影片編輯|動画編集|動画変換|ウェブカメラ|동영상 편집|montage vidéo|edición de v[íi]deo|davinci|达芬奇|会声会影|录屏|格式工厂|转码|camtasia|\bobs\b`,
			"音频", `\b(?:audacity|audio editor|music production|audio recorder|audio converter|sound recorder|musescore)\b|audition|音频|音乐制作|录音|音訊編輯|録音|錄音|音声編集|变声|fl\s*studio|cubase|goldwave|音效|调音`,
			"影音播放", `media player|music player|播放器|potplayer|vlc|iina|影视盒|tvbox|影视仓|直播|听歌|音乐(软件|app)|酷狗|网易云|qq音乐`,
			"系统工具", `系统|优化|\b(?:utility|system tools|system monitor|backup|disk utility|powertoys|rufus|ventoy|file manager|syncthing)\b|清理|卸载|驱动|重装|\bpe\b|winpe|分区|磁盘|备份|还原|任务栏|右键|启动|ghost|dism`,
			"网络工具", `\b(?:firefox|chromium|microsoft edge|thunderbird|localsend|network|web browser|download manager)\b|浏览器|下载器|下载工具|idm|迅雷|\bbt\b|种子|aria2|代理|加速器|远程|ftp|ssh|网盘客户端|抓包`,
			"安全", `\b(?:security|password manager|encryption|privacy|keepassxc|authenticator)\b|杀毒|安全|防火墙|加密|解密|密码|隐私|360|火绒|卡巴斯基|eset`,
			"开发", `\b(?:ide|sdk|gcc|cmake|vscodium|neovim|nodejs|sqlite|rustup|golang|dbeaver|development|programming|compiler|python|notepad\+\+|android studio)\b|开发环境|開發工具|開発環境|개발 도구|entwicklungsumgebung|vscode|visual studio|jetbrains|idea|pycharm|android studio|xcode|\bgit\b|数据库|navicat|postman|编程|开发工具|源码`,
			"阅读学习", `\b(?:education|learning|dictionary|reader|ebook|joplin|notes|anki|translation)\b|阅读|小说|电子书|词典|翻译|学习|背单词|笔记|知识库|kindle|epub`,
			"社交通讯", `\b(?:chat|instant messaging|messenger|signal|telegram)\b|微信|qq|聊天|通讯|多开|分身|社交`,
			"输入法", `输入法|键盘|\bime\b|input method|入力方式|입력기`,
			"虚拟机", `虚拟机|vmware|virtualbox|parallels|模拟器|wsl`,
			"压缩解压", `压缩|解压|winrar|7-?zip|bandizip`,
			"数据恢复", `数据恢复|文件恢复|recovery|easyrecovery|diskgenius`,
		)},
		{Key: "fmt", Label: "版本", Terms: terms(
			"便携版", `便携|portable`, "专业版", `专业版|professional`,
			"中文版", `中文版|汉化|简体中文`, "安装版", `安装版|安装包|setup`, "精简版", `精简|lite`,
		)},
	},
	"game": {
		{Key: "genre", Label: "类型", Terms: terms(
			"动作", `动作|\bact\b|\baction\b|アクション|액션|acción|ação|azione|экшен|砍杀|格斗`, "角色扮演", `角色扮演|\brpg\b|arpg|jrpg`, "策略", `策略|战棋|strategy|strategies|stratégie|estrategia|strategie|ストラテジー|전략|стратегия|slg|\brts\b|策略战争|即时战略`,
			"模拟经营", `模拟|simulation|シミュレーション|시뮬레이션|经营|养成|种田|建造|simulator|tycoon`, "射击", `射击|fps|tps|shooter|枪`, "赛车", `赛车|竞速|racing|极品飞车|驾驶`,
			"体育", `体育|足球|篮球|fifa|nba|网球|高尔夫`, "冒险", `冒险|adventure|探索`, "解谜", `解谜|益智|puzzle|パズル|퍼즐|rompecabezas|головоломка|推理`,
			"恐怖", `恐怖|horror|生化危机|寂静岭`, "沙盒生存", `沙盒|生存|开放世界|sandbox|survival|minecraft|我的世界`,
			"卡牌", `卡牌|card|肉鸽|roguelike|rogue`, "音乐节奏", `音游|节奏|rhythm|音乐游戏`, "休闲", `休闲|消除|小游戏|casual`,
			"格斗", `格斗|拳皇|街霸|铁拳|fighting`, "恋爱", `恋爱|galgame|视觉小说|avg`,
		)},
		{Key: "fmt", Label: "特性", Terms: terms(
			"中文", `中文|汉化|简体`, "联机", `联机|多人|\b(?:online|co-?op|multiplayer)\b|局域网|連線|協力プレイ|멀티플레이`, "DLC", `dlc|全dlc|季票`,
			"MOD", `\bmod\b|模组|mods`, "修改器", `修改器|trainer|金手指|作弊`, "模拟器", `模拟器|emulator|\brom\b`,
		)},
		{Key: "year", Label: "年份"},
	},
	"course": {
		{Key: "level", Label: "学段", Terms: terms(
			"自主学习", `^kiwix · (?:wikiversity|freecodecamp|phet)_`, "高等教育", `高等教育|higher education|enseignement supérieur|educación superior|higher ed\b`,
			"学前教育", `幼儿园|幼小衔接|学前|早教|preschool|kindergarten|幼稚園|유치원`,
			"小学", `小学|小學|[一二三四五六1-6]年级|primary school|elementary school|小学校|초등학교|grundschule|école primaire|escuela primaria|scuola primaria|ensino fundamental|начальная школа|ประถมศึกษา`,
			"初中", `初中|初[一二三]|[七八九789]年级|中考|middle school|junior high|中学校|중학교|collège|escuela secundaria|scuola media|มัธยมต้น`,
			"高中", `高中|高[一二三]|高考|\bhigh school|senior high|高校生|高等学校|고등학교|lycée|gymnasium|bachillerato|ensino médio|liceo|старшая школа|มัธยมปลาย`,
			"大学本科", `大学|大學|本科|高等数学|大学生|undergraduate|bachelor|university|universität|université|universidad|universidade|università|бакалавр|대학교|มหาวิทยาลัย`,
			"研究生", `研究生|考研|硕士|碩士|博士|大学院|대학원|graduate school|postgraduate|doctoral|\bph\.?d\b|master.s degree|doctorat|maestría|mestrado|магистратура|ปริญญาโท`,
			"全年龄", `全年龄|全年齡|老少皆宜|all ages|tous âges|todas las edades|全年代向け|모든 연령`,
			"职业教育", `职业教育|职业技能培训|职场技能|技校|职高|中职|专科|高职|职业培训|vocational|apprenticeship|berufsausbildung|formation professionnelle|職業訓練`,
		)},
		{Key: "genre", Label: "学科", Terms: terms(
			"数学", `数学|數學|代数|微积分|几何|概率论|calculus|algebra|geometry|\b(?:optimization|statistics|probability|differential equations|linear systems|numerical methods|stochastic processes)\b|统计学|統計學|統計学|통계학|statistik|statistique|estadística|статистика|คณิตศาสตร์|\bmaths?\b|mathematics|mathématiques|matemática|mathematik|수학|математика`,
			"自然科学", `物理|化学|生物|地球科学|physics|chemistry|biology|astrophys|astronomy|quantum|geology|ecology|biochem|genetics|neuroscience|天文学|天文學|地質|생물학|biología|ciências naturais|naturwissenschaft|биология|วิทยาศาสตร์|chimie|biologie|physique|physik|física|物理学|화학|химия`,
			"人文社科", `历史|地理|政治|哲学|社会学|法学|geography|philosophy|sociology|\b(?:history|politics|political|literature|ethics|linguistics|anthropology|sociology|law|humanities|psychology|civilization|music|poetry)\b|歷史|哲學|文学|文學|역사|история|histoire|historia|geschichte`,
			"医学健康", `医学|药学|临床|解剖学|护理|急救|medical|medicine|nursing|first aid|médecine|medicina|의학`,
			"手工烹饪", `插花|花艺|花藝|陶艺|编织|生け花|꽃꽂이|ikebana|knitting|pottery|手工|木工|园艺|烘焙|烹饪|面点|烹調|cooking|baking|woodworking|gardening|cuisine|cocina|料理教室`,
			"工程技术", `电工|焊工|机械工程|建筑工程|电子工程|土木工程|engineering|electronics|thermodynamics|electrical|aerodynamics|mechanics|mechanical|circuits|工学|工程學|инженер|robotics|ingénierie|ingeniería|공학`,
			"编程开发", `\b(?:algorithms?|computer systems|computer networks|data structures|operating systems|programming|computer science)\b|演算法|程式設計|計算機科學|алгоритм|programação|informatica|プログラム|알고리즘|software development|programmation|programación|programmierung|プログラミング|프로그래밍|编程|python|java|前端|后端|golang|c\+\+|算法|开发|爬虫|数据结构|linux|运维|网络安全`,
			"人工智能", `machine learning|deep learning|artificial intelligence|機械学習|機器學習|人工知能|인공지능|apprentissage automatique|inteligencia artificial|künstliche intelligenz|искусственный интеллект|intelligenza artificiale|inteligência artificial|ปัญญาประดิษฐ์|人工智能|\bai\b|机器学习|深度学习|大模型|chatgpt|aigc|stable diffusion|midjourney`,
			"设计", `设计|photoshop|\bps\b|平面|\bui\b|\bux\b|插画|c4d|blender|室内设计|cad`,
			"摄影剪辑", `photography|video editing|摄影|拍摄|剪辑|调色|premiere|\bpr\b|达芬奇|vlog|短视频`, "办公技能", `excel|word|ppt|办公|wps|表格`,
			"外语", `英語|英会話|英語学習|영어|\b(?:elementary|intermediate|advanced|spoken) (?:french|spanish|english|chinese|german|japanese|italian)\b|英语|日语|韩语|法语|德语|口语|雅思|托福|四六级|单词`, "考研", `考研`, "公考", `公务员|考公|事业编|国考|省考|申论|行测`,
			"职业资格", `会计|cpa|注会|一建|二建|教资|法考|证券|基金|医考|执业`, "中小学", `小学|初中|高中|中考|高考|年级`,
			"经管理财", `\b(?:macro|micro)?economic(?:s|al)?\b|econometr|finance|financial|business|marketing|accounting|entrepreneur|management|monetary policy|commerce|econom[ií]a|économie|wirtschaft|ökonom|economia|экономик|経済|經濟|經管|경제|เศรษฐศาสตร์|理财|投资|股票|基金|经济|管理|营销|运营|电商|创业|副业`, "心理成长", `心理|情商|沟通|演讲|成长|思维`,
			"健身生活", `健身|瑜伽|减肥|烹饪|美食|育儿|养生`, "艺术音乐", `钢琴|吉他|唱歌|声乐|绘画|书法|音乐`,
		)},
	},
	"book": {
		{Key: "genre", Label: "题材", Terms: terms(
			"文学", `literature|essays|poetry|文学|文學|散文|诗|名著|文集`, "传记", `自传|回忆录|人物传记|biograph(?:y|ie)|memoirs|biografía|自伝`, "诗歌", `诗歌|诗词|诗集|詩集|詩詞|唐詩|宋詞|poems|poetry|poésie|poesía|gedichte`, "小说", `小说|小说集|长篇|[阿a]q[正别別][传傳]|[初二]刻拍案[惊驚]奇|[红紅青][楼樓][梦夢]|平妖[传傳]|老[残殘][游遊][记記]|三[国國]演[义義]|西[游遊][记記]|水[浒滸][传傳]|[长長]篇|小說|小説|소설|\b(?:novels?|fiction|romanzo|novela|roman|romance|short stories)\b|роман|นวนิยาย`, "玄幻仙侠", `玄幻|仙侠|修仙|修真`, "言情", `言情|甜宠|总裁|霸道`,
			"科幻", `科幻|三体|science fiction|science-fiction|ciencia ficción|サイエンスフィクション|공상 과학|научная фантастика`, "悬疑推理", `悬疑|推理|侦探|detective|mystery|krimi|mystère|misterio|探偵|추리|детектив|东野圭吾|阿加莎`, "武侠", `武侠|金庸|古龙`, "历史", `历史|史记|歷史|歴史|역사|史料|\bhistory\b|histoire|geschichte|historia|storia|история|história|帝国|传记`,
			"哲学", `哲学|思想|哲學|철학|philosoph|filosof|философ`, "心理", `心理`, "经管", `经济|管理|商业|营销|投资|理财|金融`, "科普", `科普|科学|宇宙|物理|生物`,
			"计算机", `编程|计算机|python|java|算法|数据库|linux|人工智能|深度学习|演算法|計算機|プログラミング|프로그래밍|computer science|programming|deep learning|pro git|algorithms|programmation|programación|programmierung|программирование`, "儿童", `儿童|绘本|童话|兒童|繪本|故事新[读讀]本|童[谣謠]|少[儿兒][读讀]物|童話|동화|juvenile|children.s|fairy tales|fables|märchen|contes|cuentos|сказки|少儿`, "漫画", `漫画|comic|manga`,
			"宗教", `宗教|佛典|佛教|聖經|圣经|buddhism|religion|theology|christianity`, "有声", `有声|广播剧|评书`,
		)},
		{Key: "fmt", Label: "格式", Terms: terms("EPUB", `epub`, "MOBI", `mobi`, "AZW3", `azw3`, "PDF", `pdf`, "TXT", `txt`)},
	},
	"music": {
		{Key: "genre", Label: "风格", Terms: terms(
			"流行", `流行|pop|华语|热歌|新歌`, "摇滚", `摇滚|rock`, "古典", `古典|classical|交响|钢琴曲`, "纯音乐", `纯音乐|轻音乐|instrumental|bgm`,
			"电子", `电子|edm|dj|电音|remix`, "民谣", `民谣|folk`, "爵士", `爵士|jazz|蓝调|blues`, "说唱", `说唱|rap|hip-?hop|嘻哈`,
			"影视原声", `原声|\bost\b|soundtrack|テーマ曲|主题曲|插曲`, "儿歌", `儿歌|童谣|早教`, "戏曲", `戏曲|京剧|越剧|黄梅戏|昆曲`, "经典老歌", `经典|老歌|怀旧|80年代|90年代`,
			"粤语", `粤语|广东歌`, "欧美", `欧美|billboard`, "日韩", `日语|韩语|kpop|jpop|日韩`,
		)},
		{Key: "fmt", Label: "格式", Terms: terms("FLAC", `flac`, "APE", `\bape\b`, "WAV", `wav`, "MP3", `mp3`, "DSD", `dsd|dsf|dff`, "Hi-Res", `hi-?res|24bit|192k`)},
	},
	"document": {
		{Key: "genre", Label: "类型", Terms: terms(
			"PPT", `ppt|演示|幻灯片|keynote`, "Word", `word|docx?\b`, "Excel", `excel|xlsx?\b|表格`, "PDF", `pdf`,
			"参考手册", `手[册冊]|[辞辭][典書]|字典|成語典|マニュアル|매뉴얼|handbuch|manuel de blender|руководство blender|manuale? (?:do |de )?blender|blender manual`, "论文", `thesis|research paper|dissertation|論文|논문|论文|毕业设计|开题|文献`, "报告", `report|world bank ·|world bank group|white paper|rapport annuel|报告|白皮书|研报|研究`, "简历", `简历`, "合同", `合同|协议`,
			"试卷题库", `exam papers?|question bank|试卷|真题|题库|习题|答案`, "教案课件", `教案|课件|讲义`, "标准规范", `标准|规范|\brfc [0-9]|国标|gb/?t`, "模板", `模板`,
		)},
	},
	"dataset":        {{Key: "genre", Label: "主题", Terms: datasetTopics}, datasetFormat},
	"source-archive": {datasetFormat, {Key: "genre", Label: "用途", Terms: terms("开发", `^cran ·|^go[0-9]+[.]`)}},
	"binary-archive": {datasetFormat, {Key: "genre", Label: "用途", Terms: terms("开发", `^go[0-9]+[.]`)}},
	"material":       {datasetFormat, {Key: "genre", Label: "类型", Terms: materialGenres}},
	// Files is a virtual section spanning datasets, materials and archives.
	"files": {datasetFormat, {Key: "genre", Label: "类型", Terms: append(materialGenres, datasetTopics...)}},
}

// SectionOf maps any category to its section (top-level) using the built-in tree.
func SectionOf(cat string, parent func(string) string) string {
	if p := parent(cat); p != "" {
		return p
	}
	return cat
}

// TagsFor extracts the facet tags of a resource in the given section (top-level category).
func TagsFor(in Input, section string) []string {
	if section == "video" || section == "" || section == Uncategorized {
		return Tags(in)
	}
	dims := Sections[section]
	title := strings.ToLower(in.Title)
	desc := strings.ToLower(in.Description)
	if r := []rune(desc); len(r) > 300 {
		desc = string(r[:300])
	}
	out := []string{}
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if (section == "software" || section == "binary-archive" || section == "source-archive") && goKit.MatchString(strings.TrimSpace(in.Title)) {
		add("开发")
		if section != "software" && strings.HasSuffix(in.Title, ".gz") {
			add("GZIP")
		}
		if strings.HasSuffix(in.Title, ".pkg") || strings.HasSuffix(in.Title, ".msi") {
			add("安装版")
		}
		return out
	}
	// Publisher lists provide formats separately from the title. Only match
	// allowlisted extensions in that field, never prose or arbitrary URLs.
	if section == "dataset" && in.UpstreamType == "release:dataset" {
		if _, formats, ok := strings.Cut(in.Description, " · Formats: "); ok {
			for _, format := range strings.Fields(formats) {
				for _, t := range datasetFormat.Terms {
					if strings.EqualFold(t.Tag, format) {
						add(t.Tag)
						break
					}
				}
			}
		}
	}
	if section == "course" {
		if in.UpstreamType == "release:course" && strings.HasPrefix(in.Description, "Kiwix · ") {
			add("自主学习")
			if strings.HasPrefix(in.Title, "freeCodeCamp · ") {
				add("编程开发")
			}
			if strings.HasPrefix(in.Title, "PhET · ") {
				add("自然科学")
			}
		}
		if dept, ok := campus(in); ok {
			add(dept)
			switch {
			case strings.Contains(in.Description, " · Undergraduate"):
				add("大学本科")
				if strings.Contains(in.Description, " · Graduate") {
					add("研究生")
				}
			case strings.Contains(in.Description, " · Graduate"):
				add("研究生")
			default:
				add("高等教育")
			}
		}
	}
	if section == "book" && in.UpstreamType == "release:book" {
		switch {
		case strings.HasPrefix(in.Description, "Storybooks Canada · "):
			add("儿童")
			add("PDF")
		case strings.HasPrefix(in.Description, "青空文庫 · "):
			add("TXT")
		case strings.HasPrefix(in.Description, "CBETA 漢文電子佛典 · "):
			add("宗教")
		}
	}
	if section == "book" && in.UpstreamType == "release:audiobook" {
		add("有声")
	}
	for _, d := range dims {
		if d.Key == "year" {
			yearText := in.Title
			if in.UpstreamType == "release:pcgame" {
				yearText = in.Description
			}
			if m := reYear.FindStringSubmatch(textsearch.Normalize(yearText)); m != nil {
				add(m[1])
			}
			continue
		}
		n := 0
		for _, t := range d.Terms {
			if n >= 3 {
				break
			}
			if d.Key == "level" && ((t.Tag == "高中" && strings.Contains(title, "junior high school")) || (t.Tag == "大学本科" && strings.Contains(title, "大学院"))) {
				continue
			}
			if t.re.MatchString(title) || (d.Key != "level" && !(d.Key == "fmt" && (section == "dataset" || section == "material")) && desc != "" && t.re.MatchString(desc)) {
				add(t.Tag)
				n++
			}
		}
	}
	return out
}

// DimensionOf tells which dimension of section a tag belongs to ("" if none).
func DimensionOf(section, tag string) string {
	for _, d := range Sections[section] {
		if d.Key == "year" {
			if len(tag) == 4 && tag[0] >= '1' && tag[0] <= '2' {
				return "year"
			}
			continue
		}
		if d.Key == "genre" && section == "video" {
			for _, g := range Genres {
				if g == tag {
					return "genre"
				}
			}
			continue
		}
		if d.Key == "region" && section == "video" {
			if regionAlias[tag] != "" {
				return "region"
			}
			for _, r := range Regions {
				if r == tag {
					return "region"
				}
			}
			continue
		}
		for _, t := range d.Terms {
			if t.Tag == tag {
				return d.Key
			}
		}
	}
	return ""
}

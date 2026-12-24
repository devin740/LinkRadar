package classify

import (
	"regexp"
	"strings"
)

// Structural features: patterns in how titles are written (release tags, version numbers,
// episode counts, file extensions, publisher conventions) rather than topic words. They
// complement the keyword rules stored in the database and are what classifies most titles
// that name a work without saying what kind of work it is ("最后的巫师猎人 (2015)",
// "IINA 1.4.0", "某某源码", "《…》（8年级）试卷").
//
// Weights are calibrated against Threshold (0.6) and Margin (0.2): one strong feature
// classifies on its own, a weak one needs a second signal.
type feature struct {
	cat    string
	weight float64
	re     *regexp.Regexp
	not    *regexp.Regexp // the feature does not apply when this also matches
	name   string
}

func f(cat string, w float64, name, pattern string) feature {
	return feature{cat: cat, weight: w, name: name, re: regexp.MustCompile("(?i)" + pattern)}
}

func (ft feature) unless(pattern string) feature {
	ft.not = regexp.MustCompile("(?i)" + pattern)
	return ft
}

// BuiltinParents is the category tree the features rely on (the database tree, when loaded,
// takes precedence).
var BuiltinParents = map[string]string{
	"course-self": "course", "course-university": "course", "course-business": "course", "course-math": "course", "course-science": "course", "course-engineering": "course", "course-humanities": "course", "course-health": "course", "course-design": "course",

	"talk": "video", "movie": "video", "tv": "video", "anime": "video", "variety": "video", "documentary": "video", "shortdrama": "video",
	"linux": "software", "windows": "software", "macos": "software", "android": "software", "ios": "software", "sourcecode": "software",
	"exam": "course", "programming": "course", "language": "course", "k12": "course", "skill": "course", "hobby": "course",
	"novel": "book", "audiobook": "book", "lossless": "music",
	"pcgame": "game", "consolegame": "game", "mobilegame": "game",
	"wallpaper": "material", "template": "material", "font": "material",
	"ppt": "document", "paper": "document", "report": "document", "office-doc": "document", "literature": "book", "techbook": "book",
	"ost": "music", "instrumental": "music", "kids-song": "music", "game-tools": "game",
}

// FeaturesVersion changes whenever features change, so stored classifications are redone.
const FeaturesVersion = "features-v35"

// A title can describe the packaged work directly. These signals should not
// fire on a footer or a recommendation list copied into the description.
var distributionImage = regexp.MustCompile(`(?i)^(?:gnu[ /-])?(?:linux[ ._-]?mint|ubuntu|kubuntu|xubuntu|debian|almalinux|rocky[ -]linux|arch[ -]?linux|fedora|opensuse|kali[ -]linux|manjaro)\b.{0,95}\b(?:iso|livecd|netinst|installation image|installer image|disk image)\b`)

// Course subjects need evidence of teaching. A song, photo or finished
// craft alone is not a lesson, and vocational qualifications take priority.
const hobbyTopic = `(?:插花|花[艺藝]|[园園][艺藝]|陶[艺藝]|陶瓷手作|烘焙|[编編][织織]|钩针|手工皂|折[纸紙]|手[绘繪]|素描|水彩|油[画畫]|[书書]法|[钢鋼]琴|吉他|尤克里里|古筝|围棋|[钓釣][鱼魚]|生け花|華道|꽃꽂이|뜨개질|จัดดอกไม้|\b(?:ikebana|floral design|flower arranging|knitting|crochet|watercolou?r|pottery|poterie|ceramica|cerámica|arranjos florais|jardinage|gardening|guitar|piano|blumenbinden)\b|вязания|рисования)`
const lesson = `(?:[课課]程|[课課]堂|教学|教學|入[门門]|教[程學]|零基[础礎]|[兴興]趣班|自[学學]|初[级級]班|[训訓][练練][营營]|[讲講]座|教室|강좌|강의|คอร์ส|\b(?:tutorials?|workshop|lessons?|classes|course|masterclass|curso|cours|corso|kurs)\b|курс)`

var titleFeatures = []feature{
	f("hobby", 2.4, "烹饪教学", `(?:[0-9]+多?道菜|家常菜|烹[饪飪]|[厨廚][艺藝]).{0,24}`+lesson+`|`+lesson+`.{0,24}(?:家常菜|烹[饪飪]|[厨廚][艺藝])`).unless(`职业|資格|考证|厨师证|电子书`),
	f("course", 1.5, "系列讲授", `(?:方法[论論]|[课課]程|教学|教程).{0,14}\d+[讲講]|(?:[实實]操|[实實][战戰]|核心力量|剪辑).{0,18}(?:[课課]程|训练课)`).unless(`课件模板|电子书|\.epub`),
	f("programming", 1.9, "开发课程", `(?:ios|android|java|python|前端|后端).{0,12}(?:开发|開發|编程|編程).{0,12}(?:[课課]程|训练营|实战班)`),
	f("language", 1.7, "外语单元练习", `\bunit +\d+.{0,48}(?:speak out|listening practice|complete the conversation)\b`),
	f("music", 2.1, "歌曲榜单", `(?:歌曲|金曲|歌[单單]|[单單]曲).{0,16}(?:top\s*\d+|[0-9]+首|mp3|flac)`).unless(`转换|播放器|软件|app\b|教程|教学|游戏|下载器`),
	f("hobby", 2.6, "兴趣爱好课程", hobbyTopic+`.{0,26}`+lesson+`|`+lesson+`.{0,26}`+hobbyTopic+`|\b(?:malkurs|töpferkurs|strickkurs)\b|(?:插花|花艺|书法|吉他|钢琴|水彩)(?:速成|基础|启蒙|体验|小)?课`).unless(`职业|職業|资格证|考证|商[业業]|[级級]考[试試]|[年学]级|[课課]本|\.epub|\.pdf`),
	f("skill", 1.65, "职业实训与商业教学", `职业培训|職業訓練|职业技能|职业教育|(?:跨境|游戏|直播|抖音)?电商(?:[实實]操|入门|培训|实战|运营课)|(?:[实實]操案例|[变變][现現]玩法).{0,32}(?:引流|盈利模式)|(?:投放|爆款|流量|运营|[变變][现現]|带货|电商|投资|商[业業]插[画畫]).{0,40}(?:技巧详解|[一二三四五六七八九十0-9]+步法|提升课|底层逻辑|逻辑彻底搞懂|必学|实操|训练营|教学)|(?:玩法|教程).{0,32}(?:变现方法|变现方式|变现技巧)|\b(?:vocational training|apprenticeship course)\b`).unless(`\.pdf|\.epub|电子书|纪录片`),
	f("course", 1.45, "课程与系列教学", `(?:创意|系列|基础|在线|视频|精品|自学|进阶|入门|付费|公开|實戰|系统|线上)[课課]程|[0-9]+(?:节课|课时|堂课)|(?:视频|实战|系列|进阶|提升|训练|公开)课(?:$|[ ）】》])`).unless(`课程表|课程设计报告|课件模板|电子书|\.epub`),
	f("music", 2.0, "音乐发行与曲目", `(?:新[专專][辑輯]|[专專][辑輯].{0,26}(?:mp3|flac|无损)|(?:流行|经典|金曲|华语|粤语|怀旧|车载|热门|老歌).{0,16}(?:金曲|歌[单單]|[0-9]+首)|acg音[乐樂]|シングルコレクション|ベストアルバム|정규 앨범|(?:멜론|melon|top ?[0-9]+).{0,55}(?:320|192|256) ?kbps|\b(?:vinyl album|studio album|album deluxe|greatest hits|discography|lost album|best of jazz|album collection|singles collection|álbum musical|музыкальный альбом|cd rip)\b)`).unless(`软件|播放器|app\b|下载器|教程|课程|纪录片|\.mkv|audiobook|photo album|game rip`),
	f("book", 1.65, "多格式电子书", `(?:pdf|epub|mobi)\s*[+/、]\s*(?:全格式|epub|mobi|azw3)|[电電]子[书書].{0,22}(?:全格式|多格式)`).unless(`阅读器|转换器|转码|模板`),
	f("font", 2.2, "设计字体包", `(?:ps|photoshop|商用|[设設][计計]|[专專]用|中英[文語]|免[费費])字体|字体(?:合集|大全|包|素材)`).unless(`教程|课程|管理器|字体设计课`),
	f("template", 2.1, "创作预设", `(?:blender|几何节点|lightroom|达芬奇|photoshop).{0,35}(?:[预預][设設]|presets?)`).unless(`教程|课程|教学`),
	f("software", 3.0, "应用发布与版本", `(?:v?\d+(?:\.\d+){1,4}.{0,60}(?:软件区|[听聽]歌app|[阅閱][读讀]神器)|(?:chrome|firefox).{0,64}(?:cookie|浏览器扩展|插件).{0,24}\d+\.\d+)`).unless(`教程|课程|教学|源码`),
	f("comic", 1.5, "漫画卷集", `全[0-9]{1,3}巻(?:\.rar|\.zip|\.cb[rz])$|\bdoujin\b.{0,64}\[cgm\]`).unless(`小説|文学|ライトノベル`),
	f("movie", .75, "高清蓝光发行", `\b(?:720|1080|2160)p[ .-]+(?:uhd[ .-]+)?blu[ -]?ray\b`).unless(`\b(?:s\d{1,3}(?:e\d+)?|e\d+|season|episode|anime|documentary|concert|live|ova|series|complete series|ost)\b|电视剧|影集|[剧劇]集|綜藝|综艺|第.{1,5}[季集話话]|[动動][画畫漫]|[纪紀記]錄片|纪录片|演唱会|原声|教程|课程|字幕|\.(?:srt|ass|flac|mp3)$`),
	f("pcgame", 1.1, "电脑游戏", `[电電][脑腦][游遊][戏戲]`).unless(`教程|开发|開發|源码|課程|课程|引擎|攻略|配乐|原声|电影|直播|手柄|键盘|滑鼠|鼠标`),
	f("software", 1.5, "影视播放应用", `(?:影视|影視|追剧|追劇|美剧|电视剧)(?:app|软件|軟體|播放器)`).unless(`开发|開發|教程|源码|課程|课程`),
	f("programming", 1.2, "软件开发教程", `(?:软件|軟體|游戏|遊戲)(?:开发|開發)(?:课|課|教程|教學|教学)`),
	f("techbook", 2.2, "技术书与版本指南", `\b(?:linux|ubuntu|debian|python|java|javascript|mysql|postgresql|blender|docker|kubernetes|windows|macos|android)\b.{0,54}\b(?:handbook|cookbook|pocket guide|for dummies)\b|\b(?:handbook|cookbook|beginner['’]s guide|practical guide) (?:to|for|of) (?:linux|ubuntu|debian|python|java|javascript|mysql|postgresql|blender|docker|kubernetes)\b`).unless(`\.(?:exe|apk|msi|dmg|iso|mkv|mp4)\b`),
	f("document", 2.4, "技术手册", `\b(?:reference manual|user['’]s manual|user manual|api documentation|developer['’]s guide|installation manual|technical manual|manual de usuario|manuel de référence|benutzerhandbuch|manuale utente)\b|参考手册|参考手冊|使用手册|用户手册|使用手冊|リファレンスマニュアル|사용 설명서|руководство пользователя`).unless(`\.(?:exe|apk|msi|dmg|iso|mkv|mp4)\b`),
	f("music", 2.1, "原声专辑", `\b(?:original (?:motion picture |game )?soundtrack|soundtrack album|the album(?:$|[ .·-])|soundtrack|banda sonora original)\b|原[声聲](?:带|帶|专辑|專輯)|サウンドトラック`).unless(`\b(?:game with soundtrack|gameplay|walkthrough|installer|patch|dlc)\b|\.mkv|\.mp4|含原声|附赠原声`),
	f("audiobook", 2.2, "分章朗读", `\b(?:librivox|read by [a-z]+ [a-z]+|unabridged audiobook)\b|(?:[·]|version [0-9]+).{1,85}\b[0-9]{1,3} [a-z]{3,26} (?:64|128)kb(?:$|[ .])`).unless(`\b(?:epub|pdf|mobi)\b`),
	f("book", 1.2, "电子书出版信息", `\b(?:isbn(?:-1[03])?[: -]*[0-9-]{10,17}|project gutenberg|kindle edition|electronic edition)\b`).unless(`\b(?:audiobook|librivox|audiobooks)\b`),
	f("software", 1.4, "系统安装映像", `\b(?:ubuntu|fedora|almalinux|debian|opensuse|archlinux|linuxmint|rocky)[ .-].*(?:amd64|x86 64|aarch64|arm64|livecd|netinst).{0,45}\.iso(?:\.torrent)?$`),
	f("course", 1.3, "课程系列", `\b(?:complete course|masterclass|video lectures|online course|course materials|cours complet|curso completo)\b|강의자료|オンライン講座`).unless(`\b(?:ebook|epub)\b`),

	f("software", 1.6, "虚拟机工具镜像", `^(?:vboxguestadditions|virtualbox guest additions|vmware tools)(?:[ .-][a-z0-9.-]+)*\.iso(?:\.torrent)?$`),
	f("windows", 1.6, "Windows 安装介质", `(?:\bwindows[ .-]*(?:7|8|10|11|server)|\bclientmulti[ .-](?:a64|x64|arm64|x86)).{0,100}\.iso(?:\.torrent)?$`),
	f("macos", 1.35, "Macintosh 平台发行包", `\((?:anglais|français|allemand|japonais|espagnol|italien|portugais|russe|chinois|coréen)/macintosh\)$`).unless(`\b(?:manual|guide|book|pdf|ebook|cours|tutorial)\b`),
	f("movie", 1.3, "电影类型与年份", `[（(](?:19|20)\d{2}[)）].{0,36}(?:电影|電影|劇場版|영화|полнометражный фильм)`).unless(`游戏|遊戲|原声|原聲|配乐|小说|字幕|解说|合集|ost|电视剧|剧集|\.epub`),
	f("tv", 1.25, "多语种剧集编号", `(?:第[ 　]*[0-9一二三四五六七八九十百]+[ 　]*[話话]|[0-9]{1,3}[ ]*(?:화|회)|[0-9]{1,3}[ .-]*(?:сезон|серия|серии|серий)(?:$|[^\pL]))`).unless(`マンガ|漫画|まんが|小说|小説|電子書籍|강의|웹툰|\.cb[rz]|\.epub|\.m4b|\.fb2`),
	f("comic", 1.3, "多语种漫画发行", `(?:コミック|マンガ|まんが|웹툰|만화책|комикс(?:ы)?|bande dessinée|historieta|quadrinhos|漫画)[ .-]*(?:第?\d+|全集|全巻)|(?:\[コミック\]|\[漫画\]|\[만화\])`).unless(`\.mkv|\.mp4|アニメ|动画|改编`),
	f("paper", 1.25, "学术论文", `博士論文|修士論文|学位論文|학위논문|박사논문|硕士论文|博士论文|диссертация|thèse de doctorat|tesis doctoral|tese de doutorado|doctoral dissertation|ph\.?d\.? thesis`).unless(`模板|范文|写作|教程|template|how to|guide to`),
	f("document", 1.15, "政府公报与规划文件", `^(?:о внесении изменений в правила|правила землепользования и застройки|boletín oficial del estado|journal officiel de la république|gaceta oficial de|官報 令和|政府工作报告)`),
	f("dataset", 1.2, "多语种统计数据", `(?:統計データ|통계자료|статистические данные|datos estadísticos|données statistiques|statistical data).{0,45}\.(?:csv|tsv|parquet|xlsx|json)(?:\.gz|\.zip)?$`),

	f("k12", 1.45, "基础教育课程", `(?:小学|初中|高中|初[一二三]|高[一二三]|[一二三四五六七八九]年级).{0,12}(?:语文|数学|英语|物理|化学|生物|地理|历史|教辅|同步|课程)|(?:elementary|primary|middle|high) school (?:math|science|english|course)`).unless(`电影|电视剧|小说|漫画|青春剧`),
	f("course", 1.45, "高等教育课程", `(?:大学|本科|研究生|硕士|博士|考研).{0,16}(?:公开课|专业课|课程|教程|高等数学|线性代数|微积分|讲座|视频课)|(?:undergraduate|graduate|doctoral|university) (?:course|lecture|seminar)|大学講義|대학 강의`),
	f("skill", 1.2, "职业与技能课程", `(?:烘焙|烹饪|急救|园艺|摄影|绘画|编曲|会计|电工|焊工|木工|瑜伽|健身|室内设计|电商运营).{0,8}(?:教程|实操课|培训|训练营|课程|入门课)|(?:cooking|woodworking|photography|accounting|gardening) (?:course|lessons|masterclass)`),
	f("book", 1.1, "文学选集", `(?:古典名著|四大名著|名家文集|文学散文|诗词选集|散文集|诗歌集)`).unless(`有声|听书|讲解|课程|电视剧|电影`),
	f("dataset", 1.4, "维基多流索引", `^[a-z -]{2,24}(?:wiki[a-z]*|wiktionary)-(?:latest|[0-9]{8})-pages-articles-multistream-index[0-9]*\.txt(?:-p[0-9]+p[0-9]+)?\.bz2$`),
	f("dataset", 1.3, "离线百科与语料库", `(?:wikipedia|wiktionary|wikibooks|wikisource|wikiquote|wikiversity|wikivoyage)_[a-z]{2}_.+\.zim\b|[a-z]{2}(?:wiki(?:books|source|quote|voyage|versity)?|wiktionary)-latest-(?:pages-|all-titles)|^(?:Tatoeba|CC-100|Multilingual LibriSpeech) ·`),
	f("movie", 1.4, "电影年份与主演", `[（(](?:19|20)\d{2}[)）]\s*[丨|]\s*\d(?:\.\d)?分.{0,56}主演`).unless(`电视剧|短剧|第.{1,4}[季集]`),
	f("exam", 1.0, "备考资料", `(?:面试|雅思|托福|考研).{0,10}(?:真题|资料|题库)`),
	f("k12", 1.1, "中小学教材", `(?:人教版|北师大版|苏教版|初中|高中).{0,24}(?:教材|教辅|真题|年级)`),
	f("game", 1.25, "游戏追加内容", `(?:追加包|扩展包).{0,64}(?:track pack|rock band|dlc)|\b(?:track pack|expansion pack)\b.{0,32}\b(?:ps[2-5]|xbox|wii|steam)\b`),

	f("book", 1.15, "电子书格式组合", `\b(?:mobi|epub|azw3)\b.{1,15}\b(?:mobi|epub|azw3)\b|\bbook (?:of|on)\b.{1,90}\.pdf$|第\s*\d{1,3}(?:[-~～]\d{1,3})?\s*巻`).unless(`动画|\.mkv|\.mp4`),
	f("sourcecode", 1.3, "项目源文件", `(?:毕设|毕业设计|课程设计).{0,14}(?:项目代码|源程序|源码)`),
	f("course", 0.85, "班课", `系统课|考点班|冲刺班|专题班|精讲班`),
	f("movie", 1.6, "电影评分与播放信息", `(?:19|20)\d{2}.{1,95}豆瓣(?:评分)?\s*[:：]\s*\d\.\d.{0,24}播放时间`).unless(`第.{1,4}[季集]|电视剧`),
	f("tv", 1.1, "剧集总数", `(?:^|\s)(?:[1-9]\d?集(?:全|完结)?|[一二三四五六七八九两\d]+季全)$`).unless(`教程|有声|课程|广播剧|动漫|动画|短剧`),
	f("video", 1.15, "广播视频与编码", `\b(?:1440|1920|1280|3840)[x×](?:720|1080|2160)\b.{0,28}\b(?:mpeg[24]|avc|hevc|h\.?26[45])\b`),
	f("material", 1.2, "图像素材包", `\b(?:sprite|tileset|texture|icon|asset) packs?\b|\b(?:png|exr|jpeg) image sequence\b`),
	f("dataset", 1.25, "书目数据", `書誌情報.{0,35}(?:zip|tsv|xlsx|csv)|bibliographic (?:records|data).{0,24}(?:csv|tsv|xml)`),
	f("software", 1.1, "安装介质", `^(?:kde neon|linux mint|[a-z]+linux)\s+(?:\d{8}|\d+\.\d+(?:\.\d+)?)(?:\s+["a-z0-9.-]+)?$`),

	f("k12", 1.3, "中高考学科资料", `(?:中考|高考)(?:语文|数学|英语|物理|化学|生物|历史|地理|政治).{0,45}(?:题型|教材|复习|试卷|真题|练习|考点)`).unless(`成人高考`),
	f("software", 1.25, "发行版名称", `^(?:[a-z0-9][a-z0-9+.-]{1,20} linux|raspberry pi os|tuxedo os|elementary os|linux mint)(?: [0-9.]+)?$`).unless(`^(?:learn|install|using|mastering|learning|teach|understanding|exploring|for|with|to) `),
	f("pcgame", 1.1, "游戏引擎发行包", `\b(?:[a-z0-9+.-]+ engine game|freeware (?:cd|floppy) version)\b`).unless(`\b(?:development|tutorial|guide|course|book)\b`),
	f("sourcecode", 3.2, "源码发行包", `^(?:python-[0-9.]+\.(?:tgz|tar\.xz)|sqlite-(?:src|amalgamation|autoconf)-\d+\.(?:zip|tar\.gz))$`),
	f("macos", 2.6, "macOS 工具包", `[-_]tools[-_](?:osx|macos)[-_](?:arm64|x64)[-_]\d+\.zip$`),
	f("windows", 2.6, "Windows 工具包", `[-_]tools[-_]win[-_](?:arm64|x64|x86)[-_]\d+\.zip$`),
	f("sourcecode", 1.2, "版本化源码包", `^[a-z][\w+.-]{1,64}[-_]v?\d+(?:\.\d+){1,4}(?:[-.]?(?:rc|beta|alpha|p)\d*)?(?:[-_.](?:src|source))?\.(?:tgz|tar\.(?:gz|bz2|xz|zst))$`).unless(`(?:amd64|arm64|x86|linux|windows|macos|dataset)`),
	f("software", 1, "软件版本与构建", `^[a-z][\w+ .-]{1,50}\s+(?:(?:version|release)\s+v?\d+(?:\.\d+){1,3}(?:(?:p|beta|rc)\d+)?|v?\d+\.\d+\.\d+(?:\.\d+)?|(?:editor|player|browser|installer|client)\s+v?\d+\.\d+)$`).unless(`\b(?:episode|season|vol|chapter|lecture|lesson|part)\b`),
	f("software", 1.2, "系统与虚拟机镜像", `(?:^|[-_. ])(?:[a-z0-9]*linux|dietpi|ubuntu|[a-z]*bsd|solaris|linuxmint|arch|alpine|proxmox|android|debian|fedora)[-_ .].*\.(?:iso|img|vhdx?|vmdk|qcow2|ova)(?:\.(?:gz|xz|zip|torrent))?$`),
	f("dataset", 1.25, "科学数据格式", `\.(?:fasta|fastq|vcf|fits|netcdf|hdf5|parquet|osm\.pbf)(?:\.(?:gz|bz2|xz|zst|torrent))?$`).unless(`\.vcf$`),
	f("ppt", 0.95, "演示幻灯", `^(?:lecture |workshop |conference )?slides?(?:\s*[-:]\s*.+|\s*\d+|\.(?:pptx?|pdf))?$`).unless(`templates?`),
	f("template", 0.9, "设计模板", `\b(?:poster|presentation|resume|flyer|design|banner|powerpoint|keynote|canva) templates?\b`),
	f("tv", 1.1, "多季合集", `\d{1,2}\s*[-~至]\s*\d{1,2}\s*季`).unless(`综艺|动画|纪录片|动漫|漫画|广播剧`),
	f("movie", 1.05, "电影信息", `(?:高分电影|院线电影|电影合集|系列电影|电影版|主演[:：]).{0,60}[(（\[](?:19|20)\d{2}(?:[-–](?:19|20)\d{2})?[\])）]`).unless(`电视剧|第.{1,4}[季集]|短剧|动漫|纪录片|原声`),

	f("software", 1.45, "应用发布", `(?:浏览器|下载器|客户端|输入法|压缩工具|驱动程序|播放器)(?:最新|官方|稳定|免费|便携|中文)?(?:版|下载|安装包|$)|^[\w+.-][\w+ .-]{1,55}\s*[•·]\s*v?\d{1,4}\.\d+(?:\.\d+)*(?:[-+.]\w+)*$`).unless(`教程|教学|如何|开发|源码|插件|\.pdf\b`),
	f("course", 1.55, "分课编号", `\b(?:lesson|lecture|unit|module)[\s.-]*\d{1,3}\b|第\s*[\d一二三四五六七八九十百]{1,4}\s*[课讲]`).unless(`小说|有声书|\.m4b\b`),
	f("course", 1.45, "操作教学", `(?:^|^\d{1,3}\.\s*|[:：]\s*)how to (?:use|insert|build|install|configure|create|make|import|export)\b`).unless(`\.(?:epub|pdf|mobi)\b`),
	f("language", 1, "语言课", `\blesson\s*\d+.{0,65}(?:句型|疑问|否定|单词|语法|英语|口语|时态|发音|there be\b)`),
	f("movie", 1.25, "片名年份与题材或评分", `[\[【(（](?:19|20)\d{2}[\]】)）]\s*(?:[\[【](?:剧情|悬疑|爱情|喜剧|惊悚|动作|奇幻|科幻|恐怖|传记|犯罪|战争|冒险|家庭|历史)|[|｜· ]*\s*\d(?:\.\d)?分)`).unless(`电视剧|第.{1,4}[季集]|\.s\d+e\d+|短剧|原声|动漫|纪录片`),
	f("movie", 0.85, "中外文片名与方括号年份", `^\p{Han}[^0-9]{0,32}\s+[a-z][a-z .’'-]{3,80}\s*\[(?:19|20)\d{2}\]\s*$`).unless(`教程|课程|教材|原声|专辑|游戏|动画|动漫|电视剧|纪录片|第.{1,4}[季集]|短剧|电子书`),
	f("movie", 0.95, "双语片名或影片文件", `(?:^\p{Han}.{0,35}\s[a-z][a-z .’'-]{24,90}[(（](?:19|20)\d{2}[)）]\s*$|[(（](?:19|20)\d{2}[)）]\s*\.(?:mp4|mkv|avi|mov|m4v|webm)$)`).unless(`教程|课程|教材|原声|专辑|游戏|动画|电视剧|纪录片|第.{1,4}[季集]|短剧|版次|电子书`),
	f("tv", 0.95, "单集编号", `第\s*[\d零一二三四五六七八九十百]{1,5}\s*集`).unless(`有声|广播剧|评书|小说|漫画|短剧|课程|教程|动画|动漫|纪录片|综艺|\.m4[ab]\b`),

	f("software", 1.2, "发行版镜像", `\b(xfce|kde|gnome|lxqt|cinnamon|mate|netinst|livecd|freebsd|freenas)\b.*\.iso\b`),
	f("macos", 1.8, "Mac App Store 版本", `\b\d+(\.\d+){1,3}\s+mas\b`),
	f("video", 0.95, "影视合集", `影视(剧)?大?(合集|合辑|全集)|电影大?(合集|合辑)|[0-9]+\s*部.{0,8}(蓝光|影片|高清|电影).{0,5}(合集|套装|合辑)|\bfilm collection\b`).unless(`原声|配乐|主题曲|教程|下载器|剪辑|源码|推荐|学英语|\.(apk|pdf|epub)\b`),
	// A numbered sequel with only a release year is evidence for video, not
	// enough to distinguish a film from a returning series.
	f("video", 0.72, "带编号片名和年份", `^[^\d.（(]{1,28}[0-9]{1,2}[^.（(]{0,16}[（(]\s*(19[3-9]\d|20[0-4]\d)\s*[)）]\s*$`).unless(`课程|教程|版|专辑|软件|考试|试卷|电子书|合同|小说|\bv\d`),
	f("book", 1.0, "图书集", `课外读物|百科全书|畅销书|绘本合集|图书合集|名著精读|读书笔记.*全[集套]|\b(e-?books?|book collection|encyclopedia)\b`).unless(`模板|推荐|排行榜|书单|课程|教程|阅读器|有声|听书|\.apk\b`),
	f("k12", 1.25, "学科课", `(语文|数学|物理|化学|生物|地理|科学)(综合|同步|趣味|启蒙)?(动画课|启蒙课|同步课|提高班|辅导班|基础班)|幼小衔接|学前启蒙`).unless(`电子书|绘本`),
	f("course", 0.85, "家庭教育", `亲子教育|家庭教育指导|幼儿启蒙|幼儿早教`).unless(`书|儿歌|绘本|动画片|读物`),
	f("exam", 0.95, "招考与资格考试", `(初级|中级|高级)会计(职称|实务|考试|备考|$)|事业单位.{0,8}(考试|联考|系统班|笔试|面试)|三支一扶|军队文职.{0,5}(备考|笔试|面试|考试)|考试(资料|讲义|题库)`).unless(`知乎|模板|心得|经验分享`),
	f("skill", 0.85, "职场技能", `职业竞争力|职场(沟通|技能|生存|晋升)|求职面试技巧|高效办公|时间管理课|职业能力提升`).unless(`电子书|书籍|一本|\.pdf|\.epub|模板`),
	f("template", 1.2, "演示模板", `(pptx?|keynote|幻灯片|演示文稿).{0,12}模板|模板.{0,8}(pptx?|keynote)`).unless(`教程|课程|教学|讲解`),
	f("software", 0.85, "应用名称与版本", `(识别|客户端|加速|去水印|插件|工具|浏览器|助手|桌宠|编辑器|下载器|转换器|输入法)\s*v?\d{1,3}\.\d+|\bv?\d+\.\d+\.\d+.*\b(portable|installer)\b`).unless(`教程|课程|开发实战|\.pdf`),
}

var features = []feature{
	f("software", 1.5, "系统镜像", `\b(ubuntu|debian|fedora|archlinux|linuxmint|opensuse|kali[- ]linux|rocky[- ]linux|almalinux|centos|linux)\b.*(\.iso\b|\b(amd64|arm64|x86[ _]64|livecd)\b)|\b(ubuntu|debian|fedora|linux)\b.*系统镜像`).unless(`教程|课程|入门|视频|\.pdf\b`),
	f("dataset", 1.25, "数据集", `\bdatasets?\b|数据集|语料库|\.parquet\b|训练数据|openstreetmap.*\.pbf\b`).unless(`教程|课程|入门`),
	f("anime", 0.95, "字幕组发布", `(字幕组|字幕組|字幕社|汉化组|漢化組|\[(subsplease|erai-raws|ani|lilith-raws|桜都字幕组)\]).*(web-?dl|b-?global|[0-9]{3,4}p|hevc|avc|\.mkv)`),
	f("comic", 1, "漫画格式", `\.(cbz|cbr|cb7)\b`),
	f("audiobook", 1.2, "有声书格式", `\.m4b\b|\baudiobooks?\b`),
	f("course", 1.1, "系列课程", `\b(udemy|coursera|masterclass|pluralsight|lynda|tutorials?|bootcamp)\b|系列课程|教学视频|视频教程`),
	// ---- video ----
	f("video", 0.6, "片名(年份)", `^[^\d]{1,30}[（(]\s*(19[3-9]\d|20[0-4]\d)\s*[)）]\s*$`),
	f("video", 0.75, "视频规格", `\b(4k|8k|1080p|2160p|720p|uhd|hdr10?|dolby\s*vision|web-?dl|blu-?ray|bdrip|remux|x26[45]|h\.?26[45]|hevc|avc|60fps)\b|杜比视界|杜比全景声|蓝光原盘|臻彩|中英双字|国语中字|中字|双语字幕|高清完整版|完整高清`),
	f("video", 0.9, "IMDb 编号", `\btt\d{7,8}\b`),
	f("tv", 0.9, "剧集", `第\s*[一二三四五六七八九十\d]+\s*季|全\s*\d+\s*集|\d+\s*集全|更新至\s*第?\s*\d+\s*集|\bs\d{1,2}e\d{1,3}\b|\bep?\d{2,3}\b.*\b(1080p|720p)\b`).unless(`有声|广播剧|评书|小说|漫画|短剧`),
	f("movie", 0.5, "电影规格", `\b(19[3-9]\d|20[0-4]\d)\b.*\b(1080p|2160p|4k|bluray|web-?dl)\b|院线|导演剪辑版|加长版`),
	f("anime", 0.7, "动画", `剧场版|新番|番剧|bdrip.*\[|\[(简繁|简日|繁日|chs|cht)\]|\b(?:ova|oad)\b`),
	f("shortdrama", 0.95, "短剧", `短剧|微短剧|\bai短剧|[（(]\s*\d{2,3}\s*集\s*[)）]|竖屏剧|爽剧`),
	f("documentary", 0.8, "纪录片", `纪录片|国家地理|discovery|bbc\s*地球|cctv\s*纪录`),
	f("variety", 0.8, "综艺", `综艺|真人秀|脱口秀|晚会|第\s*\d+\s*期`),
	f("movie", 0.6, "片名(年份)", `^[^\d]{1,30}[（(]\s*(19[3-9]\d|20[0-4]\d)\s*[)）]\s*$`).unless(`季|集|番|动画|动漫|剧场版`),
	f("movie", 0.6, "电影版本", `蓝光原盘|原盘remux|\bremux\b|院线|导演剪辑版|加长版|典藏版|修复版|电影版`).unless(`季|集|番|动画|剧场版`),
	f("tv", 0.9, "剧集类型", `全\s*\d+(\s*-\s*\d+)?\s*季|\d+\s*-\s*\d+\s*季|美剧|韩剧|日剧|英剧|泰剧|港剧|台剧|国产剧|电视剧|连续剧`).unless(`有声|广播剧|小说|漫画|短剧|ost|原声|主题曲`),
	f("anime", 0.9, "动画作品", `国漫|国番|日漫|动画片|动漫|高达|龙珠|圣斗士|海贼王|航海王|火影忍者|名侦探柯南|鬼灭之刃|咒术回战|进击的巨人|宝可梦|奥特曼|喜羊羊|熊出没|虹猫蓝兔|哆啦a梦|蜡笔小新|新世纪福音战士|间谍过家家|葬送的芙莉莲|斗罗大陆|斗破苍穹|凡人修仙传|完美世界|吞噬星空`).unless(`卷|漫画|手办|游戏|小说|\.zip|\.cbz|txt|有声`),
	// ---- software ----
	f("software", 0.55, "版本号", `(^|[\s\-_])v?\d{1,4}\.\d{1,4}(\.\d{1,6}){1,3}([\s\-_]|$)|\bbuild\s*\d{3,5}\b`),
	f("software", 0.75, "软件特征", `便携版|专业版|高级版|旗舰版|企业版|安装包|精简版|增强版|官方版|\b(pro|premium|portable|x64|x86)\b|\.(exe|msi|apk|dmg|pkg|ipa)\b`),
	f("software", 0.5, "工具类", `下载器|播放器|浏览器|编辑器|管理器|助手|工具箱?|神器|阅读器|输入法|清理|压缩|转换器|录屏|截图|网盘客户端|tv\s*盒子|影视仓|tvbox`),
	f("sourcecode", 0.95, "源码", `源码|源代码|系统源码|开源程序|(wordpress|typecho|zblog|discuz|emlog)\s*(主题|插件|模板)|主题\s*v?\d|插件\s*v?\d|小程序源码|php\s*(程序|系统)|html\s*(源码|模板)|引导页`),
	f("android", 0.7, "安卓", `\.apk\b|安卓|android|手机版|\btv版|盒子版|xposed|magisk`),
	f("windows", 0.6, "Windows", `windows|\bwin(7|8|10|11|xp)\b|\bwinpe\b|\.exe\b|\.msi\b|\bx64\b`).unless(`\b(xfce|kde|gnome|lxqt|cinnamon|mate|ubuntu|debian|linux|freenas|freebsd)\b`),
	f("windows", 0.6, "电脑软件", `单机版|电脑(端|版)|\bpc\s*端|\bvst3?\b|效果器插件|音频插件|全家桶|\boffice\b|adobe|autodesk|\bcad\b`).unless(`安卓|android|手机|\bapp\b|mac|苹果|教程|课程|技巧|入门`),
	f("android", 0.45, "手机应用", `手机|免root`).unless(`电脑|windows|\bwin\d|\bpc\b|mac|iphone|ios`),
	f("software", 0.7, "操作系统", `ubuntu|debian|fedora|centos|rocky\s*linux|almalinux|arch\s*linux|manjaro|linux\s*mint|opensuse|kali|deepin|统信|麒麟系统|kylin|alpine\s*linux|gentoo|slackware|freebsd|openbsd|netbsd|\bkaos\b|endeavouros|pop!?[ _]?os|zorin|tails\s*os|qubes|proxmox|truenas|openwrt|ikuai|爱快|黑群晖|chromeos|fydeos|\blinux\b|发行版|netinst|[a-z]+os\s+(pup|\d)|系统镜像|纯净版系统|\bpe\s*系统|winpe`).unless(`课程|教程|视频|书|\.pdf|epub|入门|实战`),
	f("macos", 0.7, "Mac", `\bmac(os)?\b|\.dmg\b|苹果电脑|apple\s*silicon|m[1-4]\s*芯片`),
	f("ios", 0.7, "iOS", `\bios\b|iphone|ipad|\.ipa\b|巨魔(安装|签名|商店|版)|trollstore`),
	// ---- games ----
	f("game", 0.8, "游戏发行", `\bbuild\.?\d{6,}\b|官方中文版|豪华版|游戏专区|\bdlc\b|模拟器|多人游戏`),
	f("pcgame", 0.8, "《》中文版", `《[^》]{1,30}》\s*(简体)?(中文版|汉化版|中文硬盘版|豪华版|完整版)`).unless(`小说|电子书|书籍|\.pdf|epub|漫画|字幕|剧|电影|动画`),
	f("pcgame", 0.6, "电脑游戏", `电脑游戏|電腦遊戲|\bpc games?\b`),
	f("game", 0.6, "游戏词", `游戏|\brpg\b|\bavg\b|\bslg\b|galgame|街机|掌机|batocera|retroarch|模拟器合集`).unless(`游戏(浏览器|本|鼠标|键盘|耳机|手柄|显示器)|加速器|开发|教程|课程|源码|引擎|直播|攻略书|原声|\bost\b|主题曲|电影|动画|剧`),
	f("game", 0.7, "游戏作品", `最终幻想|仙剑奇侠|轩辕剑|金庸群侠|三国志\s*\d|大富翁\s*\d|生化危机|使命召唤|刺客信条|侠盗猎车|\bgta\s*\d|塞尔达|超级马里奥|怪物猎人|艾尔登法环|只狼|黑神话|原神|英雄联盟|魔兽争霸|魔兽世界|暗黑破坏神|星际争霸|红色警戒|帝国时代|文明\s*[ivx\d]|模拟人生|我的世界|minecraft|泰拉瑞亚|饥荒|鬼泣|荒野大镖客|赛博朋克\s*2077|巫师\s*3|上古卷轴|辐射\s*\d|求生之路|半条命|拳皇|街头霸王|真三国无双|恶魔城|洛克人|魂斗罗|合金弹头|俄罗斯方块|植物大战僵尸|传奇私服|cs\s*1\.6|反恐精英`).unless(`电影|剧|小说|漫画|动画|原声|\bost\b|音轨|字幕|1080p|2160p|\b4k\b|remux|蓝光|课`),
	f("pcgame", 0.5, "PC 游戏", `官方中文版|\bsteam\b|pc\s*版|单机`),
	f("consolegame", 0.7, "主机游戏", `主机游戏|主機遊戲|\bconsole games?\b`),
	// ---- courses ----
	f("course", 0.7, "课程", `课程|教程|网课|讲义|课件|训练营|实战|从入门到|零基础|精讲|讲解|系列课|全套视频`),
	f("k12", 0.9, "教辅", `[1-9一二三四五六七八九]\s*年级|小学|初中|高中|中考|高考|期末|期中|单元检测|练习册|同步练习|教材帮|试卷|五年|三年模拟|学霸|课时作业|知识清单|学而思|作业帮`),
	f("exam", 0.85, "考试", `考研|公务员|考公|国考|省考|行测|申论|事业编|教资|四六级|cet-?[46]|雅思|托福|法考|注会|cpa|一建|二建|会计(初级|中级)|真题|题库|押题`),
	f("programming", 0.7, "编程", `python|java\b|golang|\bgo\s*语言|c\+\+|javascript|前端|后端|算法|机器学习|深度学习|数据结构|linux|docker|k8s|kubernetes|大模型|ai\s*绘画|stable\s*diffusion`),
	f("language", 0.75, "外语", `英语|日语|韩语|口语|单词|语法|听力|新概念|toefl|ielts`),
	f("skill", 0.7, "技能", `剪辑|剪映|达芬奇|调色|摄影|photoshop|\bps\s*教程|pr\s*教程|ae\s*教程|excel|ppt|word\s*教程|办公技巧|运营|直播带货|自媒体|副业|理财课|小红书|抖音运营`),
	f("skill", 0.75, "生活技能", `健身|减肥|瘦身|减脂|瑜伽|塑形|轻食|养生|口才|演讲|沟通技巧|情商|人性弱点|销售技巧|谈判|穿搭|化妆|美妆|烹饪|厨艺|家常菜|书法|吉他教学|钢琴教学|绘画教程|手绘|育儿|理财`).unless(`小说|电影|剧|游戏|音乐|歌`),
	f("course", 0.7, "速成", `\d+\s*(天|小时|分钟|节课|讲|堂课)\s*(精通|学会|入门|搞定|掌握|陪你|见证|速成|突破)|精通|速成|从零开始|零基础`).unless(`小说|电影|剧|游戏`),
	// ---- books ----
	f("book", 0.8, "电子书", `\.(epub|azw3|mobi|pdf|txt|djvu)\b|电子书|全本|完本|精校|kindle`).unless(`-multistream-index[0-9]*\.txt(?:-p[0-9]+p[0-9]+)?\.bz2$`),
	f("novel", 0.6, "小说", `小说|网文|玄幻|仙侠|都市|言情|穿越|重生|txt全集|完结小说`).unless(`\d{1,2}\s*[(（](19|20)\d\d[)）]\s*$|蓝光|1080p|2160p`),
	f("audiobook", 0.95, "有声", `有声剧|有声书|有声小说|多人有声|广播剧|评书|听书`),
	f("comic", 0.8, "漫画", `漫画|连载|话\s*全|\bcomic\b|manga`).unless(`短剧|\d+\s*集|漫画软件|漫画app|日剧|韩剧|美剧|电视剧|剧集|电影|动画|番剧|全集`),
	// ---- music ----
	f("music", 0.8, "音频", `\.(mp3|flac|wav|ape|m4a|aac|dsf|dff)\b|原声带|\bost\b|专辑|单曲|歌曲|铃声|伴奏|\bcue\b|母带|黑胶`),
	f("lossless", 0.8, "无损", `\b(flac|wav|ape|dsd|dsf|hi-?res|24bit|192khz)\b|无损|母带|原抓`),
	// ---- documents ----
	f("document", 0.6, "文档", `\.(docx?|xlsx?|pptx?|pdf)\b|文档|资料包|合集资料|word版|pdf版`),
	f("ppt", 1.0, "演示文稿", `\bppt\b|pptx|演示文稿|幻灯片|keynote`).unless(`模板|教程|课程`),
	f("paper", 0.9, "论文", `论文|毕业设计|开题报告|文献综述`),
	f("report", 0.95, "报告", `研究报告|白皮书|行业报告|研报|白皮書|研究報告|industry report|white paper`),
	f("office-doc", 0.8, "办公文档", `合同|协议范本|简历|规章制度|方案|计划书|工作总结|\bexcel\b.*表|表格模板`).unless(`教程|课程`),
	// ---- books, finer ----
	f("literature", 0.6, "文学社科", `散文|诗集|名著|文集|哲学|历史|社会学|心理学|传记|回忆录|经济学`).unless(`小说|漫画|有声|课程|教程|视频`),
	f("techbook", 0.75, "技术书", `(编程|算法|计算机|python|java|linux|数据库|机器学习|网络|架构).*(\.pdf|\.epub|电子书|书籍|pdf版|中文版|第\d版)|o'?reilly|图灵`),
	// ---- music, finer ----
	f("ost", 1.0, "原声", `原声|\bost\b|soundtrack|主题曲|片头曲|片尾曲|插曲`),
	f("instrumental", 0.85, "纯音乐", `纯音乐|轻音乐|钢琴曲|古筝|instrumental|白噪音|助眠音乐|冥想音乐|bgm`),
	f("music", 2.0, "免版税音乐", `royalty[- ]free\s*(music|beats|chill|lo-?fi|jazz|piano|ambient|soul|romantic|late night|office|background)|music playlist|\bbeats for\b|\bchill (beats|vibes)\b`).unless(`课程|教程|游戏|电影|剧`),
	f("instrumental", 0.6, "配乐风格", `\b(lo-?fi|chill\s*(out|hop|beats)?|ambient|cinematic|royalty[- ]free|background music|loop|beats)\b`).unless(`课程|教程|游戏|电影|剧`),
	f("kids-song", 0.9, "儿歌", `儿歌|童谣|早教|胎教|宝宝|贝乐虎|小猪佩奇.*(歌|曲)`),
	// ---- game tools ----
	f("game-tools", 0.85, "修改器", `修改器|风灵月影|trainer|金手指|\bmod\b.*(合集|整合)|整合包|ce\s*修改|存档`),
	// ---- material ----
	f("material", 0.6, "素材", `素材|图包|png\s*免抠|psd|矢量|图标|插画|高清图|图片合集`),
	f("wallpaper", 0.95, "壁纸", `壁纸|头像|锁屏|表情包|动态壁纸`),
	f("template", 0.9, "模板", `模板|预设|\blut\b|转场|调色预设|pr模板|ae模板|ppt模板|简历模板|\bmogrt\b`),
	f("font", 0.95, "字体", `字体|\.ttf\b|\.otf\b|font\b`),
}

var (
	gameReleaseName = regexp.MustCompile(`(?i)^《[^》]+》\s*v\d+(?:\.\d+)*`)
	filmCredits     = regexp.MustCompile(`(?i)(?:导演|導演|director|directed by)\s*[:：].{0,250}(?:主演|編劇|编剧|starring|cast)\s*[:：]`)
	stockMusic      = regexp.MustCompile(`(?i)\broyalty[ -]free\b.{0,90}\b(?:chill(?:out)?|jazz|beats?|lounge|lo-?fi|melody|groove|ambient|piano|edm|soundtrack|pop|hip[ -]?hop|instrumental|guitar|vibes?|synthwave|acoustic|orchestral|funk|rock)\b`)
)

// featureScores adds the structural features of in to scores (raw title, full weight;
// description, half weight) and returns the evidence.
func featureScores(in Input, scores map[string]float64) []Evidence {
	// File and release names often use underscores in place of spaces.
	// Treat them as word boundaries for features only. Keep the original
	// text for admin-configured rules, storage and exact search.
	title := strings.ReplaceAll(strings.TrimSpace(in.Title), "_", " ")
	desc := in.Description
	if len([]rune(desc)) > 1500 {
		desc = string([]rune(desc)[:1500])
	}
	var ev []Evidence
	gameRelease := gameReleaseName.MatchString(title) && strings.HasPrefix(strings.TrimSpace(desc), "游戏介绍")
	if gameRelease {
		scores["game"] += 2.1
		ev = append(ev, Evidence{"game", "feature", "游戏介绍与发行版本", 2.1})
		if strings.Contains(desc, "支持键盘") && strings.Contains(desc, "鼠标") && !strings.Contains(title, "修改器") {
			scores["pcgame"] += 1.2
			ev = append(ev, Evidence{"pcgame", "feature", "键鼠支持", 1.2})
		}
	}
	if distributionImage.MatchString(title) {
		scores["software"] += 1.65
		ev = append(ev, Evidence{"software", "feature", "Linux 发行版镜像", 1.65})
	}
	if filmCredits.MatchString(strings.Join(strings.Fields(desc), " ")) {
		cat := "movie"
		if episodeFile.MatchString(title) || strings.Contains(title, "季") || strings.Contains(title, "电视剧") {
			cat = "video"
		}
		scores[cat] += 1.1
		ev = append(ev, Evidence{cat, "feature", "导演与演职员", 1.1})
	}
	if strings.Contains(desc, "软件包名") && strings.Contains(desc, "软件版本") && strings.Contains(desc, "软件大小") {
		scores["software"] += 3
		ev = append(ev, Evidence{"software", "feature", "应用包名与版本信息", 3})
	}
	if stockMusic.MatchString(desc) {
		scores["music"] += 1.45
		ev = append(ev, Evidence{"music", "feature", "授权音乐风格", 1.45})
	}
	for _, ft := range titleFeatures {
		if ft.re.MatchString(title) && (ft.not == nil || !ft.not.MatchString(title)) {
			scores[ft.cat] += ft.weight
			ev = append(ev, Evidence{Category: ft.cat, Kind: "feature", Pattern: ft.name, Score: ft.weight})
		}
	}
	for _, ft := range features {
		w := 0.0
		if ft.not != nil && ft.not.MatchString(title) {
			continue
		}
		if ft.re.MatchString(title) {
			w = ft.weight
		} else if gameRelease && ft.cat == "game-tools" {
			// Bundled tools are often listed after the game description.
			// A standalone tool should be identified by its own title.
			continue
		} else if desc != "" && ft.re.MatchString(desc) {
			w = ft.weight / 2
		}
		if w > 0 {
			scores[ft.cat] += w
			ev = append(ev, Evidence{Category: ft.cat, Kind: "feature", Pattern: ft.name, Score: round(w)})
		}
	}
	return ev
}

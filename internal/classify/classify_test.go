package classify

import "testing"

func testEngine() *Engine {
	return NewEngine([]Rule{
		{Category: "video", Kind: "keyword", Pattern: "电视剧", Weight: 0.8},
		{Category: "video", Kind: "keyword", Pattern: "re:第[0-9一二三四五六七八九十]+季", Weight: 0.6},
		{Category: "video", Kind: "extension", Pattern: "mp4", Weight: 0.3},
		{Category: "video", Kind: "source_hint", Pattern: "短剧", Weight: 0.9},
		{Category: "video", Kind: "upstream_type", Pattern: "movie", Weight: 0.9},
		{Category: "software", Kind: "keyword", Pattern: "软件", Weight: 0.7},
		{Category: "software", Kind: "keyword", Pattern: "工具", Weight: 0.3},
		{Category: "software", Kind: "extension", Pattern: "exe", Weight: 0.6},
		{Category: "course", Kind: "keyword", Pattern: "教程", Weight: 0.7},
		{Category: "video", Kind: "extension", Pattern: "ts", Weight: 0.2},
	})
}

func TestMp4AloneIsNotVideo(t *testing.T) {
	r := testEngine().Classify(Input{Title: "abc123", Files: []File{{Path: "a.mp4", Size: 100}}})
	if r.Category != Uncategorized {
		t.Fatalf("mp4 alone classified as %s", r.Category)
	}
	if r.BestGuess != "video" {
		t.Errorf("best guess %s", r.BestGuess)
	}
}

func TestZipAloneIsNotSoftware(t *testing.T) {
	r := testEngine().Classify(Input{Title: "资源包", Files: []File{{Path: "x.zip", Size: 1}}})
	if r.Category != Uncategorized {
		t.Fatal(r.Category)
	}
}

func TestRulesCombine(t *testing.T) {
	e := testEngine()
	if r := e.Classify(Input{Title: "繁花 第二季 电视剧 4K"}); r.Category != "tv" {
		t.Errorf("%+v", r)
	}
	if r := e.Classify(Input{Title: "寻妻路上（149集）", SourceHints: []string{"短剧"}}); r.Category != "shortdrama" {
		t.Errorf("%+v", r)
	}
	if r := e.Classify(Input{Title: "Python 教程 工具"}); r.Category != "programming" {
		t.Errorf("%+v", r)
	}
	if r := e.Classify(Input{Title: "x", UpstreamType: "movie"}); r.Category != "video" {
		t.Errorf("%+v", r)
	}
	// a tutorial about software is a course
	if r := e.Classify(Input{Title: "软件 教程"}); r.Category != "course" {
		t.Errorf("software tutorial got %s", r.Category)
	}
	// Ambiguous: two equal weak signals -> no clear lead -> uncategorized.
	if r := e.Classify(Input{Title: "资源合集 abc"}); r.Category != Uncategorized {
		t.Errorf("ambiguous got %s", r.Category)
	}
	// word boundary: "ts" must not match inside "tests"
	if r := e.Classify(Input{Title: "unit tests"}); len(r.Evidence) != 0 {
		t.Errorf("unexpected evidence %+v", r.Evidence)
	}
}

func TestVersionStable(t *testing.T) {
	if testEngine().Version() != testEngine().Version() {
		t.Fatal("version not stable")
	}
	in := Input{Title: "a"}
	if HashInput(in) != HashInput(in) {
		t.Fatal("hash unstable")
	}
}

func TestTreePicksSubcategory(t *testing.T) {
	rules := []Rule{
		{Category: "video", Kind: "keyword", Pattern: "1080p", Weight: 0.35},
		{Category: "video", Kind: "source_hint", Pattern: "影视", Weight: 0.9},
		{Category: "tv", Kind: "keyword", Pattern: "电视剧", Weight: 0.8},
		{Category: "movie", Kind: "source_hint", Pattern: "电影", Weight: 0.9},
		{Category: "anime", Kind: "keyword", Pattern: "动画", Weight: 0.5},
		{Category: "windows", Kind: "extension", Pattern: "exe", Weight: 0.6},
		{Category: "software", Kind: "keyword", Pattern: "软件", Weight: 0.7},
	}
	tree := map[string]string{"tv": "video", "movie": "video", "anime": "video", "windows": "software"}
	e := NewEngineWithTree(rules, tree)
	cases := []struct {
		in   Input
		want string
	}{
		{Input{Title: "繁花 电视剧 1080p"}, "tv"},
		{Input{Title: "某片 1080p", SourceHints: []string{"影视/电影"}}, "movie"},
		{Input{Title: "某片 1080p", SourceHints: []string{"影视"}}, "video"}, // no subtype signal: stays top-level
		{Input{Title: "电视剧 动画"}, "tv"},                                   // tv leads anime by 0.3
		{Input{Title: "工具", Files: []File{{Path: "setup.exe", Size: 10}}}, "windows"},
		{Input{Title: "随便"}, Uncategorized},
	}
	for _, c := range cases {
		if r := e.Classify(c.in); r.Category != c.want {
			t.Errorf("%+v -> %s (scores %v), want %s", c.in, r.Category, r.Scores, c.want)
		}
	}
	if e.Parent("tv") != "video" || e.Parent("video") != "video" {
		t.Fatal("Parent")
	}
	if NewEngineWithTree(rules, nil).Version() == NewEngineWithTree(rules, map[string]string{"bluray": "movie"}).Version() {
		t.Fatal("tree must be part of the rules version")
	}
}

func TestGenreRegionTags(t *testing.T) {
	got := Tags(Input{Title: "狗剩快跑[全集]", Description: "◎译　　名　我不是王毛\n◎年　　代　2024\n◎产　　地　中国大陆\n◎类　　别　喜剧 / 历史 / 战争\n◎语　　言　汉语普通话"})
	want := map[string]bool{"2024": true, "喜剧": true, "历史": true, "战争": true, "大陆": true}
	for _, g := range got {
		delete(want, g)
	}
	if len(want) != 0 {
		t.Fatalf("tags %v, missing %v", got, want)
	}
	if got := Tags(Input{Title: "2024年剧情《某某》BD国语中字"}); !contains(got, "剧情") || !contains(got, "国语") {
		t.Fatalf("title genre: %v", got)
	}
	if got := Tags(Input{Title: "[美剧] 某剧 第一季"}); !contains(got, "美国") {
		t.Fatalf("title region: %v", got)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Titles that used to stay uncategorized (samples from the live library).
func TestStructuralFeatures(t *testing.T) {
	e := testEngine()
	for title, want := range map[string]string{
		"最后的巫师猎人 (2015)":                          "video",
		"IINA 1.4.0 视频播放器":                        "software",
		"MAMP PRO 6.9.0 Web服务器集成开发环境":             "software",
		"最新版闲鱼转转交易猫客服台源码":                         "sourcecode",
		"7B2 PRO主题5.4.2免授权直接安装":                   "sourcecode",
		"初音未来 青绿色双马尾 金色麦田 黄昏落日 手机静态壁纸":            "wallpaper",
		"PR模板-竖屏电影胶片光效闪烁视频转场预设":                   "template",
		"S-三体.多人有声剧--猫-耳--260集全-【已经完结】":           "audiobook",
		"动物庄园.azw3":                               "book",
		"寇雅婷《繁花似锦HQⅡ》(2026) 头版限量编号 低速原抓WAV + CUE": "lossless",
		"2027《曲一线•5年中考3年模拟初中试卷》（8年级全一册）（化学）":      "k12",
		"李艳芳《历年考研数学真题解析》（数一二三）":                   "exam",
		"《罗马之血(Blood Of Rome)》Build27290061官方中文版": "pcgame",
		"扮演美强马甲的我，虐哭漫画读者（124集）AI短剧 (2026)":        "shortdrama",
		"极速风流 (臻彩) 4K HDR 杜比视界":                   "video",
		"Microsoft office 2024 专业增强版":             "software",
		"雷老师Python2026":                           "programming",
	} {
		r := e.Classify(Input{Title: title})
		got := r.Category
		if got != want && BuiltinParents[got] != want {
			t.Errorf("%s: got %s want %s (scores %v)", title, got, want, r.Scores)
		}
	}
}

func TestSectionTags(t *testing.T) {
	has := func(tags []string, want string) bool {
		for _, x := range tags {
			if x == want {
				return true
			}
		}
		return false
	}
	if tags := TagsFor(Input{Title: "Adobe Photoshop 2025 便携版 动作插件"}, "software"); !has(tags, "图像") || !has(tags, "便携版") || has(tags, "动作") {
		t.Errorf("software tags: %v", tags)
	}
	if tags := TagsFor(Input{Title: "艾尔登法环 官方中文版 全DLC 联机"}, "game"); !has(tags, "中文") || !has(tags, "DLC") || !has(tags, "联机") {
		t.Errorf("game tags: %v", tags)
	}
	if tags := TagsFor(Input{Title: "周杰伦 范特西 FLAC 无损"}, "music"); !has(tags, "FLAC") {
		t.Errorf("music tags: %v", tags)
	}
	if DimensionOf("software", "动作") != "" || DimensionOf("video", "动作") != "genre" || DimensionOf("game", "动作") != "genre" {
		t.Error("dimension lookup")
	}
}

func TestFinerSubcategories(t *testing.T) {
	e := testEngine()
	for title, want := range map[string]string{
		"2025 年度工作总结汇报 PPT 演示文稿.pptx": "ppt",
		"人工智能行业研究报告 白皮书 PDF":          "report",
		"《星际穿越》电影原声 OST FLAC":         "ost",
		"贝乐虎儿歌 300 首 MP3":             "kids-song",
		"黑神话悟空 风灵月影修改器 v2.1":          "game-tools",
	} {
		r := e.Classify(Input{Title: title})
		if r.Category != want {
			t.Errorf("%s: got %s want %s (%v)", title, r.Category, want, r.Scores)
		}
	}
}

// Titles sampled from the live library that v2 left uncategorized or at the parent level.
func TestFeaturesV3(t *testing.T) {
	e := testEngine()
	for title, want := range map[string]string{
		"污泥 (2012)":   "movie",
		"三个老枪手（2017）": "movie",
		"行动目标希特勒 蓝光原盘REMUX 国英双音 内封字幕":              "movie",
		"[汉尼拔][全1-3季][英语中字][1080P蓝光原盘REMUX]":       "tv",
		"【国番】虹猫蓝兔七侠传":                              "anime",
		"机动战士高达SEED FREEDOM (2024)":                "anime",
		"《公路救赎》中文版":                                "pcgame",
		"刀剑封魔录＋外传【合集】 电脑游戏.torrent":                "pcgame",
		"闯关格斗游戏 忍者冒险传奇":                            "game",
		"最终幻想6":                                    "game",
		"21天健身轻食计划 每天8分钟见证改变":                      "skill",
		"《7小时精通剪映》,零基础入门到上手实操全攻略":                  "skill",
		"2000-2023国考行测PDF":                         "exam",
		"Ron Gelinas Chill Beats It Is What It Is": "instrumental",
		"KaOS":                        "software",
		"CapivaraOS Pup 2.0.1 x86 64": "software",
		"中望CAD建筑版2024简体中文版下载":                       "windows",
		"VMware Workstation Lite v16.2.5 Windows 版": "windows",
		"蘑菇识别v2.9.17高级版 手机识别神器":                     "android",
	} {
		r := e.Classify(Input{Title: title})
		if r.Category != want {
			t.Errorf("%s: got %q want %s (%v)", title, r.Category, want, r.Scores)
		}
	}
}

func TestRoyaltyFreeMusicBeatsLibraryMatch(t *testing.T) {
	e := testEngine()
	for _, desc := range []string{"Royalty Free Late Night Chill Beats", "FSM Team Royalty-Free Music Playlist"} {
		r := e.Classify(Input{Title: "sapajou and watch the birds fly", Description: desc, LibraryCategory: "anime"})
		if r.Category != "music" && r.Category != "instrumental" {
			t.Errorf("%s: got %q (%v)", desc, r.Category, r.Scores)
		}
	}
}

func TestPublisherGameInstaller(t *testing.T) {
	e := NewEngineWithTree([]Rule{{Category: "macos", Kind: "keyword", Pattern: "macos", Weight: 0.4}, {Category: "macos", Kind: "extension", Pattern: "dmg", Weight: 0.7}}, map[string]string{"macos": "software"})
	in := Input{Title: "0 A.D. · 0ad-0.28.0-macos-aarch64.dmg", Files: []File{{Path: "0ad-0.28.0-macos-aarch64.dmg"}}, UpstreamType: "release:game"}
	if r := e.Classify(in); r.Category != "game" {
		t.Fatalf("%+v", r)
	}
	in.Title = "explicit adult video"
	if r := e.Classify(in); !r.Adult {
		t.Fatal("publisher type suppressed adult classification")
	}
}

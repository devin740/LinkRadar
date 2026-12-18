package classify

import (
	"slices"
	"testing"
)

func TestTitlePayloadAndContext(t *testing.T) {
	e := testEngine()
	for _, tc := range []struct {
		in   Input
		want string
	}{
		{Input{Title: "Linux Mint 22.3 Cinnamon", Files: []File{{"linuxmint-22.3-cinnamon-64bit.iso.torrent", 0}}}, "software"},
		{Input{Title: "RPI", Files: []File{{"void-rpi-armv7l-PLATFORMFS-20250202.tar.xz", 0}}}, "software"},
		{Input{Title: "Downloads", Files: []File{{"alpine-uboot-3.25.1-armv7.tar.gz", 0}}}, "software"},
		{Input{Title: "Apps", Files: []File{{"net.example.app_42_src.tar.gz", 0}}}, "sourcecode"},
		{Input{Title: "7z2606", Files: []File{{"7z2606-src.7z", 0}}}, "sourcecode"},
		{Input{Title: "Archive", Files: []File{{"7z2606-linux-arm.tar.xz", 0}}}, "software"},
		{Input{Title: "Free Zip File", Files: []File{{"story_1003_librivox_64kb_mp3.zip", 0}}}, "audiobook"},
		{Input{Title: "concert.mp4.zip"}, "video"},
		{Input{Title: "Sprite Pack 8"}, "material"},
		{Input{Title: "出版社の書誌情報（tsv形式）"}, "dataset"},
		{Input{Title: "1900套计算机专业毕设项目代码资料大合集"}, "sourcecode"},
		{Input{Title: "3. 真题 考点班"}, "exam"},
		{Input{Title: "听力系统课"}, "language"},
		{Input{Title: "考研 托福 雅思 GRE 单词 MOBI EPUB 电子书"}, "book"},
		{Input{Title: "[正大剧场]1993 西部红石镇 Red Rock West 豆瓣:7.4(英语原声)播放时间"}, "movie"},
		{Input{Title: "星空物語 第01-02巻"}, "book"},
		{Input{Title: "AT-X 1440x1080 MPEG2 AAC.ts"}, "video"},
		{Input{Title: "Big Book of Knitting Stitch Patterns - 2005.pdf"}, "book"},
		{Input{Title: "data", Files: []File{{"dataset-1.2.tar.gz", 0}}}, Uncategorized},
		{Input{Title: "Store", Files: []File{{"pkg_14_src.tar.gz", 0}, {"pkg_14.apk", 0}, {"pkg_14.log.gz", 0}}}, "android"},
		{Input{Title: "Store", Files: []File{{"a_14_src.tar.gz", 0}, {"b_14.apk", 0}}}, Uncategorized},
		{Input{Title: "zhwikibooks-20261201-siteinfo-namespaces.json.gz"}, "dataset"},
		{Input{Title: "中学 (2025)丨6.9分丨演员主演"}, "movie"},
		{Input{Title: "2024雅思资料大合集"}, "exam"},
		{Input{Title: "人教版 教材 重点题"}, "k12"},
		{Input{Title: "经典摇滚追加包 Rock Band Classic"}, "game"},
		{Input{Title: "demo.iso"}, "uncategorized"},
		{Input{Title: "Archive of unknown files.zip"}, "uncategorized"},
		{Input{Title: "下载边界", Files: []File{{"ne_50m_wgs84_bounding_box.zip", 0}}}, "dataset"},
		{Input{Title: "Example", Files: []File{{"dump/zhwikibooks-20261201-site_stats.sql.gz", 0}}}, "dataset"},
		{Input{Title: "data.GEOJSON.XZ"}, "dataset"},
		{Input{Title: "Downloads", Files: []File{{"notes.pdf", 1000}, {"tiny.sql.gz", 1}}}, Uncategorized},
		{Input{Title: "7-Zip archive", Files: []File{{"winlibs-i686-mcf-dwarf-gcc-14.2.0-mingw-w64ucrt-12.0.0-r1.7z", 0}}}, "windows"},
		{Input{Title: "Lunar • 20261203", Files: []File{{"lunar-1.8.0-daily-20261203-x86_64.iso", 0}}}, "software"},
		{Input{Title: "Raspberry Pi OS"}, "software"},
		{Input{Title: "TUXEDO OS"}, "software"},
		{Input{Title: "MX Linux"}, "software"},
		{Input{Title: "How to install Linux"}, "programming"},
		{Input{Title: "The Interview - SLUDGE engine game."}, "pcgame"},
		{Input{Title: "360游戏浏览器最新版"}, "software"},
		{Input{Title: "dbus-1.1.1.tar.gz"}, "sourcecode"},
		{Input{Title: "Sudo version 1.9.12rc3"}, "software"},
		{Input{Title: "Cache v1.2.3"}, "software"},
		{Input{Title: "两个人的教室 Two men’s Classroom [2007]"}, "movie"},
		{Input{Title: "ground_truth.tar.gz"}, Uncategorized},
		{Input{Title: "sequences.fasta.gz"}, "dataset"},
		{Input{Title: "arcolinux-v6.8.2-2018.05.30.iso"}, "software"},
		{Input{Title: "2027成人本科", SourceHints: []string{"成人"}}, "exam"},
		{Input{Title: "Episode 10", UpstreamType: "Adult"}, "adult"},
		{Input{Title: "[血色将至 There Will Be Blood][2007][剧情/惊悚][美国]"}, "movie"},
		{Input{Title: "我不在那儿 I’m Not There (2007) | 7.9分"}, "movie"},
		{Input{Title: "欢迎回家", Description: "导演: A 编剧: B 主演: C"}, "movie"},
		{Input{Title: "上帝在吗.我是玛格丽特 Are You There God. Its Me.Margaret (2023)"}, "movie"},
		{Input{Title: "02.屋子里有医生吗 Is There A Doctor In The Mouse.mkv"}, "video"},
		{Input{Title: "你在吗 R U There (2010).avi"}, "movie"},
		{Input{Title: "31.Lesson 31 There be 句型介绍"}, "language"},
		{Input{Title: "58_Lesson 58 there be 句型.mp4", LibraryCategory: "anime"}, "language"},
		{Input{Title: "Lecture_04_Transforms.MP4"}, "course"},
		{Input{Title: "Sweet Home 3D: how to insert interior parts hidden by walls", SourceHints: []string{"电影"}}, "course"},
		{Input{Title: "There you all are！你们都在啊.m4a", LibraryCategory: "anime"}, "music"},
		{Input{Title: "第21集 好马一族 The Noble Horse.mp4"}, "tv"},
		{Input{Title: "noble music project - my first love.mp3"}, "music"},
		{Input{Title: "中文歌曲.OGG"}, "music"},
		{Input{Title: "episode-archive", Files: []File{{"S01E01.mp4", 800}, {"readme.txt", 10}}}, "tv"},
		{Input{Title: "Downloads", Files: []File{{"01_Song.opus", 500}, {"02_Song.mp3", 500}}}, "music"},
		{Input{Title: "setup.msi.torrent"}, "windows"},
		{Input{Title: "report.odt"}, "office-doc"},
		{Input{Title: "tool • 26.12.0"}, "software"},
		{Input{Title: "my joy", Description: "Royalty Free Hotel Chillout Lounge Vibes"}, "music"},
		{Input{Title: "2027成人自考学历/文凭"}, "exam"},
		{Input{Title: "成人教育英语课程.mp4"}, "language"},
		{Input{Title: "【91成人视频2027@夸克UC搜】【新番预告】IDPC-059", SourceHints: []string{"动漫"}}, "adult"},
		{Input{Title: "2027成人高考", UpstreamType: "xxx"}, "adult"},
		{Input{Title: "Archive.zip"}, "uncategorized"},
		{Input{Title: "download"}, "uncategorized"},
		{Input{Title: "video.mp4.exe"}, "windows"},
	} {
		r := e.Classify(tc.in)
		if r.Category != tc.want {
			t.Errorf("%s => %s want %s %v", tc.in.Title, r.Category, tc.want, r.Evidence)
		}
	}
}

func TestSiteAgeContext(t *testing.T) {
	e := NewSiteEngine([]Rule{{Category: "adult", Kind: "keyword", Pattern: "成人", Weight: 0.6}, {Category: "adult", Kind: "keyword", Pattern: "sex", Weight: 0.6}}, map[string]string{"edu-exam": "education"})
	for title, want := range map[string]string{"2027成人自考学历/文凭": "edu-exam", "成人教育中心": "education", "Adult Education": "education", "成人本科文凭": "edu-exam", "Sex education resources": "education", "成人高考报名": "edu-exam", "成人影片": "adult", "Adult videos": "adult", "成人教育与成人视频": "adult"} {
		r := e.Classify(Input{Title: title})
		if r.Category != want {
			t.Errorf("%s: %+v", title, r)
		}
	}
}

func TestReferenceAdultMatchesResourcePolicy(t *testing.T) {
	for _, parents := range []map[string]string{nil, {"course": "adult"}} {
		e := NewEngineWithTree([]Rule{
			{Category: "adult", Kind: "keyword", Pattern: "成人", Weight: 1},
			{Category: "adult", Kind: "keyword", Pattern: "Obscure", Weight: 1.5},
			{Category: "adult", Kind: "keyword", Pattern: "re:age[0-9]+", Weight: 1.5},
			{Category: "adult", Kind: "extension", Pattern: "xyz", Weight: 1},
			{Category: "course", Kind: "keyword", Pattern: "workbook", Weight: 1.5},
		}, parents)
		for _, in := range []Input{
			{Title: "A new book"}, {Title: "成人高考"}, {Title: "成人"}, {Title: "AUDIO_NSFW"},
			{Title: "Title", Description: "Obscure"}, {Title: "obscure workbook"},
			{Title: "Obscured"}, {Title: "AGE12"}, {Title: "workbook"}, {Title: "file.xyz.torrent"},
			{Title: "Book", Description: "AGE42"},
		} {
			if got, want := e.ReferenceAdult(in.Title, in.Description), e.Classify(in).Adult; got != want {
				t.Errorf("%q/%q: got %v want %v", in.Title, in.Description, got, want)
			}
		}
	}
}

func TestCompoundFileTypes(t *testing.T) {
	e := testEngine()
	for _, tt := range []struct{ file, category, tag string }{
		{"itwikisource-20261201-all-titles.gz", "dataset", "GZIP"},
		{"itwikisource-20261201-user_groups.sql.gz", "dataset", "SQL"},
		{"itwikisource-20261201-pages-meta-history.xml.7z", "dataset", "XML"},
		{"frwiktionary-latest-stub-articles.xml.gz", "dataset", "XML"},
		{"geography.tsv.zst", "dataset", "TSV"},
		{"tables.sqlite3", "dataset", "SQLite"},
		{"sample.parquet.xz", "dataset", "Parquet"},
		{"wlroots-0.20.3-1-x86_64.pkg.tar.zst", "software", ""},
		{"studio-4.2-linux-amd64.zip", "software", ""},
		{"textures.blend", "material", "3D模型"},
		{"unknown.zip", Uncategorized, ""},
	} {
		r := e.Classify(Input{Title: "Downloads", Files: []File{{Path: tt.file, Size: 5000}}})
		if r.Category != tt.category || tt.tag != "" && !slices.Contains(r.Tags, tt.tag) {
			t.Errorf("%s: %+v", tt.file, r)
		}
	}
}

func TestDumpIndexWithNovelKeywordRules(t *testing.T) {
	// Production has both legacy text rules. A compressed table of
	// offsets is still an index, even with a historical library vote.
	e := NewEngine([]Rule{
		{Category: "novel", Kind: "keyword", Pattern: "txt", Weight: .4},
		{Category: "novel", Kind: "keyword", Pattern: `re:\.txt\b`, Weight: .7},
	})
	for _, title := range []string{
		"frwikiquote-20260401-pages-articles-multistream-index.txt.bz2",
		"ruwiki-20261201-pages-articles-multistream-index6.txt-p11085766p11691458.bz2",
	} {
		r := e.Classify(Input{Title: title, LibraryCategory: "novel"})
		if r.Category != "dataset" || !slices.Contains(r.Tags, "TXT") || !slices.Contains(r.Tags, "BZIP2") {
			t.Errorf("%s: %+v", title, r)
		}
	}
	if got := e.Classify(Input{Title: "小说全集.txt"}).Category; got != "novel" {
		t.Errorf("lost real novel: %s", got)
	}
}

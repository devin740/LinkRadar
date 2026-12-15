package classify

import "testing"

func TestTitlePayloadAndContext(t *testing.T) {
	e := testEngine()
	for _, tc := range []struct {
		in   Input
		want string
	}{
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

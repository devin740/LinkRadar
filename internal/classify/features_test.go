package classify

import "testing"

func TestTitleSpecificity(t *testing.T) {
	e := testEngine()
	for title, want := range map[string]string{
		"ePub 阅读器 EPUB Reader 2.8.7 MAS 电子书阅读": "macos",
		"MX-25.3_Xfce_x64.iso.torrent":         "software",
		"Pop!_OS":                              "software",
		"山怪巨魔2 (2025)":                         "video",
		"犯罪都市4 (2024)":                         "video",
		"少儿语文综合动画课（全套）":                        "k12",
		"孩子成长课外读物（全）":                          "book",
		"考研复试PPT合集[模板+预览图]":                    "template",
		"百科全书系列":                               "book",
		"亚马逊畅销书 TOP 100":                       "book",
		"亲子教育系列课":                              "course",
		"如何塑造与提升职业竞争力":                         "skill",
		"事业单位系统班":                              "exam",
		"2026初级会计考试":                           "exam",
		"新加坡影视大合集":                             "video",
		"导演作品 35 部蓝光合集":                        "video",
		"山路2 (2025)":                           "video",
		"海岸线_S02E03_WEB-DL_1080p":              "tv",
		"City_Catalogue_2025.parquet":          "dataset",
		"Ubuntu_24.04_LTS_amd64.iso":           "software",
		"移动端 OCR识别v4.0 自定义接口":                  "software",
		"应用程序 v3.7.1 macOS MAS":                "macos",
		"《算法图解》精读笔记 电子书":                       "book",
		"影视合集下载器 v2.6.1":                       "software",
		"影视后期剪辑教程":                             "skill",
		"街角 (19)":                              "uncategorized",
		"合同2.0 (2024)":                         "office-doc",
		"银河2":                                  "uncategorized",
		"alpha_beta_v2.3":                      "uncategorized",
		"课外读物推荐清单模板":                           "template",
	} {
		got := e.Classify(Input{Title: title})
		if got.Category != want && BuiltinParents[got.Category] != want {
			t.Errorf("%q = %s want %s (%v)", title, got.Category, want, got.Scores)
		}
	}
}

func TestNestedFileEvidence(t *testing.T) {
	e := testEngine()
	for _, tc := range []struct {
		files []File
		want  string
	}{
		{[]File{{"课程/第十二课/01.mp4", 100}, {"课程/第十三课/02.mkv", 100}, {"封面.png", 1}}, "course"},
		{[]File{{"video/Season 02/Episode 03.mkv", 100}, {"video/Season 02/Episode 04.mp4", 120}}, "tv"},
		{[]File{{"recordings/第2讲_1080p.mp4", 10}, {"recordings/第3讲_1080p.mp4", 5}}, "course"},
		{[]File{{"samples/trailer.1080p.mkv", 800}, {"main.epub", 60}}, "book"},
		{[]File{{"Source/Season 1/episode 01.ts", 100}, {"src/index.ts", 20}}, Uncategorized},
		{[]File{{"lecture_01.mkv", 1}, {"another.zip", 100}}, Uncategorized},
	} {
		if r := e.Classify(Input{Title: "Archive", Files: tc.files}); r.Category != tc.want {
			t.Errorf("%v = %s want %s (%v)", tc.files, r.Category, tc.want, r.Scores)
		}
	}
}

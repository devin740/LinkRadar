package classify

import "testing"

func TestContentRating(t *testing.T) {
	for _, title := range []string{"成人自考招生指南", "Adult education and literacy", "SSIS-123 setup.exe", "SQL Server SSIS 123 tutorial", "第91课 视频地址说明", "Sex education in adult populations"} {
		if r := TitleRating(title); r != "" {
			t.Errorf("%s incorrectly flagged %s", title, r)
		}
	}
	for _, title := range []string{"ＳＳＩＳ－１２３", "NS\u200bFW_pack", "主播私密流出合集", "SSNI-123 中文字幕 高清.mp4", "成人电影 1080p"} {
		if r := TitleRating(title); !r.Hidden(true) || r.Hidden(false) {
			t.Errorf("%s visibility %q", title, r)
		}
	}
	if r := ContentRating(Input{Title: "资料归档", Files: []File{{Path: "folder/SSNI-123.mp4"}}}); r != Adult {
		t.Fatal(r)
	}
	if r := TitleRating("加入群聊，扫码领取资源"); r != Spam || !r.Hidden(false) {
		t.Fatal(r)
	}
}

func TestUnrelatedDHTNamesAreNotPublications(t *testing.T) {
	e := NewEngine([]Rule{{Kind: "source_hint", Category: "paper", Pattern: "论文", Weight: 1.4}})
	for _, title := range []string{"old", "sleep", "Electrical.2024.Addon", "Update2014"} {
		in := Input{Title: title, LibraryCategory: "paper", NativeDHT: true, SourceHints: []string{"论文"}}
		if got := e.Classify(in); got.Category == "paper" {
			t.Errorf("%s promoted on weak hints: %+v", title, got)
		}
		if got := e.Classify(Input{Title: title, LibraryCategory: "paper"}); got.Category == "paper" {
			t.Errorf("library title collision: %s", title)
		}
	}
	if got := e.Classify(Input{Title: "Sleep", UpstreamType: "release:paper"}); got.Category != "paper" {
		t.Errorf("publisher evidence lost: %+v", got)
	}
}

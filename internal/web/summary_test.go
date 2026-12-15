package web

import "testing"

func TestCardSummary(t *testing.T) {
	got := cardSummary("◎译　　名 PolarStar ◎片　　名 北极星 ◎年　　代 2017 ◎产　　地 中国大陆", "北极星")
	if want := "译名 PolarStar · 片名 北极星 · 年代 2017 · 产地 中国大陆"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if got := cardSummary("file: a.mp4 file: b.jpg", "x"); got != "" {
		t.Errorf("file listing kept: %q", got)
	}
	if got := cardSummary("一部关于成长与友情的温暖电影，讲述了两个少年的故事。", "x"); got != "一部关于成长与友情的温暖电影，讲述了两个少年的故事。" {
		t.Errorf("plain text changed: %q", got)
	}
}

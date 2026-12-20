package classify

import "testing"

func TestStreamLabelsAndControls(t *testing.T) {
	e := NewEngine(nil)
	positive := []string{"网红BJ裸舞.stripchat站_主播-【竖屏】开票大秀", "網紅ＢＪ裸舞．ＳＴＲＩＰＣＨＡＴ站_主播", "【合集】潮吹+口爆吞精", "国产JVID.性愛輔導員 全裸無遮", "JVID_无码流出", "StripChat live cam recording", "Chaturbate.webcam.show", "JVID.主播大秀.mp4", "全裸無遮_私拍", "無碼性愛影片", "無修正アダルト動画", "야동 모음", "películas para adultos", "Stripchat_直播錄屏", "【合集】口爆·吞精.mkv", "JVID 全裸無遮", "舞台_热舞_精选_裸舞", "超清 裸舞_合集", "JVID_第3期_寫真", "直播精选_室内_裸舞"}
	negative := []string{"中国好声音 直播录屏", "主播舞蹈大赛", "BJ旅行摄影", "Stripchat 公司新闻", "JVID 接口说明", "JVID-123.pdf", "关于裸舞的艺术史", "成人繼續教育", "潮吹 海岸风景", "口爆糖广告", "性教育辅导员", "性爱心理学讲座", "内衣设计教程", "直播带货 主播剪辑课", "cam recording tutorial", "JVIDEO live show", "stripchatty live cam recording", "全裸导演 电视剧 第1集", "裸体艺术摄影", "JVID 软件密码管理", "脱衣机说明书", "公司福利平台", "舞蹈直播合集", "朝の潮吹き岩", "潮吹・潮吹き岩", "Bücher für Erwachsene", "Adult education for nurses"}
	for want, list := range map[bool][]string{true: positive, false: negative} {
		for _, title := range list {
			r := e.Classify(Input{Title: title, Files: []File{{Path: "main.mp4", Size: 9}}})
			if r.Adult != want || e.ReferenceAdult(title, "") != want {
				t.Errorf("%q => %s want adult=%v", title, r.Category, want)
			}
		}
	}
	if !e.Classify(Input{Title: "Collection", Profile: VerifiedFiles([]File{{Path: "folder/StripChat_直播录屏.mkv", Size: 128}})}).Adult {
		t.Error("missing payload label")
	}
	t.Logf("stream labels=%d controls=%d", len(positive), len(negative))
}
func TestReleaseSpecificity(t *testing.T) {
	e := NewEngine(nil)
	for title, want := range map[string]string{"夜空 1080p BluRay": "movie", "Solstice.2160p.Blu-Ray.mkv": "movie", "电脑游戏 冰川": "pcgame", "電腦遊戲 星空": "pcgame", "夜空.S01E03.1080p.BluRay": "tv", "纪录片 1080p BluRay": "documentary", "美剧影视软件 去广告版": "software", "影视软件开发教程": "programming"} {
		if r := e.Classify(Input{Title: title}); r.Category != want {
			t.Errorf("%q => %s want %s %v", title, r.Category, want, r.Scores)
		}
	}
}

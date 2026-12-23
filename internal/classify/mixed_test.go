package classify

import "testing"

func TestMixedResourceTitles(t *testing.T) {
	e := testEngine()
	for want, titles := range map[string][]string{
		"adult":       {"约炮AI色剧吃瓜网：k 91a . c c ♥-精品探花", "約炮 AI 色劇吃瓜網 精選", "套路直播_凉子_瑜伽裤模拟榨", "套路直播_甜一_重度耳光道具sp_踢档sp", "0463-自带骚气的极品骚货反差婊 黑丝极品美腿 摄影", "115-吐血推荐！多套大尺度写真集", "Finger + Pussy Fucking -- The Only Guide", "Hypnosis Sex with Mylene 326 pics [AI Generated].zip", "DSOD-177", "[HD] DSOD-177 作品 オナニー", "(成年コミック) [name] book.zip", "studio.XXX.IMAGESET-group"},
		"hobby":       {"插花入门教程", "插花与花艺零基础班", "零基础学吉他", "烘焙视频课程", "Free knitting workshop", "Curso de ikebana", "生け花講座", "꽃꽂이 강좌", "Cours de poterie", "Malkurs für Anfänger", "Курс вязания", "Corso di ceramica", "คอร์สจัดดอกไม้"},
		"skill":       {"多行业实操案例+超强引流+盈利模式", "亚马逊广告投放技巧详解底层原理", "抖音电商流量运营必学提升流量", "淘宝爆款打造十步法解决爆款难题", "2023个人商业插画价值提升课", "花艺师职业培训课程", "磁力巨星最新最详细玩法 变现方法", "【投资底层逻辑】30分钟就能把投资的根本逻辑彻底搞懂"},
		"course":      {"《PS国际顶级创意课程》让你脑洞大开"},
		"book":        {"数字经济：内涵与路径 [经济管理] [pdf+全格式]"},
		"font":        {"【PS字体】2万多种PS专用字体 共37G"},
		"template":    {"20秒一个软体水球，实时物理模拟【Blender4.0几何节点预设】"},
		"software":    {"Chrome | 清除历史记录，缓存和Cookie Chrome ™ 1.3", "【猫番阅读】1.8.73 小说漫画动漫影视四合一，无广告+软件区-资源目录", "【听漾】1.0.0 免费听歌app 资源超全 无广告+软件区-资源目录", "甜瓜小说V3.3.2 免费阅读神器+软件区-资源目录"},
		"music":       {"周杰伦新专辑《太阳之子》MV+mp3", "ACG音乐 2021.01 夸克网盘资源", "Randy Rogers Band – Trouble 2013 Album Deluxe Edition HQ", "The Greatest Hits Of House (1988) Double Vinyl Album", "John Fogerty - Hoodoo (The Lost Album)", "[멜론] 2020년 11월 22일 실시간 TOP 100 [320Kbps].zip", "华语流行金曲100首", "J-Pop シングルコレクション"},
		"consolegame": {"King Oddball [主机游戏]"},
		"comic":       {"[作者] 黄金のラフ 全33巻.rar"},
	} {
		for _, title := range titles {
			r := e.Classify(Input{Title: title})
			if r.Category != want || (want == "adult" && !r.Adult) {
				t.Errorf("%s: %s want %s %v", title, r.Category, want, r.Scores)
			}
		}
	}
	for _, title := range []string{"成人教育 插花培训", "直播带货套路分析", "瑜伽裤营销课程", "摄影写真教程", "Sex education textbook", "DSOD-177 clinical research", "Age and sex with hypertension", "TED sex [Kiwix Metalink]", "儿童舞蹈直播", "Office XXX template", "商品摄影技巧"} {
		if r := e.Classify(Input{Title: title}); r.Adult {
			t.Errorf("false age flag %s", title)
		}
	}
}

func TestReleaseAndCourseEvidence(t *testing.T) {
	e := testEngine()
	for _, tc := range []struct{ title, desc, want string }{
		{"网易云韩语歌曲TOP200 mp3 夸克网盘资源", "", "music"},
		{"歌曲TOP100 转换工具播放器", "", "!music"},
		{"《100多道菜，实用教学让你从小白变大厨》", "", "hobby"},
		{"iOS实战开发之SPOC课程", "", "programming"},
		{"运营方法论 32讲", "", "skill"},
		{"学习方法论 32讲", "", "course"},
		{"Unit 2 Speak Out - Complete the conversation", "", "language"},
		{"《最后的咒语》v1.2.19.2中文版", "游戏介绍\n回合制战棋", "game"},
		{"《深海迷航：冰点之下》v49636正式版", "游戏介绍\n本作是一款独立扩展包", "game"},
		{"《最后的咒语》v1.2中文版", "游戏介绍\n版本介绍|赠多项修改器", "game"},
		{"《深海迷航》v49636正式版", "游戏介绍\n支持键盘.鼠标.手柄|赠多项修改器", "pcgame"},
		{"《深海迷航》v49636 修改器", "游戏介绍\n支持键盘.鼠标.手柄", "game-tools"},
		{"《作者手册》v1.0", "书评里提到游戏介绍", "!game"},
	} {
		r := e.Classify(Input{Title: tc.title, Description: tc.desc})
		if tc.want == "!"+r.Category || tc.want[0] != '!' && tc.want != r.Category {
			t.Errorf("%q: want %s got %s (%v)", tc.title, tc.want, r.Category, r.Scores)
		}
	}
}

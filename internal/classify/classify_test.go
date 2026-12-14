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
	if r := e.Classify(Input{Title: "繁花 第二季 电视剧 4K"}); r.Category != "video" {
		t.Errorf("%+v", r)
	}
	if r := e.Classify(Input{Title: "寻妻路上（149集）", SourceHints: []string{"短剧"}}); r.Category != "video" {
		t.Errorf("%+v", r)
	}
	if r := e.Classify(Input{Title: "Python 教程 工具"}); r.Category != "course" {
		t.Errorf("%+v", r)
	}
	if r := e.Classify(Input{Title: "x", UpstreamType: "movie"}); r.Category != "video" {
		t.Errorf("%+v", r)
	}
	// Ambiguous: software 0.7 vs course 0.7 -> no clear lead -> uncategorized.
	if r := e.Classify(Input{Title: "软件 教程"}); r.Category != Uncategorized {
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
	if NewEngineWithTree(rules, nil).Version() == e.Version() {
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

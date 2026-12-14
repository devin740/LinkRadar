package render

import "testing"

func TestLooksLikeShell(t *testing.T) {
	cases := map[string]bool{
		`<html><body><div id="app"></div><script src="/app.js"></script></body></html>`:                          true,
		`<html><body><script>render()</script><p>x</p></body></html>`:                                            true,
		`<html><body><h1>标题</h1><p>` + string(make([]byte, 0)) + `这是一篇很长的文章` + longText() + `</p></body></html>`: false,
		`<html><body><p>没有脚本的页面</p></body></html>`:                                                               false,
	}
	for in, want := range cases {
		if got := LooksLikeShell([]byte(in)); got != want {
			t.Errorf("%.60q -> %v want %v", in, got, want)
		}
	}
	if New("", 2) != nil {
		t.Fatal("empty URL must disable rendering")
	}
}

func longText() string {
	s := "<script>x()</script>"
	for i := 0; i < 80; i++ {
		s += "正文内容段落。"
	}
	return s
}

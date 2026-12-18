package render

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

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

func TestShellUnicodeAndPopulatedList(t *testing.T) {
	js := `<script src="app.js"></script>`
	if !LooksLikeShell([]byte("<main id='__next'>" + strings.Repeat("页面加载中", 35) + "<noscript>" + longText() + "</noscript></main>" + js)) {
		t.Error("CJK SPA not detected")
	}
	if LooksLikeShell([]byte(strings.Repeat(`<a href="/page">item</a>`, 10) + js)) {
		t.Error("populated list should stay static")
	}
}

func TestRemoteLazyPage(t *testing.T) {
	endpoint := os.Getenv("LR_TEST_BROWSER")
	if endpoint == "" {
		t.Skip("start disposable headless Chrome and set LR_TEST_BROWSER")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><main id="app" aria-busy="true">loading</main>
<script>setTimeout(()=>{const x=document.querySelector("main");x.style.height="300vh";
x.innerHTML='<a href="/page">item</a>';x.removeAttribute("aria-busy");
window.addEventListener('scroll',()=>{const b=document.createElement('button'); b.dataset.downloadUrl='/late.zip';x.append(b)},{once:true})},1800)</script></body></html>`)
	}))
	defer srv.Close()
	page, _, err := New(endpoint, 1).Render(context.Background(), srv.URL, 12*time.Second)
	if err != nil || !strings.Contains(page, `data-download-url="/late.zip"`) {
		t.Fatalf("late item missing: %v, %s", err, page)
	}
}

func TestBusyBrowserDoesNotBlockCrawler(t *testing.T) {
	r := New("http://unused.invalid", 1)
	r.slots <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, _, err := r.Render(ctx, "https://page.invalid", time.Second); err != ErrBusy {
		t.Fatalf("full browser should defer immediately: %v", err)
	}
}

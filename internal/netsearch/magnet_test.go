package netsearch

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
)

func TestLemonPublicResultsAndRestriction(t *testing.T) {
	for _, tc := range []struct{ mode, kind string }{
		{"public", ""}, {"captcha", fetch.KindRestricted}, {"robots", fetch.KindRestricted}, {"denied", fetch.KindRestricted},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					switch tc.mode {
					case "robots":
						fmt.Fprint(w, "User-agent: *\nDisallow: /search\n")
					case "denied":
						w.WriteHeader(403)
					default:
						fmt.Fprint(w, "User-agent: *\nAllow: /\n")
					}
					return
				}
				if tc.mode == "robots" || tc.mode == "denied" {
					t.Error("robots protection ignored")
				}
				if tc.mode == "captcha" {
					fmt.Fprint(w, `<form action="/captcha"></form>`)
					return
				}
				if r.URL.Path != "/search" || r.URL.Query().Get("keyword") != "Example 1" {
					t.Errorf("unexpected request %s", r.URL)
				}
				fmt.Fprint(w, `<div class="result"><h3>Example 1</h3><a href="https://pan.quark.cn/s/abc12345">分享</a>提取码 7bNG</div>
 <li><button data-magnet="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Data"></button></li>
 <a href="https://other.example/detail/123">Ignore</a>`)
			}))
			defer srv.Close()
			m := magnetSearch{id: "hashcards", home: srv.URL, query: "/search?keyword=", spacing: time.Millisecond}
			hits, err := m.Search(context.Background(), &Client{Fetch: fetch.New(nil, 1<<20, "LinkRadar", true)}, "Example 1")
			if fetch.KindOf(err) != tc.kind || tc.kind == "" && (err != nil || len(hits) != 2 || hits[0].Links[0].Code != "7bNG" || hits[1].Title != "Data") {
				t.Fatalf("%+v %v", hits, err)
			}
		})
	}
}

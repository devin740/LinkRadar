package netsearch

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
)

func TestRelevantAndDecode(t *testing.T) {
	hits := []Hit{
		{Title: "庆余年 第二季", Links: []ingest.CandidateLink{{URI: "https://pan.quark.cn/s/aaaaaaaaaaaa"}}},
		{Title: "推荐：别的剧", Links: []ingest.CandidateLink{{URI: "https://pan.quark.cn/s/bbbbbbbbbbbb"}}},
		{Title: "庆余年 无链接"},
	}
	if got := Relevant(hits, "庆余年"); len(got) != 1 || got[0].Title != "庆余年 第二季" {
		t.Fatalf("%+v", got)
	}
	enc := base64.StdEncoding.EncodeToString([]byte("pan.baidu.com/s/1abcDEF"))
	if got := decodeShareURL(enc); got != "https://pan.baidu.com/s/1abcDEF" {
		t.Fatal(got)
	}
	if decodeShareURL("https://x.y/z") != "https://x.y/z" || decodeShareURL("!!") != "" {
		t.Fatal("plain/invalid")
	}
}

// A list → detail site: the result list links to post pages that carry the share links.
func TestListDetailEngine(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/search":
			fmt.Fprintf(w, `<html><body><div class="item"><h2><a href="/p/1">繁花 全30集</a></h2></div>
				<div class="item"><h2><a href="/p/2">无关的东西</a></h2></div></body></html>`)
		case "/p/1":
			fmt.Fprint(w, `<html><body><div class="post">夸克：<a href="https://pan.quark.cn/s/abcabcabc123">下载</a> 提取码：x9y8</div></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	e := &listDetail{id: "t", name: "t", home: srv.URL + "/", search: srv.URL + "/search?q=%s", item: ".item", titleSel: "h2 a", content: ".post"}
	c := &Client{Fetch: fetch.New(nil, 1<<20, "test", true), Interval: 10 * time.Millisecond}
	var got []Hit
	Run(context.Background(), c, []Engine{e}, "繁花", 10*time.Second, func(_ Engine, hits []Hit, rep EngineReport) {
		got = hits
		if rep.Error != "" {
			t.Error(rep.Error)
		}
	})
	if len(got) != 1 || got[0].Title != "繁花 全30集" || len(got[0].Links) != 1 || got[0].Links[0].Code != "x9y8" {
		t.Fatalf("%+v", got)
	}
	cands := Candidates("t", got)
	if len(cands) != 1 || cands[0].SourceID != "search-t" || cands[0].PageURL != srv.URL+"/p/1" {
		t.Fatalf("%+v", cands)
	}
}

func TestRelevantReleaseAndFileRanking(t *testing.T) {
	l := []ingest.CandidateLink{{URI: "https://example.org/book.zip"}}
	hits := []Hit{
		{Title: "Article", Content: "Data Studio", Links: l},
		{Title: "Bundle", Meta: ingest.Meta{Files: []classify.File{{Path: "data/studio.pdf"}}}, Links: l},
		{Title: "Data_Studio", Links: l}, {Title: "Studio", Links: l},
	}
	got := Relevant(hits, "ＤＡＴＡ.Studio")
	if len(got) != 3 || got[0].Title != "Data_Studio" || got[1].Title != "Bundle" {
		t.Fatalf("%+v", got)
	}
}

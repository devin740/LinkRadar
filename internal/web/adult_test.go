package web

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestAdultVisibilityAndEducation(t *testing.T) {
	ctx := context.Background()
	s, err := New(testdb.New(t), &config.Config{AutoPublish: true, HideAdult: true})
	if err != nil {
		t.Fatal(err)
	}
	var sites crawler.SiteClassifier
	if err = sites.Load(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	cat, _, _ := sites.Classify("2027成人自考学历/文凭", "中公自考考前培训提供2027成人自考、成人本科文凭", "成人自考培训班 成人自考学历教育 成人本科文凭", "example.org", nil)
	if cat != "edu-exam" {
		t.Errorf("site %s", cat)
	}
	for i, tc := range []struct{ title, source, want string }{
		{"【91成人视频2027@夸克UC搜】【新番预告】MIDA-880", "动漫", "adult"},
		{"吃瓜91视频地址：示例.mp4", "小学", "adult"},
		{"第91课 视频地址说明.mp4", "", "course"},
		{"【中考化学】教材基础实验热点题型归纳(全国通用版).pdf", "", "k12"},
		{"我不在那儿 I’m Not There (2007) | 7.9分", "", "movie"},
		{"成人自考学历/文凭", "成人", "exam"},
		{"360游戏浏览器最新版", "", "software"},
		{"58_Lesson 58 There be 句型.mp4", "", "language"},
		{"noble music project - my first love.mp3", "", "music"},
		{"第21集 好马一族 The Noble Horse.mp4", "", "tv"},
		{"[血色将至 There Will Be Blood][2007][剧情/惊悚][美国]", "", "movie"},
	} {
		u := fmt.Sprintf("https://pan.quark.cn/s/1234567abcf%d", i)
		_, err = s.Pipeline.Ingest(ctx, ingest.Candidate{Title: tc.title, SourceCategory: tc.source, SourceID: "fixture", ItemKey: fmt.Sprint(i), PageURL: u, Links: []ingest.CandidateLink{{URI: u}}})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		if err = s.Pool.QueryRow(ctx, "select category from resources where title=$1", tc.title).Scan(&got); err != nil || got != tc.want {
			t.Errorf("%s: %s want %s (%v)", tc.title, got, tc.want, err)
		}
	}
	save := func(f url.Values) {
		req := httptest.NewRequest("POST", "/admin/settings", strings.NewReader(f.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		s.adminSettingsUpdate(httptest.NewRecorder(), req)
	}
	for _, show := range []bool{false, true, false, true} {
		f := url.Values{"section": {"collection"}, "auto_publish": {"on"}}
		if show {
			f.Set("show_adult", "on")
		}
		save(f)
		save(url.Values{"section": {"pause"}, "collection_paused": {"on"}})
		if s.st(ctx).HideAdult == show {
			t.Fatal("wrong switch state")
		}
		cats, err := s.publicCategories(ctx)
		adult, parent := findCategory(cats, "adult")
		if err != nil || (adult != nil) != show || show && (parent.Slug != "video" || adult.Count != 2) {
			t.Fatalf("show=%t tree adult=%+v parent=%+v err=%v", show, adult, parent, err)
		}
		vid, _ := findCategory(cats, "video")
		l, err := s.list(ctx, Filter{Category: "video", Public: true})
		if err != nil || l.Total != vid.Count || l.Total != 3+map[bool]int{true: 2}[show] {
			t.Fatalf("video count %v %v %v", vid, l, err)
		}
		menuAdult := 0
		for _, sec := range s.menu(ctx) {
			if sec.Key == "video" {
				for _, c := range sec.Children {
					if c.Key == "adult" {
						menuAdult++
					}
				}
			}
		}
		if menuAdult != map[bool]int{true: 1}[show] {
			t.Fatal("menu cache crossed visibility settings")
		}
		for _, f := range []Filter{{Public: true, Category: "adult"}, {Public: true, Query: "MIDA"}} {
			res, err := s.list(ctx, f)
			want := 0
			if show {
				want = 1
				if f.Category == "adult" {
					want = 2
				}
			}
			if err != nil || res.Total != want {
				t.Errorf("show=%v filter=%v list=%+v err=%v", show, f, res, err)
			}
		}
	}
}

func TestIndependentRatingEnforcedOnWebAndAI(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	s, err := New(db, &config.Config{HideAdult: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO resources(title,category,manual_locks,meta) VALUES
 ('Locked archive','movie','{category}','{}'),
 ('Locked spam','software','{category}','{}'),
 ('Legacy archive','book','{}','{"files":[{"path":"folder/SSNI-123.mp4"}]}');
 INSERT INTO resource_content_flags VALUES (1,'sensitive'),(2,'spam')`)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, hide := range []bool{true, false} {
		st := s.st(ctx)
		st.HideAdult = hide
		if _, err := s.Settings.Save(ctx, st); err != nil {
			t.Fatal(err)
		}
		for _, id := range []int64{1, 2, 3} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("GET", fmt.Sprintf("/r/%d", id), nil)
			h.ServeHTTP(rec, req)
			ai, err := s.aiResourceDetail(ctx, req, id)
			if hide || id == 2 {
				if rec.Code != 404 || ai != nil || !errors.Is(err, pgx.ErrNoRows) {
					t.Fatalf("resource %d visible via detail: http %d, ai=%+v err=%v", id, rec.Code, ai, err)
				}
			} else if rec.Code != 200 || err != nil || ai == nil {
				t.Fatalf("resource %d still hidden: http %d, ai=%+v err=%v", id, rec.Code, ai, err)
			}
		}
	}
}

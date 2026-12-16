package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/linkcheck"
	"github.com/devin740/LinkRadar/internal/netsearch"
)

// Same inputs on both checkouts. A synthetic upstream contains five works
// only under their other name, twenty local titles and five unrelated controls.
var replayCases = map[string][]string{
	"zh": {"机器学习 数据集", "吾輩は猫である", "夏目漱石", "公共数据", "机器学习", "中文入门", "水利年鉴", "大学物理", "古典文学", "植物图谱", "开源地图", "统计学", "诗经", "陶瓷艺术", "国语词典", "古代建筑", "城市交通", "水墨画", "摄影教程", "几何学", "文献目录", "珠算教程", "自然地理", "宋词鉴赏", "京剧选段", "缺失作品", "未知手册", "空白片库", "没有结果", "无此词条"},
	"en": {"machine learning dataset", "I Am a Cat", "Natsume Soseki", "open data", "machine learning", "Linux Mint", "OpenStreetMap", "Big Buck Bunny", "Sintel", "Python handbook", "ocean atlas", "city history", "public domain", "space exploration", "climate change", "nature guide", "railway maps", "ocean temperature", "birdwatching", "classical music", "digital typography", "open textbooks", "ancient sculpture", "star chart", "coastal geology", "absent data", "missing books", "unlisted manual", "unknown guide", "unavailable atlas"},
	"ja": {"機械学習 データセット", "吾輩は猫である", "夏目漱石", "オープンデータ", "機械学習", "日本語講座", "青空文庫", "地域統計", "地方鉄道", "日本美術", "国語辞典", "俳句集", "小説全集", "東京地図", "北海道旅行", "世界遺産", "京都の庭園", "地質調査", "文学史", "古典音楽", "温泉案内", "平安時代", "関西方言", "茶道入門", "火山観測", "該当なし", "不明な作品", "未登録資料", "未収録作品", "存在しない本"},
}

type measuredEngine struct {
	*fakeEngine
	name, uri string
}

func (e measuredEngine) Search(ctx context.Context, c *netsearch.Client, q string) ([]netsearch.Hit, error) {
	title := "unrelated noise"
	if q == e.name {
		title = e.name
	}
	return []netsearch.Hit{{Title: title, Links: []ingest.CandidateLink{{URI: e.uri}}}}, nil
}

func TestLanguageReplay90(t *testing.T) {

	// The file checker only calls the local mock, never a real provider.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Range", "bytes 0-0/8")
		w.WriteHeader(206)
		w.Write([]byte("P"))
	}))
	defer srv.Close()

	for _, lang := range []string{"zh", "en", "ja"} {
		// One fresh database per language. Preserve the actual per-minute limit.
		f := setup(t)
		addEngineSource(t, f.pool, "archive")
		var elapsed []time.Duration
		positive, empty, negative, failed := 0, 0, 0, 0
		for i, q := range replayCases[lang] {
			want := q
			if i < 5 {
				other := "en"
				if lang == "en" {
					other = "ja"
				}
				want = replayCases[other][i]
			}
			if i >= 25 {
				want = "absent"
			}
			uri := fmt.Sprintf("%s/%s-%d.zip", srv.URL, lang, i)
			f.rt.Engines = []netsearch.Engine{measuredEngine{&fakeEngine{id: "archive"}, want, uri}}
			check := linkcheck.Checker{Fetch: fetch.New(nil, 1024, "test", true)}
			start := time.Now()
			r := httptest.NewRequest("POST", "/api/search/online", strings.NewReader(url.Values{"q": {q}, "language": {lang}, "request_id": {fmt.Sprintf("lr-%s-%02d", lang, i)}}.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Accept-Language", lang)
			r.AddCookie(&http.Cookie{Name: "lr-search", Value: strings.Repeat("a", 64)})
			w := httptest.NewRecorder()
			f.h.ServeHTTP(w, r)
			var result struct {
				ID string `json:"task_id"`
			}
			if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" {
				t.Fatalf("%s %d: %d %s", lang, i, w.Code, w.Body)
			}
			runPending(t, f.rt, jobs.LaneInteractive)
			w = f.send("GET", "/api/search/tasks/"+result.ID, "", "a", false)
			var v struct {
				Results []struct {
					Title string
					ID    int64
				}
				Status, Scope string
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Scope != "online" {
				t.Fatalf("invalid read %d", w.Code)
			}
			if v.Status != "completed" {
				failed++
				continue
			}
			if len(v.Results) == 0 {
				empty++
				if i >= 25 {
					negative++
				}
				continue
			}
			if i >= 25 {
				t.Errorf("negative %s %d returned a result", lang, i)
				continue
			}
			for _, item := range v.Results[:min(5, len(v.Results))] {
				if item.Title == want && count(t, f.pool, "SELECT count(*) FROM resource_links WHERE resource_id=$1 AND canonical_url=$2", item.ID, uri) == 1 && check.Check(t.Context(), uri, "").State == linkcheck.OK {
					positive++
					elapsed = append(elapsed, time.Since(start))
					break
				}
			}
		}
		slices.Sort(elapsed)
		if len(elapsed) == 0 {
			t.Fatal("no confirmed fixture")
		}
		t.Logf("%s top5=%d/25 negative=%d/5 empty=%d/30 failed=%d/30 local P50=%v P95=%v", lang, positive, negative, empty, failed, elapsed[(len(elapsed)-1)/2], elapsed[(len(elapsed)*95-1)/100])
		if positive < 20 || negative != 5 || failed != 0 {
			t.Errorf("replay failed %s", lang)
		}
	}
}

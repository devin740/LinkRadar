package web

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Fixed labelled synthetic collection. Do not use these labels for tuning.
// Topic, exact and unanswerable intents have different denominators.
func TestWorkHoldout(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	s, e := New(pool, &config.Config{})
	if e != nil {
		t.Fatal(e)
	}
	labels := map[int64]string{}
	add := func(label, title string) {
		var id int64
		err := pool.QueryRow(ctx, `INSERT INTO resources(title,origin_source,meta,search_tsv) VALUES ($1,'fixture','{"title_language":"en","version":"1","author":"K. North"}',array_to_tsvector($2::text[])) RETURNING id`, title, textsearch.DocTokens(title)).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		labels[id] = label
	}
	for _, topic := range [][2]string{{"sky", "Astronomy 天文学"}, {"plant", "Botany 植物学"}, {"map", "Cartography 地图学 地図学"}, {"photo", "Photography 摄影 写真"}, {"jazz", "Jazz 爵士乐 ジャズ"}, {"robot", "Robotics 机器人 ロボット"}} {
		for i, name := range []string{"Mercury 水星", "Lotus 莲花 蓮", "Oasis", "Voyager", "Rivers", "Moon", "Cloud", "Mars", "Aurora", "Orion"} {
			title := topic[1] + " Field Guide 手册 ガイド · " + name
			for _, ch := range []int{2, 1} {
				add(fmt.Sprintf("%s%d", topic[0], i+1), fmt.Sprintf("%s Chapter %d", title, ch))
			}
		}
	}
	add("atlas21", "Atlas 星图 星図 2.1 Linux")
	add("atlas18", "Atlas 星图 星図 1.8 Linux")
	add("island", "Treasure Island Stevenson 金银岛 史蒂文森 宝島 スティーヴンソン")
	add("journey", "Journey to the West 西游记 西遊記")
	add("rail", "Night on the Galactic Railroad 银河铁道之夜 銀河鉄道の夜")
	data, err := os.ReadFile("../../testdata/work-holdout.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"zh", "en", "ja"} {
		var ms []int64
		var correct, hit, none, empty, short, dupes, returned, wrong, merged int
		for _, line := range strings.Split(string(data), "\n") {
			v := strings.Split(strings.TrimSuffix(line, "\r"), "|")
			if v[0] != lang {
				continue
			}
			before := time.Now()
			l, err := s.list(ctx, Filter{Group: true, Public: true, Query: v[2], Language: lang, PerPage: 10})
			if err != nil {
				t.Fatal(err)
			}
			ms = append(ms, time.Since(before).Microseconds())
			seen := map[string]bool{}
			n := 0
			for _, c := range l.Cards {
				id := labels[c.ID]
				returned++
				if seen[id] {
					dupes++
				} else if strings.HasPrefix(id, v[3]) {
					n++
				}
				seen[id] = true
				if len(c.Members) > 0 {
					merged++
					for _, m := range c.Members {
						if labels[m.ID] != id {
							wrong++
							break
						}
					}
				}
			}
			if len(l.Cards) == 0 {
				empty++
			} else if len(l.Cards) < 10 {
				short++
			}
			switch v[1] {
			case "topic":
				correct += n
				if n != 10 {
					t.Log(v[2], "distinct", n)
				}
			case "single":
				if len(l.Cards) > 0 && labels[l.Cards[0].ID] == v[3] {
					hit++
				} else {
					t.Log("miss", v[2])
				}
			case "none":
				if len(l.Cards) == 0 {
					none++
				} else {
					t.Log("unexpected", v[2])
				}
			}
		}
		sort.Slice(ms, func(i, j int) bool { return ms[i] < ms[j] })
		if len(ms) != 20 || wrong > 0 || correct < 85 || hit != 8 || none != 2 || merged == 0 || dupes*10 > returned {
			t.Fatal(lang, len(ms), wrong, correct)
		}
		t.Logf("%s topic=%d/100 single=%d/8 none=%d/2 empty=%d short=%d repeats=%d/%d falseMerge=%d/%d p50/p95_us=%d/%d", lang, correct, hit, none, empty, short, dupes, returned, wrong, merged, ms[9], ms[18])
	}
}

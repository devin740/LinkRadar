package web

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestLiteralTitleAndExclusions(t *testing.T) {
	s := &Server{Pool: testdb.New(t)}
	ctx := context.Background()
	p := ingest.New(s.Pool, ingest.Options{AutoPublish: true})
	if err := p.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	file := "2026software01os22" + strings.Repeat("example", 7)
	// Same token pieces, different order. Lookups must verify literal names.
	other := "2026software22os01" + strings.Repeat("example", 7)
	version := "Example Utilities 工具合集版_v1.2.34"
	for i, title := range []string{file, other, version, "Example Utilities 工具合集版_v1.2.35", "Open Data Kit", "Open Kit Data", "Open Data Kit 预告", "Linux Web-DL"} {
		url := fmt.Sprintf("https://pan.quark.cn/s/1234567abcd%d", i)
		r, err := p.Ingest(ctx, ingest.Candidate{SourceID: "fixture", ItemKey: fmt.Sprint(i), PageURL: url, Title: title, Links: []ingest.CandidateLink{{URI: url}}})
		if err != nil || r.Status != "created" {
			t.Fatal(r, err)
		}
	}
	for q, n := range map[string]int{file: 1, other: 1, version: 1, "工具合集版_v1.2.39": 0, `"open data"`: 2, `“open data” -预告`: 1, `open -“kit data”`: 2, "open data": 3, "-预告": 0, "Web-DL": 1, `"open%"`: 0} {
		got, err := s.list(ctx, Filter{Query: q})
		if err != nil || len(got.Cards) != n {
			t.Fatalf("%s %v %+v", q, err, got)
		}
	}
	if !localOnly(`"open data" -预告`) || localOnly("web-dl") {
		t.Fatal("unexpected online search policy")
	}
}

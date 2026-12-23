package web

import (
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestDistributionWindowsAndSites(t *testing.T) {
	ctx := t.Context()
	s := &Server{Pool: testdb.New(t)}
	at := time.Date(2026, 1, 1, 0, 15, 0, 0, cst)
	_, err := s.Pool.Exec(ctx, `WITH added AS (
 INSERT INTO resources(title,name_key,created_at,status)
 SELECT x,x,$1::timestamptz - x::interval,CASE WHEN x='1 minute' THEN 'hidden' ELSE 'published' END
 FROM unnest(ARRAY['1 minute','2 minutes','30 minutes','1 hour','24 hours','168 hours','720 hours']) x
 RETURNING id,title)
 INSERT INTO resource_languages(resource_id,codes)
 SELECT id,CASE WHEN title='2 minutes' THEN ARRAY['en','de','en'] ELSE ARRAY['de'] END
 FROM added WHERE title <> '720 hours'`, at)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO repos(id,full_name,language,is_fork,first_seen_at)
 VALUES (1,'org/main','Go',false,$1::timestamptz - interval '5 minutes'),
        (2,'org/fork','Go',true,$1),(3,'org/future','Go',false,$1::timestamptz + interval '1 hour')`, at)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.countLanguages(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	a := d.All
	if d.PreviousDay != 1 || a.Total != 7 || a.One != 3 || a.Day != 4 || a.Week != 5 || a.Month != 6 || a.Hours[0] != 2 || a.Hours[1] != 2 || a.Hours[2] != 0 || a.Days[0] != 2 || a.Days[1] != 3 || a.Days[7] != 1 || a.Seeds == 0 {
		t.Fatalf("bad windows %+v", a)
	}
	got := map[string]int{}
	for _, v := range d.Languages {
		got[v.Code] = v.Total
	}
	if got["en"] != 1 || got["de"] != 5 || got["und"] != 2 || got["Go"] != 0 {
		t.Fatal(got)
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO sites(host,url,title,status,lang,inbound) VALUES
 ('popular.test','https://popular.test','Test','ok','zh',30),('local.test','https://local.test','Test','ok','de_DE',1)`)
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.siteList(ctx, SiteFilter{Preferred: "de"})
	if err != nil || len(l.Cards) != 2 || l.Cards[0].Host != "local.test" {
		t.Fatal(l, err)
	}
}

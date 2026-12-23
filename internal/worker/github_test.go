package worker

import (
	"encoding/json"
	"testing"
)

func TestSplitQuery(t *testing.T) {
	p := splitQuery("stars:100..199")
	if len(p) != 2 || p[0] != "stars:150..199" || p[1] != "stars:100..149" {
		t.Fatalf("%v", p)
	}
	p = splitQuery("stars:150..150")
	if len(p) != 1 || p[0][:len("stars:150..150 created:2008-01-01..")] != "stars:150..150 created:2008-01-01.." {
		t.Fatalf("%v", p)
	}
	p = splitQuery("stars:150..150 created:2020-01-01..2020-01-11")
	if len(p) != 2 || p[0] != "stars:150..150 created:2020-01-01..2020-01-06" || p[1] != "stars:150..150 created:2020-01-07..2020-01-11" {
		t.Fatalf("%v", p)
	}
	if splitQuery("stars:150..150 created:2020-01-01..2020-01-01") != nil {
		t.Fatal("single day cannot split")
	}
}

func TestPublicRepositoryMetadata(t *testing.T) {
	var rows []ghRepo
	if err := json.Unmarshal([]byte(`[
 {"id":1,"full_name":"test/ok","license":{"spdx_id":"MIT"}},
 {"id":2,"full_name":"test/unlicensed"},
 {"id":3,"full_name":"test/unknown","license":{"spdx_id":"NOASSERTION"}},
 {"id":4,"full_name":"test/private","private":true,"license":{"spdx_id":"MIT"}},
 {"id":5,"full_name":"test/other","archived":true,"license":{"spdx_id":"MIT"}},
 {"id":6,"full_name":"test/fork","fork":true,"license":{"spdx_id":"MIT"}}
 ]`), &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.indexable() != (r.ID != 4) || r.webCandidate(r.FullName) != (r.ID <= 3) || r.webCandidate("another/name") {
			t.Fatalf("indexable %s", r.FullName)
		}
	}
}

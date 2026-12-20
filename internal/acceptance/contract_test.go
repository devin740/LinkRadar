package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/linkcheck"
)

// Use the real provider parser, with all HTTP activity replaced by fixed
// metadata. This measures a replay, never the state of any public share.
type shareReplay struct{}

func (shareReplay) Do(_ context.Context, u string, _ fetch.Options) (*fetch.Response, error) {
	var body string
	switch {
	case strings.Contains(u, "sharepage/token"):
		body = `{"code":0,"data":{"stoken":"synthetic"}}`
	case strings.Contains(u, "pwd_id=fixture0000b"):
		body = `{"code":0,"data":{"list":[]}}`
	case strings.Contains(u, "pwd_id=fixture0000c"):
		body = `{"code":0,"data":{"list":[{"file_name":"LR-Fixture C"}]}}`
	default:
		return nil, fmt.Errorf("unexpected replay target")
	}
	return &fetch.Response{Status: 200, Body: []byte(body)}, nil
}

func TestDesktopContractReplay(t *testing.T) {
	var data struct {
		Query, ExcludedLink         string
		LibraryBefore, Round, Mixed []string
	}
	buf, err := os.ReadFile("../../testdata/desktop-contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(buf, &data); err != nil || data.Query != term {
		t.Fatal(err, data)
	}
	f := setup(t)
	ctx := t.Context()
	if count(t, f.pool, "select count(*) from resources") != len(data.LibraryBefore) {
		t.Fatal("bad baseline")
	}
	f.latency.Store(1)
	f.rt.Engines[1] = &fakeEngine{id: "Y", err: context.DeadlineExceeded, delay: 50 * time.Millisecond}
	checker := linkcheck.Checker{Fetch: shareReplay{}}
	var times []int64
	var within int
	for i := 0; i < 10; i++ {
		start := time.Now()
		id := f.submit(t, fmt.Sprintf("contract-%d", i))
		runPending(t, f.rt, jobs.LaneInteractive)
		f.check(t, id, strings.Join(data.Round, ""))
		page := f.send("GET", "/search?scope=online&task="+id, "", "a", true)
		if strings.Contains(page.Body.String(), data.ExcludedLink) || !strings.Contains(page.Body.String(), term+" C") {
			t.Fatal("visibility")
		}
		var ok, bad int
		for _, key := range data.Round {
			var uri string
			if err := f.pool.QueryRow(ctx, `select l.canonical_url from search_evidence e join resource_links l on l.id=e.link_id join resources r on r.id=l.resource_id where e.task_id=$1 and r.title=$2`, id, term+" "+key).Scan(&uri); err != nil {
				t.Fatal(err)
			}
			switch r := checker.Check(ctx, uri, ""); r.State {
			case linkcheck.OK:
				ok++
				times = append(times, time.Since(start).Microseconds())
				if time.Since(start) <= 3*time.Second {
					within++
				}
			case linkcheck.Bad:
				bad++
			default:
				t.Fatal(r)
			}
		}
		if ok != 1 || bad != 1 {
			t.Fatal("wrong availability", ok, bad)
		}
		mixed := f.send("GET", "/search?mix=1&task="+id, "", "a", false)
		if mixed.Code != 200 || strings.Count(mixed.Body.String(), `class="res-card"`) != len(data.Mixed) {
			t.Fatal(mixed.Code)
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	t.Logf("related and verified replay: <=3s %d/10, p50/p95_us=%d/%d, empty=0, source X requests=%d", within, times[4], times[9], f.calls.Load())
}

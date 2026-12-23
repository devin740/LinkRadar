//go:build radartest

package agent

import (
	"context"
	"encoding/json"
	"github.com/devin740/LinkRadar/desktop/internal/testfeed"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/worker"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"
)

type fixture struct{ id, base string }

func (e fixture) ID() string   { return e.id }
func (e fixture) Name() string { return "Fixture " + e.id }
func (e fixture) Home() string { return e.base }
func (e fixture) Search(ctx context.Context, c *netsearch.Client, q string) ([]netsearch.Hit, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", e.base, nil)
	if err != nil {
		return nil, err
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var h []netsearch.Hit
	err = json.NewDecoder(r.Body).Decode(&h)
	return h, err
}
func init() {
	configureTest = func(ctx context.Context, rt *worker.Runtime) error {
		closeServer, err := testfeed.Install(ctx, rt)
		if err != nil {
			return err
		}
		context.AfterFunc(ctx, closeServer)
		// Test-only opt-in for the isolated loopback X/Y engines.
		if _, err := rt.Pool.Exec(ctx, `UPDATE sources SET config=config||'{"external_search":true}'::jsonb WHERE id='netsearch';
 UPDATE settings SET value=value||'{"online_search_enabled":true}'::jsonb WHERE key='app'`); err != nil {
			return err
		}
		// Deterministic, offline directory pages for the native ranking tabs.
		if _, err := rt.Pool.Exec(ctx, `
        INSERT INTO repos(id,full_name,description,topics,language,stars,forks,search_tsv,first_seen_at,pushed_at,gh_created_at)
        SELECT 764000+i, 'Fixture/Project-'||i, 'Project '||i, ARRAY['ui'], 'Go',100-i,
            CASE WHEN i=2 THEN 100 ELSE i END, array_to_tsvector(ARRAY['fixture','project',i::text,'project-'||i]),
            now()- CASE WHEN i=4 THEN 0 ELSE i END * interval '1 day',
            now()- CASE WHEN i=5 THEN 0 ELSE i END * interval '1 day',
            now()- CASE WHEN i=6 THEN 0 ELSE i END * interval '1 day'
        FROM generate_series(1,32)i ON CONFLICT DO NOTHING;
        INSERT INTO repo_star_history(repo_id,day,stars) VALUES
            (764003,current_date-7,61),(764003,current_date,97) ON CONFLICT DO NOTHING;`); err != nil {
			return err
		}
		rt.Engines = []netsearch.Engine{}
		for _, id := range []string{"X", "Y"} {
			var count atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var out []netsearch.Hit
				letters := ""
				switch count.Add(1) {
				case 1:
					letters = "BC"
					if id == "Y" {
						letters = "CD"
						time.Sleep(time.Second)
					}
				case 2:
					if id == "X" {
						letters = "E"
					}
				}
				for _, ch := range letters {
					out = append(out, netsearch.Hit{Key: string(ch), Title: "LR-Fixture " + string(ch), Links: []ingest.CandidateLink{{URI: "https://pan.quark.cn/s/fixture0000" + string(ch)}}})
				}
				json.NewEncoder(w).Encode(out)
			}))
			context.AfterFunc(ctx, server.Close)
			rt.Engines = append(rt.Engines, fixture{id, server.URL})
			if _, e := rt.Pool.Exec(ctx, "INSERT INTO sources(id,kind,name,enabled) VALUES($1,'search',$2,true) ON CONFLICT DO NOTHING", netsearch.SourceID(id), "Fixture "+id); e != nil {
				return e
			}
		}
		return nil
	}
}

// Package testfeed is used exclusively by integration tests and the hidden
// radartest build. Only the two loopback feeds are enabled for discovery.
package testfeed

import (
	"context"
	"fmt"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/worker"
	"net/http"
	"net/http/httptest"
	"time"
)

func Install(ctx context.Context, rt *worker.Runtime) (func(), error) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprintln(w, "User-agent: *\nAllow: /")
		case "/feed":
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
			}
			w.Header().Set("Content-Type", "application/rss+xml")
			fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>LinkRadar Test</title>
    <item><title>Open Climate Atlas 2026</title><guid>lr-atlas</guid><link>https://pan.quark.cn/s/abcdef132456</link></item>
    <item><title>城市公共交通数据集</title><guid>lr-city</guid><link>https://pan.quark.cn/s/abcded132457</link></item>
    </channel></rss>`)
		default:
			http.Error(w, "test error", 403)
		}
	}))
	closeServer := func() { server.CloseClientConnections(); server.Close() }
	rt.Fetch = fetch.New(rt.Pool, 8<<20, "LinkRadar loopback test", true)
	rt.Probe = func(context.Context) string { return "online" }
	rt.Cfg.WorkersCheck = 0
	if _, e := rt.Pool.Exec(ctx, "UPDATE sources SET enabled=false"); e != nil {
		closeServer()
		return nil, e
	}
	for _, path := range []string{"feed", "blocked"} {
		if _, e := rt.Pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,base_url,config,request_interval_ms,capabilities)
     VALUES($1,'rss',$2,true,$3,jsonb_build_object('feed_url',$4::text),100,ARRAY['rss','latest'])
     ON CONFLICT(id) DO UPDATE SET enabled=true,base_url=excluded.base_url,config=excluded.config,next_run_at=now()`,
			"test-"+path, "RSS · "+path, server.URL, server.URL+"/"+path); e != nil {
			closeServer()
			return nil, e
		}
	}
	return closeServer, nil
}

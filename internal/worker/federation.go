package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/devin740/LinkRadar/internal/federation"
	"github.com/devin740/LinkRadar/internal/sources"
)

type fedCursor struct {
	After string `json:"after"`
}

func (rt *Runtime) fedClient(src sources.Source) (*federation.Client, error) {
	var cfg federation.Config
	_ = json.Unmarshal(src.Config, &cfg)
	c, err := federation.NewClient(cfg)
	if err == nil {
		c.HTTP.Transport = &http.Transport{Proxy: rt.Fetch.ProxyFunc()}
	}
	return c, err
}

// pushAdapter shares resources this instance collected itself with the hub. It produces no
// candidates; its cursor is the last resource the hub accepted.
type pushAdapter struct{ rt *Runtime }

func (a *pushAdapter) Capabilities() []string { return []string{"incremental"} }

func (a *pushAdapter) Discover(ctx context.Context, env *sources.Env, mode string, raw json.RawMessage) (*sources.Result, error) {
	cl, err := a.rt.fedClient(env.Source)
	if err != nil {
		return nil, err
	}
	var cur fedCursor
	_ = json.Unmarshal(raw, &cur)
	res := &sources.Result{}
	pushed := 0
	for round := 0; round < 20 && ctx.Err() == nil; round++ {
		b, err := federation.Export(ctx, a.rt.Pool, cur.After, 200, true)
		if err != nil {
			return res, err
		}
		if len(b.Items) > 0 {
			n, err := cl.Push(ctx, b.Items)
			if err != nil {
				res.Partial = pushed > 0
				res.Notes = append(res.Notes, fmt.Sprintf("已共享 %d 条", pushed))
				return res, err
			}
			pushed += n
		}
		cur.After = b.Cursor
		res.Cursor, _ = json.Marshal(cur)
		if !b.More {
			break
		}
	}
	res.Stats.Candidates = pushed
	res.Notes = append(res.Notes, fmt.Sprintf("已共享 %d 条到中心服务器", pushed))
	if pushed == 0 {
		res.ZeroReason = sources.ZeroNoUpdates
	}
	return res, nil
}

// pullAdapter syncs the hub's library into this instance through the normal pipeline.
type pullAdapter struct{ rt *Runtime }

func (a *pullAdapter) Capabilities() []string { return []string{"incremental"} }

func (a *pullAdapter) Discover(ctx context.Context, env *sources.Env, mode string, raw json.RawMessage) (*sources.Result, error) {
	cl, err := a.rt.fedClient(env.Source)
	if err != nil {
		return nil, err
	}
	var cur fedCursor
	_ = json.Unmarshal(raw, &cur)
	res := &sources.Result{}
	for round := 0; round < 10 && ctx.Err() == nil; round++ {
		b, err := cl.Pull(ctx, cur.After, federation.MaxBatch)
		if err != nil {
			res.Partial = len(res.Candidates) > 0
			return res, err
		}
		for _, c := range b.Items {
			if c, ok := federation.Sanitize(c, env.Source.ID, "hub:"); ok {
				res.Candidates = append(res.Candidates, c)
			}
		}
		if b.Cursor != "" {
			cur.After = b.Cursor
		}
		res.Cursor, _ = json.Marshal(cur)
		if !b.More {
			break
		}
	}
	res.Stats.Candidates = len(res.Candidates)
	if len(res.Candidates) == 0 {
		res.ZeroReason = sources.ZeroNoUpdates
	}
	return res, nil
}

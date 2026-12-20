package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/federation"
)

type fedPeer struct {
	ID                   int64
	Name, Hint, SourceID string
	CanPush, CanPull     bool
	Enabled              bool
	Pushed, Pulled       int64
	LastPush, LastPull   *time.Time
	Created              time.Time
}

// peerFromRequest authenticates an instance token. Only a hub (setting enabled) answers.
func (s *Server) peerFromRequest(w http.ResponseWriter, r *http.Request) (*fedPeer, bool) {
	if !s.st(r.Context()).HubEnabled {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "this instance does not accept federation requests"})
		return nil, false
	}
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(tok) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing token"})
		return nil, false
	}
	var p fedPeer
	err := s.Pool.QueryRow(r.Context(), `SELECT id, name, source_id, can_push, can_pull FROM federation_peers WHERE token_hash=$1 AND enabled`,
		federation.HashToken(tok)).Scan(&p.ID, &p.Name, &p.SourceID, &p.CanPush, &p.CanPull)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		return nil, false
	}
	if !s.allow(r.Context(), "fed:"+strconv.FormatInt(p.ID, 10), 120, time.Minute) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate limited"})
		return nil, false
	}
	return &p, true
}

// fedPush receives a batch from a participant and stages it for ingest under the peer's source.
func (s *Server) fedPush(w http.ResponseWriter, r *http.Request) {
	p, ok := s.peerFromRequest(w, r)
	if !ok {
		return
	}
	if !p.CanPush {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "token may not push"})
		return
	}
	var b federation.Batch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&b); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if len(b.Items) > federation.MaxBatch {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("at most %d items per batch", federation.MaxBatch)})
		return
	}
	prefix := fmt.Sprintf("p%d:", p.ID)
	accepted := 0
	err := pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		for _, c := range b.Items {
			c, ok := federation.Sanitize(c, p.SourceID, prefix)
			if !ok {
				continue
			}
			payload, _ := json.Marshal(c)
			if _, err := tx.Exec(r.Context(), `INSERT INTO staged_items (source_id, item_key, payload) VALUES ($1,$2,$3)`, p.SourceID, c.ItemKey, payload); err != nil {
				return err
			}
			accepted++
		}
		_, err := tx.Exec(r.Context(), `UPDATE federation_peers SET pushed_items = pushed_items + $2, last_push_at = now() WHERE id=$1`, p.ID, accepted)
		return err
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not store batch"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"accepted": accepted, "received": len(b.Items)})
}

// fedExport serves this hub's library to participants allowed to sync.
func (s *Server) fedExport(w http.ResponseWriter, r *http.Request) {
	p, ok := s.peerFromRequest(w, r)
	if !ok {
		return
	}
	if !p.CanPull {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "token may not sync"})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	b, err := federation.Export(r.Context(), s.Pool, r.URL.Query().Get("cursor"), limit, false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "export failed"})
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `UPDATE federation_peers SET pulled_items = pulled_items + $2, last_pull_at = now() WHERE id=$1`, p.ID, len(b.Items))
	writeJSON(w, http.StatusOK, b)
}

// ---------------- admin page ----------------

type fedSide struct {
	Enabled    bool
	HubURL     string
	HasToken   bool
	Interval   int
	Status     string
	LastRun    *time.Time
	LastOK     *time.Time
	LastError  string
	Staged24h  int
	Created24h int
}

func (s *Server) fedSide(ctx context.Context, id string) fedSide {
	var f fedSide
	var cfg []byte
	_ = s.Pool.QueryRow(ctx, `SELECT enabled, config, interval_seconds/60, status, last_run_at, last_success_at, last_error FROM sources WHERE id=$1`, id).
		Scan(&f.Enabled, &cfg, &f.Interval, &f.Status, &f.LastRun, &f.LastOK, &f.LastError)
	var c federation.Config
	_ = json.Unmarshal(cfg, &c)
	f.HubURL, f.HasToken = c.HubURL, c.Token != ""
	_ = s.Pool.QueryRow(ctx, `SELECT coalesce(sum((stats->>'candidates')::int),0), coalesce(sum((stats->>'created')::int),0)
		FROM crawl_runs WHERE source_id=$1 AND started_at > now() - interval '24 hours'`, id).Scan(&f.Staged24h, &f.Created24h)
	return f
}

func (s *Server) adminFederation(w http.ResponseWriter, r *http.Request) {
	s.renderFederation(w, r, "")
}

// renderFederation shows the page; newToken is shown once right after it is created (never
// put in a URL, never stored in clear).
func (s *Server) renderFederation(w http.ResponseWriter, r *http.Request, newToken string) {
	ctx := r.Context()
	var peers []fedPeer
	rows, err := s.Pool.Query(ctx, `SELECT id, name, token_hint, source_id, can_push, can_pull, enabled, pushed_items, pulled_items, last_push_at, last_pull_at, created_at
		FROM federation_peers ORDER BY enabled DESC, id`)
	if err == nil {
		for rows.Next() {
			var p fedPeer
			if rows.Scan(&p.ID, &p.Name, &p.Hint, &p.SourceID, &p.CanPush, &p.CanPull, &p.Enabled, &p.Pushed, &p.Pulled, &p.LastPush, &p.LastPull, &p.Created) == nil {
				peers = append(peers, p)
			}
		}
		rows.Close()
	}
	s.render(w, r, "admin_federation", "数据共享", map[string]any{
		"Push": s.fedSide(ctx, "fed-push"), "Pull": s.fedSide(ctx, "fed-pull"),
		"Hub": s.st(ctx).HubEnabled, "Peers": peers, "NewToken": newToken,
	})
}

func (s *Server) adminFederationUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	on := func(k string) bool { return r.FormValue(k) == "on" }
	msg := "已保存"
	var err error
	switch r.FormValue("section") {
	case "participant":
		hub := strings.TrimRight(strings.TrimSpace(r.FormValue("hub_url")), "/")
		token := strings.TrimSpace(r.FormValue("token"))
		interval := max(5, min(1440, atoiDefault(r.FormValue("interval"), 15)))
		for _, id := range []string{"fed-push", "fed-pull"} {
			var cur []byte
			if e := s.Pool.QueryRow(ctx, `SELECT config FROM sources WHERE id=$1`, id).Scan(&cur); e != nil {
				err = e
				break
			}
			var c federation.Config
			_ = json.Unmarshal(cur, &c)
			c.HubURL = hub
			if token != "" {
				c.Token = token
			}
			if r.FormValue("clear_token") == "on" {
				c.Token = ""
			}
			enabled := on(map[string]string{"fed-push": "share", "fed-pull": "pull"}[id])
			if enabled {
				if _, e := federation.NewClient(c); e != nil {
					err = e
					break
				}
			}
			b, _ := json.Marshal(c)
			if _, e := s.Pool.Exec(ctx, `UPDATE sources SET config=$2, enabled=$3, interval_seconds=$4, next_run_at=LEAST(next_run_at, now() + interval '1 minute'), updated_at=now() WHERE id=$1`,
				id, b, enabled, interval*60); e != nil {
				err = e
				break
			}
		}
	case "hub":
		st := s.Settings.Get(ctx)
		st.HubEnabled = on("hub_enabled")
		_, err = s.Settings.Save(ctx, st)
	case "new_peer":
		name := strings.TrimSpace(r.FormValue("name"))
		if name == "" || len([]rune(name)) > 60 {
			err = errors.New("请填写 1-60 个字符的实例名称")
			break
		}
		token, hash := federation.NewToken()
		err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO federation_peers (name, token_hash, token_hint, can_push, can_pull, source_id)
				VALUES ($1,$2,$3,$4,$5,'') RETURNING id`, name, hash, token[len(token)-4:], on("can_push"), on("can_pull")).Scan(&id); err != nil {
				return err
			}
			src := fmt.Sprintf("peer-%d", id)
			if _, err := tx.Exec(ctx, `INSERT INTO sources (id, kind, name, enabled) VALUES ($1,$2,$3,false) ON CONFLICT (id) DO NOTHING`,
				src, federation.KindPeer, "共享实例 · "+name); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE federation_peers SET source_id=$2 WHERE id=$1`, id, src)
			return err
		})
		if err == nil {
			w.Header().Set("Cache-Control", "no-store")
			s.renderFederation(w, r, token)
			return
		}
	case "peer_toggle":
		_, err = s.Pool.Exec(ctx, `UPDATE federation_peers SET enabled = NOT enabled WHERE id=$1`, atoiDefault(r.FormValue("id"), 0))
	default:
		err = errors.New("未知的设置分组")
	}
	if err != nil {
		rejectFlash(w, r, "/admin/federation#"+r.FormValue("section"), "保存失败："+err.Error())
		return
	}
	redirectFlash(w, r, "/admin/federation#"+r.FormValue("section"), msg)
}

// Package clientapi adapts shared application services to authenticated HTTP over IPC or HTTPS.
package clientapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/settings"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

var Read = []string{"catalog:read", "search:execute", "search:read"}
var Manage = append(slices.Clone(Read), "operations:read", "collection:manage", "sources:manage", "jobs:manage", "backup:create", "saved:manage", "preferences:manage", "devices:manage", "resources:manage", "workspace:manage")

// Workbench is provided by the shared LinkRadar controllers. The authenticated
// device, never a browser session, determines access to each operation.
type Workbench func(context.Context, wire.Command, bool, bool, string, string) (wire.Page, int)

type API struct {
	store         catalogCache
	counts        countCache
	LocalAccess   func(string, string, []wire.Field) (wire.Page, error)
	Workbench     Workbench
	statsOnce     sync.Once
	stats         *metrics.Collector
	WakeScheduler func()
	LocalStorage  func(context.Context, string) (wire.Page, error)
	Pool          *pgxpool.Pool
	Settings      *settings.Store
	// Empty for a remote server. The IPC launch secret and generation never reach JavaScript.
	LocalID, Secret, Generation string
	mu                          sync.Mutex
	views                       map[string]view
}
type view struct {
	owner, q, scope, language, preference string
	until                                 time.Time
}
type principal struct {
	id          string
	permissions []string
}

func digest(s string) []byte { v := sha256.Sum256([]byte(s)); return v[:] }
func Issue(ctx context.Context, p *pgxpool.Pool, manage bool) (string, error) {
	code := rand.Text()
	perms := Read
	if manage {
		perms = Manage
	}
	_, e := p.Exec(ctx, "INSERT INTO client_pairings(digest,permissions) VALUES($1,$2)", digest(code), perms)
	return code, e
}
func (a *API) exchange(ctx context.Context, code string) (wire.Exchange, error) {
	out := wire.Exchange{Token: rand.Text()}
	e := a.Pool.QueryRow(ctx, `WITH picked AS (DELETE FROM client_pairings WHERE digest=$1 AND expires_at>now() RETURNING permissions)
 INSERT INTO client_devices(name,token_digest,permissions) SELECT 'LinkRadar Desktop',$2,permissions FROM picked RETURNING (SELECT id::text FROM client_instance)`, digest(code), digest(out.Token)).Scan(&out.Instance)
	return out, e
}
func (a *API) authorize(r *http.Request) (principal, error) {
	var p principal
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return p, errors.New("unauthorized")
	}
	if a.LocalID != "" {
		if subtle.ConstantTimeCompare([]byte(token), []byte(a.Secret)) != 1 || r.Header.Get("X-LinkRadar-Generation") != a.Generation {
			return p, errors.New("handshake")
		}
		return principal{a.LocalID, Manage}, nil
	}
	e := a.Pool.QueryRow(r.Context(), "SELECT id::text,permissions FROM client_devices WHERE token_digest=$1 AND revoked_at IS NULL", digest(token)).Scan(&p.id, &p.permissions)
	return p, e
}
func (a *API) session(ctx context.Context, p principal) (wire.Session, error) {
	out := wire.Session{Protocol: 1, SiteIcons: a.Workbench != nil, Workbench: a.Workbench != nil, Version: wire.Version, Permissions: p.permissions, Local: a.LocalID != "", Generation: a.Generation}
	e := a.Pool.QueryRow(ctx, `SELECT id::text,coalesce((SELECT xmin::text FROM settings WHERE key='app'),'0') FROM client_instance`).Scan(&out.Instance, &out.Revision)
	if e != nil {
		return out, e
	}
	st := a.Settings.Get(ctx)
	out.Paused = st.CollectionPaused
	out.IndependentSources = true
	out.OnlineSearch = st.OnlineSearchEnabled
	out.HybridDefault = st.OnlineSearchEnabled && st.HybridDefault
	out.IndexedSearch = true
	out.SearchMix = true
	out.Store = true
	out.Poll = true
	out.DefaultLanguage = st.ResourceLanguage
	if st.ShowHotSearches && slices.Contains(p.permissions, "search:read") {
		rows, err := a.Pool.Query(ctx, "SELECT keyword FROM recent_hot ORDER BY uses DESC,last_seen DESC LIMIT 10")
		if err != nil {
			return out, err
		}
		out.Hot, e = pgx.CollectRows(rows, pgx.RowTo[string])
	}
	return out, e
}

// InvalidField reports a user-correctable validation failure to the client.
func InvalidField(message string) error { return problem{http.StatusUnprocessableEntity, message} }

type problem struct {
	status int
	msg    string
}

func (p problem) Error() string { return p.msg }
func send(w http.ResponseWriter, code int, v any, e error) {
	if e != nil {
		code = 503
		msg := "服务暂时不可用"
		var p problem
		if errors.As(e, &p) {
			code = p.status
			msg = p.msg
		} else if errors.Is(e, pgx.ErrNoRows) {
			code = 404
			msg = "记录不存在或不可访问"
		}
		v = map[string]string{"error": msg}
	}
	if code == 429 {
		w.Header().Set("Retry-After", "60")
	}
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	path := strings.TrimPrefix(r.URL.Path, wire.Prefix+"/")
	ctx := r.Context()
	var c wire.Command
	if r.Method != "GET" {
		limit := int64(32768)
		if path == "workspace/apply" {
			limit = 256 << 10
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
		d.DisallowUnknownFields()
		if d.Decode(&c) != nil {
			send(w, 400, nil, nil)
			return
		}
	}
	if a.LocalID == "" && path == "capabilities" && r.Method == "GET" && r.Header.Get("Authorization") == "" {
		var id string
		e := a.Pool.QueryRow(ctx, "SELECT id::text FROM client_instance").Scan(&id)
		send(w, 200, wire.Session{Protocol: 1, Instance: id}, e)
		return
	}
	if a.LocalID == "" && path == "pair" && r.Method == "POST" {
		v, e := a.exchange(ctx, c.Request)
		if e != nil {
			send(w, 401, nil, nil)
			return
		}
		send(w, 200, v, nil)
		return
	}
	p, e := a.authorize(r)
	if e != nil {
		send(w, 401, nil, nil)
		return
	}
	if path == "capabilities" && r.Method == "GET" {
		v, e := a.session(ctx, p)
		send(w, 200, v, e)
		return
	}
	if path == "local-access" {
		if a.LocalID == "" || a.LocalAccess == nil || r.Method != "POST" {
			send(w, 403, nil, nil)
			return
		}
		v, err := a.LocalAccess(c.Name, c.Through, c.Fields)
		send(w, 200, v, err)
		return
	}
	if strings.HasPrefix(path, "downloads/") {
		for _, scope := range Manage {
			if !slices.Contains(p.permissions, scope) {
				send(w, 403, nil, nil)
				return
			}
		}
		kind, name, _ := strings.Cut(strings.TrimPrefix(path, "downloads/"), "/")
		a.download(w, r, kind, name)
		return
	}
	if path == "workspace/read" || path == "workspace/apply" {
		if r.Method != "POST" || a.Workbench == nil {
			send(w, 404, nil, pgx.ErrNoRows)
			return
		}
		apply := path == "workspace/apply"
		full := true
		for _, scope := range Manage {
			if !slices.Contains(p.permissions, scope) {
				full = false
				break
			}
		}
		if !slices.Contains(p.permissions, "catalog:read") || apply && !full {
			send(w, 403, nil, nil)
			return
		}
		page, code := a.Workbench(ctx, c, apply, full, p.id, r.Host)
		if code != 200 {
			send(w, code, nil, problem{code, page.Message})
			return
		}
		if apply {
			a.counts.clear()
		}
		if apply && a.WakeScheduler != nil {
			a.WakeScheduler()
		}
		send(w, 200, page, nil)
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) > 1 {
		c.ID = parts[1]
	}
	perm := "catalog:read"
	switch parts[0] {
	case "searches":
		perm = "search:read"
		if r.Method == "POST" {
			perm = "search:execute"
		}
	case "activity", "origins":
		perm = "operations:read"
	case "jobs", "sources":
		perm = "operations:read"
		if r.Method != "GET" || (parts[0] == "sources" && len(parts) == 3 && parts[2] == "settings") {
			perm = parts[0] + ":manage"
		}
	case "library", "pending":
		perm = "resources:manage"
	case "preferences", "devices":
		perm = parts[0] + ":manage"
		if parts[0] == "devices" && a.LocalID != "" {
			send(w, 403, nil, nil)
			return
		}
	case "links":
		perm = "jobs:manage"
	case "saved":
		perm = "saved:manage"
	case "collection":
		perm = "collection:manage"
	case "backups", "storage":
		perm = "backup:create"
	}
	if !slices.Contains(p.permissions, perm) {
		send(w, 403, nil, nil)
		return
	}
	var v wire.Page
	code := 200
	switch {
	case parts[0] == "library":
		v, e = a.library(ctx, p, parts, r.Method, c)
		if e == nil && r.Method != http.MethodGet {
			a.counts.clear()
		}
	case parts[0] == "storage":
		if a.LocalID == "" || a.LocalStorage == nil {
			send(w, 403, nil, nil)
			return
		}
		if path == "storage" && r.Method == "GET" {
			v, e = a.LocalStorage(ctx, "")
		} else if path == "storage/rehearse" && r.Method == "POST" && c.Name != "" {
			v, e = a.LocalStorage(ctx, c.Name)
			if e != nil {
				e = problem{409, "备份演练失败，请核对归档摘要、可用空间和任务状态"}
			}
		} else {
			e = pgx.ErrNoRows
		}
	case parts[0] == "devices":
		v, e = a.devices(ctx, p, path, r.Method, c)
	case parts[0] == "preferences":
		v, e = a.preferences(ctx, path, r.Method, c)
	case r.Method == "POST" && path == "searches":
		v, e = a.submit(ctx, p, c)
		if v.Scope == "online" || v.Scope == "hybrid" {
			code = 202
		}
	case r.Method == "POST" && len(parts) == 3 && parts[0] == "searches" && parts[2] == "cancel":
		e = a.cancel(ctx, p, c.ID)
	case r.Method == "GET":
		v, e = a.read(r, p, parts)
	case r.Method == "POST" && len(parts) == 2 && parts[0] == "saved":
		c.ID = "" // body carries subscription ID for actions under /saved/{id}/{action}
		if parts[1] != "create" {
			e = pgx.ErrNoRows
		} else {
			e = a.save(ctx, p, c, "create")
		}
	case r.Method == "POST" && len(parts) == 3 && parts[0] == "saved":
		e = a.save(ctx, p, c, parts[2])
	case r.Method == "PUT" || r.Method == "POST":
		v, e = a.manage(ctx, parts, c, r.Method)
		if e == nil {
			a.counts.clear()
		}
		if e == nil && a.WakeScheduler != nil && (parts[0] == "collection" || parts[0] == "sources") {
			a.WakeScheduler()
		}
	default:
		e = pgx.ErrNoRows
	}
	send(w, code, v, e)
}
func validID(id string) bool { _, e := uuid.Parse(id); return e == nil }

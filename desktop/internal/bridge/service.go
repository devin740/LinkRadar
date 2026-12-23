// Package bridge is the complete WebView capability surface. Routes and HTTP verbs stay in Go.
package bridge

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/client"
	"github.com/devin740/LinkRadar/desktop/internal/update"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/google/uuid"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Service struct {
	Updates         *update.Manager
	Startup         func() (bool, error)
	SetStartup      func(bool) error
	PickDestination func(string) (string, error)
	mu              sync.Mutex
	current         *client.Client
	epoch           string
	active          context.Context
	cancel          context.CancelFunc
	Background      atomic.Bool
	CopyText        func(string) bool
	OpenURL         func(string) error
	Exit            func()
}

func (s *Service) disconnect() {
	if s.current != nil {
		s.cancel()
		s.current.Close()
		s.current = nil
	}
	s.Background.Store(false)
}
func (s *Service) Disconnect() { s.mu.Lock(); defer s.mu.Unlock(); s.disconnect() }
func (s *Service) connect(c *client.Client, v wire.Session, e error) (wire.Session, error) {
	if e != nil {
		if c != nil {
			c.Close()
		}
		return wire.Session{}, e
	}
	s.Background.Store(true)
	s.current = c
	s.epoch = uuid.NewString()
	s.active, s.cancel = context.WithCancel(context.Background())
	v.Generation = s.epoch
	return v, nil
}
func (s *Service) StartLocal(ctx context.Context, collect bool) (wire.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disconnect()
	return s.connect(client.Local(ctx, collect))
}
func (s *Service) InspectServer(ctx context.Context, address string) (wire.Session, error) {
	c, e := client.Remote(address)
	if e != nil {
		return wire.Session{}, e
	}
	defer c.Close()
	return c.Session(ctx)
}
func (s *Service) ConnectServer(ctx context.Context, address, expected, code string) (wire.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disconnect()
	c, e := client.Remote(address)
	if e != nil {
		return wire.Session{}, e
	}
	v, e := c.Pair(ctx, expected, code)
	return s.connect(c, v, e)
}
func (s *Service) borrow(ctx context.Context, epoch string) (*client.Client, context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || epoch != s.epoch {
		return nil, nil, nil, errors.New("连接已切换")
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.active, cancel)
	return s.current, ctx, func() { stop(); cancel() }, nil
}
func (s *Service) GetCapabilities(ctx context.Context, epoch string) (wire.Session, error) {
	c, ctx, release, e := s.borrow(ctx, epoch)
	if e != nil {
		return wire.Session{}, e
	}
	defer release()
	v, e := c.Session(ctx)
	v.Generation = epoch
	return v, e
}
func (s *Service) request(ctx context.Context, epoch, method, path string, body any) (wire.Page, error) {
	c, ctx, release, e := s.borrow(ctx, epoch)
	if e != nil {
		return wire.Page{}, e
	}
	defer release()
	return c.Page(ctx, method, path, body)
}

// LocalAccess keeps the session secret out of React state and remote transports.
func (s *Service) LocalAccess(ctx context.Context, epoch, action string, fields []wire.Field) (wire.Page, error) {
	c, ctx, release, e := s.borrow(ctx, epoch)
	if e != nil {
		return wire.Page{}, e
	}
	defer release()
	if !c.IsLocal() {
		return wire.Page{}, errors.New("仅本机可用")
	}
	cmd := wire.Command{Name: action}
	switch action {
	case "start":
		cmd.Through = rand.Text() + rand.Text()
	case "integrations", "probe":
		cmd.Fields = fields
	case "stop", "status", "dht-on", "dht-off", "dns-on", "dns-off":
	default:
		return wire.Page{}, errors.New("无效操作")
	}
	v, e := c.Page(ctx, "POST", "/local-access", cmd)
	if action == "start" {
		if e == nil {
			e = s.Copy(cmd.Through)
		}
		if e != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = c.Page(cleanup, "POST", "/local-access", wire.Command{Name: "stop"})
		}
	}
	return formResult(v, e)
}

// Form validation is expected user feedback, not a failed WebView transport.
func formResult(page wire.Page, err error) (wire.Page, error) {
	var problem *client.ResponseError
	if errors.As(err, &problem) && problem.Status == 422 {
		return wire.Page{Status: "invalid", Message: problem.Message}, nil
	}
	return page, err
}

func (s *Service) Workbench(ctx context.Context, epoch, route, locale string, apply bool, fields []wire.Field) (wire.Page, error) {
	endpoint := "/workspace/read"
	if apply {
		endpoint = "/workspace/apply"
	}
	return formResult(s.request(ctx, epoch, "POST", endpoint, wire.Command{Route: route, Locale: locale, Fields: fields}))
}

func (s *Service) SubmitSearch(ctx context.Context, epoch, requestID, q, scope string, targets wire.Filter) (wire.Page, error) {
	return s.request(ctx, epoch, "POST", "/searches", wire.Command{Request: requestID, Q: q, Scope: scope, Filter: targets})
}
func segment(id string) string {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return "_invalid"
	}
	return url.PathEscape(id)
}
func (s *Service) CancelSearch(ctx context.Context, epoch, id string) (wire.Page, error) {
	return s.request(ctx, epoch, "POST", "/searches/"+segment(id)+"/cancel", wire.Command{})
}
func (s *Service) List(ctx context.Context, epoch, section, id string, f wire.Filter) (wire.Page, error) {
	path := "/" + section
	switch section {
	case "apps", "pending", "storage", "catalog", "origins", "sources", "sites", "code", "jobs", "preferences", "devices", "overview", "activity":
	case "facets", "library":
		path += "/" + segment(id)
	case "saved":
		if id != "" {
			path += "/" + segment(id)
		}
	case "discovery":
		path = "/sources/" + segment(id) + "/settings"
	case "searchProgress":
		path = "/searches/" + segment(id)
	case "searchIndex":
		path = "/searches/" + segment(id) + "/index"
	case "searchFacets":
		path = "/searches/" + segment(id) + "/facets"
	case "searches":
		path += "/" + segment(id) + "/results"
	default:
		return wire.Page{}, errors.New("无效页面")
	}
	q := url.Values{"kind": {f.Kind}, "lane": {f.Lane}, "run_id": {f.RunID}, "engine": {f.Engine}, "sections_only": {fmt.Sprint(f.SectionsOnly)}, "topic": {f.Topic}, "genre": {f.Genre}, "region": {f.Region}, "year": {f.Year}, "fmt": {f.Format}, "language": {f.Language}, "prefer": {f.Prefer}, "origin": {f.Origin}, "days": {fmt.Sprint(f.Days)}, "per_page": {fmt.Sprint(f.PerPage)}, "version": {f.Version}, "category": {f.Category}, "tag": {f.Tag}, "sort": {f.Sort}, "check": {f.Check}, "provider": {f.Provider}, "page": {fmt.Sprint(f.Page)}}
	if section == "searches" || section == "searchIndex" || section == "catalog" {
		q.Set("presentation", "desktop")
	}
	return s.request(ctx, epoch, "GET", path+"?"+q.Encode(), nil)
}
func (s *Service) GetResource(ctx context.Context, epoch, id, searchID, version, engine string) (wire.Page, error) {
	q := url.Values{"engine": {engine}, "version": {version}, "search_id": {searchID}}
	return s.request(ctx, epoch, "GET", "/resources/"+segment(id)+"?"+q.Encode(), nil)
}
func (s *Service) Manage(ctx context.Context, epoch, action string, c wire.Command) (wire.Page, error) {
	verb, path := "POST", ""
	id := segment(c.ID)
	switch action {
	case "preference":
		verb, path = "PUT", "/preferences"
	case "rehearse":
		path = "/storage/rehearse"
	case "issue":
		path = "/devices/pair"
	case "revoke":
		path = "/devices/" + id + "/revoke"
	case "import":
		path = "/library/import"
	case "metadata":
		path = "/library/" + id + "/edit"
	case "publish", "reclassify":
		path = "/library/" + id + "/" + action
	case "incremental", "backfill", "reset":
		path = "/sources/" + id + "/" + action
	case "rss":
		path = "/sources/rss"
	case "crawler", "harvest":
		verb, path = "PUT", "/sources/"+id+"/settings"
	case "source":
		verb, path = "PUT", "/sources/"+id
	case "network":
		verb, path = "PUT", "/collection/network"
	case "collection":
		verb, path = "PUT", "/collection/state"
	case "check":
		path = "/links/" + id + "/check"
	case "cancelJob":
		path = "/jobs/" + id + "/cancel"
	case "retryStaged":
		path = "/jobs/staged/retry"
	case "retry":
		path = "/jobs/" + id + "/retry"
	case "backup":
		path = "/backups"
	case "create":
		path = "/saved/create"
	case "edit", "rename", "delete", "pause", "resume", "read":
		path = "/saved/" + id + "/" + action
	default:
		return wire.Page{}, errors.New("无效操作")
	}
	return s.request(ctx, epoch, verb, path, c)
}
func (s *Service) Quit() { s.Background.Store(false); s.Exit() }
func (s *Service) Copy(text string) error {
	if !s.CopyText(text) {
		return errors.New("剪贴板不可用")
	}
	return nil
}
func (s *Service) OpenLink(text string) error {
	u, e := url.Parse(text)
	if e != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("只允许打开 HTTP 或 HTTPS 链接")
	}
	return s.OpenURL(u.String())
}

func (s *Service) LoginEnabled() (bool, error) { return s.Startup() }
func (s *Service) SetLogin(on bool) error      { return s.SetStartup(on) }

// PauseLocal is used by the native menu and never changes a remote instance.
func PauseLocal(s *Service) error {
	s.mu.Lock()
	epoch := s.epoch
	s.mu.Unlock()
	ctx := context.Background()
	v, e := s.GetCapabilities(ctx, epoch)
	if e != nil {
		return e
	}
	if !v.Local {
		return errors.New("当前没有运行本机库")
	}
	_, e = s.Manage(ctx, epoch, "collection", wire.Command{Revision: v.Revision, Enabled: false})
	return e
}

func (s *Service) UpdateStatus(check bool) update.Status {
	if s.Updates == nil {
		return update.Status{Current: wire.Version, State: "disabled"}
	}
	if check {
		return s.Updates.Check()
	}
	return s.Updates.Status()
}
func (s *Service) RestartForUpdate() error {
	if s.Updates == nil {
		return errors.New("updater unavailable")
	}
	if err := s.Updates.Install(); err != nil {
		return err
	}
	s.Quit()
	return nil
}

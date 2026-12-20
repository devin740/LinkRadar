package agent

import (
	"errors"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/clientapi"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/web"
)

type localAccess struct {
	configFile  string
	config      services
	mu          sync.Mutex
	marker      string
	dht         bool
	controllers func() (*web.Server, error)
	server      *http.Server
}

func (a *localAccess) enabled() bool {
	info, err := os.Lstat(a.marker)
	if err != nil || !info.Mode().IsRegular() || info.Size() != 7 {
		return false
	}
	b, err := os.ReadFile(a.marker)
	return err == nil && string(b) == "enabled"
}

func (a *localAccess) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stop()
}
func (a *localAccess) stop() {
	if a.server != nil {
		a.server.Close()
		a.server = nil
	}
}
func (a *localAccess) control(name, token string, fields []wire.Field) (out wire.Page, err error) {
	if name == "probe" {
		s, e := parseServices(fields)
		if e != nil {
			return out, clientapi.InvalidField(e.Error())
		}
		out.Recent = s.probe()
		return out, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch name {
	case "start":
		if len(token) < 32 {
			return out, errors.New("缺少会话密钥")
		}
		s, e := a.controllers()
		if e != nil {
			return out, e
		}
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			return out, e
		}
		a.stop()
		addr := l.Addr().String()
		srv := &http.Server{Addr: addr, Handler: s.LocalReadOnly(addr, token), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16384}
		a.server = srv
		go func() {
			_ = srv.Serve(l)
			a.mu.Lock()
			if a.server == srv {
				a.server = nil
			}
			a.mu.Unlock()
		}()
	case "stop":
		a.stop()
	case "status":
	case "integrations":
		updated, e := parseServices(fields)
		if e != nil {
			return out, clientapi.InvalidField(e.Error())
		}
		if err := updated.save(a.configFile); err != nil {
			return out, err
		}
	case "dht-on":
		if !a.enabled() {
			f, e := os.OpenFile(a.marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if e != nil {
				return out, e
			}
			_, err = f.WriteString("enabled")
			if e = f.Close(); e != nil && err == nil {
				err = e
			}
			if err != nil {
				os.Remove(a.marker)
				return out, err
			}
		}
	case "dht-off":
		if e := os.Remove(a.marker); e != nil && !os.IsNotExist(e) {
			return out, e
		}
	default:
		return out, errors.New("无效操作")
	}
	out.Status = "stopped"
	if a.server != nil {
		out.Status = "running"
		out.Message = "http://" + a.server.Addr
	}
	out.Items = []wire.Item{{ID: "dht", Enabled: a.enabled(), Current: a.dht}}
	saved := readServices(a.configFile)
	out.References = saved.items()
	out.RestartRequired = saved != a.config
	return out, nil
}

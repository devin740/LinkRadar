package agent

import (
	"encoding/json"
	"errors"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// These are instance settings, never inherited from the parent, the web
// application, or the data returned by a source.
type services struct{ Browser, Bitmagnet, Searx, Engines, Hosts string }

func (s services) items() []wire.Item {
	return []wire.Item{{ID: "browser", Title: s.Browser}, {ID: "bitmagnet", Title: s.Bitmagnet}, {ID: "searx", Title: s.Searx}, {ID: "engines", Title: s.Engines}, {ID: "hosts", Title: s.Hosts}}
}
func parseServices(fields []wire.Field) (services, error) {
	var s services
	keys := map[string]*string{"browser": &s.Browser, "bitmagnet": &s.Bitmagnet, "searx": &s.Searx, "engines": &s.Engines, "hosts": &s.Hosts}
	for _, v := range fields {
		dest, ok := keys[v.Key]
		if !ok || len(v.Value) > 1024 {
			return services{}, errors.New("设置无效")
		}
		*dest = strings.TrimSpace(v.Value)
		delete(keys, v.Key)
	}
	if len(keys) != 0 || !s.valid() {
		return services{}, errors.New("请检查本机端口、服务地址及引擎白名单")
	}
	return s.normalized(), nil
}
func (s services) normalized() services {
	normalize := func(value string) string {
		parts := strings.Split(value, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return strings.Join(parts, ",")
	}
	s.Hosts = strings.ToLower(normalize(s.Hosts))
	s.Engines = normalize(s.Engines)
	return s
}
func (s services) valid() bool {
	for _, v := range s.items() {
		if len(v.Title) > 1024 {
			return false
		}
	}
	for _, pair := range [][2]string{{s.Browser, ""}, {s.Bitmagnet, "/graphql"}, {s.Searx, "/search"}} {
		if pair[0] == "" {
			continue
		}
		u, err := url.Parse(pair[0])
		if err != nil || u.User != nil || u.Hostname() == "" || strings.ContainsAny(pair[0], "?#%\\") || strings.TrimSuffix(u.Path, "/") != pair[1] {
			return false
		}
		if pair[1] == "/search" {
			if u.Scheme != "https" || u.Path != pair[1] {
				return false
			}
		} else if u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || !validPort(u.Port()) || pair[1] != "" && u.Path != pair[1] {
			return false
		}
	}
	if s.Searx == "" {
		return s.Engines == "" && s.Hosts == ""
	}
	for _, item := range strings.Split(s.Hosts, ",") {
		if !hostName.MatchString(strings.TrimSpace(item)) {
			return false
		}
	}
	for _, item := range strings.Split(s.Engines, ",") {
		if !engineName.MatchString(strings.TrimSpace(item)) {
			return false
		}
	}
	return true
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
var engineName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]*$`)

func validPort(p string) bool { n, e := strconv.Atoi(p); return e == nil && n >= 1024 && n <= 65535 }
func (s services) apply() error {
	for k, v := range map[string]string{"LR_BITMAGNET_URL": s.Bitmagnet, "LR_SEARXNG_URL": s.Searx, "LR_SEARXNG_ENGINES": s.Engines, "LR_SEARXNG_HOSTS": s.Hosts} {
		if v != "" {
			if err := os.Setenv(k, v); err != nil {
				return err
			}
		}
	}
	return nil
}
func readServices(file string) services {
	info, e := os.Lstat(file)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return services{}
	}
	data, e := os.ReadFile(file)
	var cfg services
	if e != nil || json.Unmarshal(data, &cfg) != nil || !cfg.valid() {
		return services{}
	}
	return cfg.normalized()
}
func (s services) save(path string) error {
	data, e := json.Marshal(s)
	if e != nil {
		return e
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), "services-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(data)
	if err := tmp.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp.Name(), path)
}

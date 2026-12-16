package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/jackc/pgx/v5/pgxpool"
)

type iconData struct {
	mime  string
	body  []byte
	until time.Time
}
type iconStore struct {
	mu      sync.Mutex
	data    map[string]iconData
	pending map[string]chan struct{}
	slots   chan struct{}
	client  *fetch.Fetcher
	bytes   int
}

func newIconStore(pool *pgxpool.Pool) *iconStore {
	return &iconStore{data: make(map[string]iconData), pending: make(map[string]chan struct{}), slots: make(chan struct{}, 12), client: fetch.New(pool, 256<<10, "LinkRadar/1.0", false)}
}

var loginName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$")

// Only accept a library row ID. Do not expose an arbitrary image proxy or
// place a visitor's search URL, IP or browser cookies in third-party requests.
func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
	defer cancel()
	st := s.st(ctx)
	var key, host string
	var urls []string
	kind := r.PathValue("kind")
	switch kind {
	case "repo":
		var owner string
		if err := s.Pool.QueryRow(ctx, `SELECT split_part(full_name,'/',1) FROM repos WHERE id=$1 AND NOT is_fork`, id).Scan(&owner); err == nil && loginName.MatchString(owner) {
			host = "avatars.githubusercontent.com"
			key = "gh:" + strings.ToLower(owner)
			urls = []string{"https://" + host + "/" + owner + "?size=96"}
		}
	case "site":
		var home, icon string
		if err := s.Pool.QueryRow(ctx, `SELECT url,icon_url FROM sites WHERE id=$1 AND status='ok' AND (NOT $2 OR category<>'adult')`, id, st.HideAdult).Scan(&home, &icon); err == nil {
			u, e := url.Parse(home)
			if e == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") {
				host = crawler.HostKey(u)
				key = "site:" + strconv.FormatInt(id, 10)
				fallback := u.Scheme + "://" + u.Host + "/favicon.ico"
				if v, e := url.Parse(icon); e == nil && icon != "" && v.User == nil && (v.Scheme == "http" || v.Scheme == "https") && crawler.HostKey(v) == host && icon != fallback {
					urls = append(urls, icon)
				}
				urls = append(urls, fallback)
			}
		}
	}
	if len(urls) == 0 {
		http.NotFound(w, r)
		return
	}
	a := s.icons
	entry := a.load(ctx, key, func() iconData {
		proxy, mode := st.ProxyURL, st.ProxyMode
		if proxy == "" {
			proxy = s.Cfg.FetchProxy
		}
		if mode == "" {
			mode = fetch.ProxyAll
		}
		if err := a.client.SetProxy(proxy, mode); err != nil {
			return iconData{}
		}
		iv := 40 * time.Millisecond
		for _, target := range urls {
			if kind == "site" {
				u, e := a.client.ValidateURL(target, []string{host})
				if e != nil {
					continue
				}
				iv, e = crawler.RobotsGate(s.Pool, a.client)(ctx, u, time.Second)
				if e != nil {
					continue
				}
			}
			resp, err := a.client.Do(ctx, target, fetch.Options{AllowedHosts: []string{host}, Timeout: 3500 * time.Millisecond, MaxWait: 2 * time.Second, RequestInterval: iv})
			if err != nil || resp.Status != 200 {
				continue
			}
			mime := http.DetectContentType(resp.Body)
			switch mime {
			case "image/png", "image/jpeg", "image/gif", "image/webp", "image/x-icon", "image/vnd.microsoft.icon":
				return iconData{mime: mime, body: resp.Body, until: time.Now().Add(24 * time.Hour)}
			}
		}
		return iconData{until: time.Now().Add(10 * time.Minute)}
	})
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if len(entry.body) == 0 {
		if !s.Cfg.PrivateMode {
			w.Header().Set("Cache-Control", "public, max-age=300")
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !s.Cfg.PrivateMode {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	w.Header().Set("Content-Type", entry.mime)
	w.Write(entry.body)
}

// Coalesce concurrent requests for the same organization, with bounds on
// outbound connections, cached bytes and negative entries.
func (a *iconStore) load(ctx context.Context, key string, load func() iconData) iconData {
	a.mu.Lock()
	if v, ok := a.data[key]; ok && v.until.After(time.Now()) {
		a.mu.Unlock()
		return v
	}
	if done, ok := a.pending[key]; ok {
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return iconData{}
		case <-done:
		}
		a.mu.Lock()
		v := a.data[key]
		a.mu.Unlock()
		return v
	}
	done := make(chan struct{})
	a.pending[key] = done
	a.mu.Unlock()
	var v iconData
	select {
	case a.slots <- struct{}{}:
		v = load()
		<-a.slots
	case <-ctx.Done():
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.pending, key)
	close(done)
	if ctx.Err() == nil {
		a.bytes -= len(a.data[key].body)
		delete(a.data, key)
		for k, old := range a.data {
			if a.bytes+len(v.body) <= 32<<20 && len(a.data) < 4096 {
				break
			}
			a.bytes -= len(old.body)
			delete(a.data, k)
		}
		a.data[key] = v
		a.bytes += len(v.body)
	}
	return v
}

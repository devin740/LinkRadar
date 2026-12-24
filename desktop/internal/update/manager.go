package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/clientapi/wire"
)

type Status struct {
	Current  string `json:"current"`
	Version  string `json:"version"`
	State    string `json:"state"`
	Received int64  `json:"received"`
	Size     int64  `json:"size"`
	Checked  int64  `json:"checked"`
}
type Manager struct {
	mu                  sync.Mutex
	status              Status
	ctx                 context.Context
	cancel              context.CancelFunc
	client              http.Client
	dir, target, origin string
	key                 ed25519.PublicKey
	ready               string
	artifact            Artifact
}

func New(dir string) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{ctx: ctx, cancel: cancel, dir: dir, target: runtime.GOOS + "-" + runtime.GOARCH, origin: Origin, key: Key(), status: Status{Current: wire.Version, State: "idle"}, client: http.Client{Timeout: 20 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (m *Manager) Stop() { m.cancel(); m.client.CloseIdleConnections() }
func (m *Manager) Run() {
	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-timer.C:
			m.Check()
			if m.Status().State == "failed" {
				timer.Reset(15 * time.Minute)
			} else {
				timer.Reset(6 * time.Hour)
			}
		}
	}
}
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}
func (m *Manager) Check() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		return m.status
	}
	switch m.status.State {
	case "checking", "downloading", "installing":
		return m.status
	}
	m.status.State = "checking"
	go func() {
		if err := m.fetch(); err != nil {
			m.mu.Lock()
			defer m.mu.Unlock()
			// A temporary outage must not discard a previously verified download.
			if m.ready != "" {
				m.status.State = "ready"
			} else if errors.Is(err, invalid) {
				m.status.State = "invalid"
			} else {
				m.status.State = "failed"
			}
		}
	}()
	return m.status
}
func (m *Manager) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.origin+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache")
	res, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, errors.New("update unavailable")
	}
	return res, nil
}
func (m *Manager) readFeed() (Feed, error) {
	ctx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
	defer cancel()
	res, err := m.get(ctx, "/latest.json")
	if err != nil {
		return Feed{}, err
	}
	defer res.Body.Close()
	const limit = 32 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return Feed{}, err
	}
	if len(data) > limit {
		return Feed{}, invalid
	}
	return verify(data, m.key)
}
func (m *Manager) fetch() error {
	f, err := m.readFeed()
	if err != nil {
		return err
	}
	a, ok := f.artifact(m.target)
	if !ok {
		return invalid
	}
	m.mu.Lock()
	if m.ready != "" && newer(m.status.Version, f.Version) {
		m.status.State = "ready"
		m.mu.Unlock()
		return nil
	}
	m.ready = ""
	m.status = Status{Current: wire.Version, State: "current", Checked: time.Now().Unix()}
	if !newer(f.Version, wire.Version) {
		m.mu.Unlock()
		return nil
	}
	m.status.State = "downloading"
	m.status.Version = f.Version
	m.status.Size = a.Size
	m.mu.Unlock()
	if m.dir == "" {
		return errors.New("no cache directory")
	}
	if err = os.MkdirAll(m.dir, 0700); err != nil {
		return err
	}
	name := Filename(f.Version, m.target)
	file := filepath.Join(m.dir, name)
	if actual, e := Describe(file); e != nil || a != actual {
		if err = m.download("/releases/"+f.Version+"/"+name, file, a); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.ready = file
	m.artifact = a
	m.status.State = "ready"
	m.status.Received = a.Size
	m.mu.Unlock()
	return nil
}
func (m *Manager) Write(p []byte) (int, error) {
	m.mu.Lock()
	m.status.Received += int64(len(p))
	m.mu.Unlock()
	return len(p), nil
}
func (m *Manager) download(path, file string, a Artifact) error {
	res, err := m.get(m.ctx, path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.ContentLength >= 0 && res.ContentLength != a.Size {
		return invalid
	}
	tmp, err := os.CreateTemp(m.dir, ".update-*.partial")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h, m), io.LimitReader(res.Body, a.Size+1))
	if err != nil {
		return err
	}
	if n != a.Size || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
		return invalid
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// Install accepts no input from the webview. Recheck exactly the artifact
// selected by the verified feed, including when resuming a cached download.
func (m *Manager) Install() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.State != "ready" || m.ready == "" {
		return invalid
	}
	if actual, e := Describe(m.ready); e != nil || actual != m.artifact {
		m.status.State = "invalid"
		m.ready = ""
		return invalid
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err = launch(exe, m.ready, m.artifact.SHA256); err != nil {
		return err
	}
	m.status.State = "installing"
	return nil
}

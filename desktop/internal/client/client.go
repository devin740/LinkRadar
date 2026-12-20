package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/google/uuid"
	"github.com/zalando/go-keyring"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const keyService = "net.linkradar.desktop"

type ResponseError struct {
	Status  int
	Message string
}

func (e *ResponseError) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Message) }

type Client struct {
	http                    *http.Client
	base, token, generation string
	pipe                    io.WriteCloser
	done                    chan error
}

func newClient(base string, t *http.Transport) *Client {
	return &Client{base: base + wire.Prefix, http: &http.Client{Transport: t, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *Client) Close() {
	c.http.CloseIdleConnections()
	if c.pipe != nil {
		c.pipe.Close()
		select {
		case <-c.done:
		case <-time.After(50 * time.Second):
		}
	}
}
func (c *Client) call(ctx context.Context, method, path string, body any, result any) error {
	var input io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		input = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, c.base+path, input)
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("X-LinkRadar-Generation", c.generation)
	httpClient := c.http
	if path == "/storage/rehearse" && c.pipe != nil {
		httpClient = &http.Client{Timeout: 9 * time.Minute, Transport: c.http.Transport, CheckRedirect: c.http.CheckRedirect}
	}
	r, e := httpClient.Do(req)
	if e != nil {
		return errors.New("实例失联，请检查连接和证书")
	}
	defer r.Body.Close()
	d := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if r.StatusCode/100 != 2 {
		var msg struct{ Error string }
		d.Decode(&msg)
		if msg.Error == "" {
			msg.Error = http.StatusText(r.StatusCode)
		}
		return &ResponseError{Status: r.StatusCode, Message: msg.Error}
	}
	if d.Decode(result) != nil {
		return errors.New("不兼容的实例，请升级服务端")
	}
	return nil
}
func (c *Client) IsLocal() bool { return c.pipe != nil }

func (c *Client) Session(ctx context.Context) (s wire.Session, e error) {
	e = c.call(ctx, "GET", "/capabilities", nil, &s)
	if e == nil && (s.Protocol != 1 || s.Instance == "" || s.Generation != c.generation || s.Local != (c.pipe != nil)) {
		e = errors.New("实例协议或启动代次不匹配")
	}
	return
}
func (c *Client) Page(ctx context.Context, method, path string, body any) (out wire.Page, e error) {
	e = c.call(ctx, method, path, body, &out)
	return
}
func Remote(addr string) (*Client, error) {
	u, e := url.Parse(strings.TrimSpace(addr))
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("请填写 HTTPS 实例地址")
	}
	return newClient(strings.TrimRight(u.String(), "/"), &http.Transport{}), nil
}
func (c *Client) Pair(ctx context.Context, expected, code string) (wire.Session, error) {
	var empty wire.Session
	s, e := c.Session(ctx)
	if e != nil {
		return empty, e
	}
	if s.Instance != expected {
		return empty, errors.New("服务器身份已改变")
	}
	key := expected + "@" + c.base
	if code == "" {
		c.token, e = keyring.Get(keyService, key)
		if e != nil {
			return empty, errors.New("请重新配对")
		}
	} else {
		var reply wire.Exchange
		if e = c.call(ctx, "POST", "/pair", wire.Command{Request: code}, &reply); e != nil {
			return empty, e
		}
		if reply.Instance != expected || reply.Token == "" {
			return empty, errors.New("配对身份不一致")
		}
		c.token = reply.Token
	}
	s, e = c.Session(ctx)
	if e != nil || s.Instance != expected {
		return empty, errors.New("设备未获授权，请重新配对")
	}
	if code != "" {
		if e = keyring.Set(keyService, key, c.token); e != nil {
			return empty, errors.New("无法保存设备凭据，请解锁系统密钥服务")
		}
	}
	return s, nil
}
func Local(ctx context.Context, collect bool) (*Client, wire.Session, error) {
	root, e := platform.Root()
	if e != nil {
		return nil, wire.Session{}, e
	}
	if e = os.MkdirAll(root, 0700); e != nil {
		return nil, wire.Session{}, e
	}
	file := filepath.Join(root, "local.id")
	b, e := os.ReadFile(file)
	if os.IsNotExist(e) {
		b = []byte(uuid.NewString())
		e = os.WriteFile(file, b, 0600)
	}
	if e != nil {
		return nil, wire.Session{}, e
	}
	p, e := platform.Instance(root, string(b))
	if e != nil {
		return nil, wire.Session{}, e
	}
	key := "cluster-" + p.ID
	dbKey, e := keyring.Get(keyService, key)
	if errors.Is(e, keyring.ErrNotFound) {
		if _, err := os.Stat(filepath.Join(p.Dir, "data")); !os.IsNotExist(err) {
			return nil, wire.Session{}, errors.New("无法取得原有数据库凭据，已停止启动")
		}
		dbKey = rand.Text() + rand.Text()
		e = keyring.Set(keyService, key, dbKey)
	}
	if e != nil {
		return nil, wire.Session{}, errors.New("请启用或解锁系统密钥服务")
	}
	exe, e := os.Executable()
	if e != nil {
		return nil, wire.Session{}, e
	}
	return launch(ctx, p, filepath.Dir(exe), dbKey, collect)
}
func launch(ctx context.Context, p platform.Paths, dir, dbKey string, collect bool) (*Client, wire.Session, error) {
	var empty wire.Session
	name := "linkradar-agent"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.Command(filepath.Join(dir, name))
	platform.Hide(cmd)
	pipe, e := cmd.StdinPipe()
	if e != nil {
		return nil, empty, e
	}
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	if e = cmd.Start(); e != nil {
		pipe.Close()
		return nil, empty, errors.New("找不到本机 Agent，请修复安装")
	}
	c := newClient("http://local", &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return p.Dial(ctx) }})
	c.token = rand.Text() + rand.Text()
	c.generation = uuid.NewString()
	c.pipe = pipe
	c.done = make(chan error, 1)
	go func() { c.done <- cmd.Wait() }()
	if e = json.NewEncoder(pipe).Encode(platform.Launch{ID: p.ID, Generation: c.generation, Secret: c.token, DatabaseKey: dbKey, Collect: collect}); e != nil {
		c.Close()
		return nil, empty, e
	}
	ready, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for {
		select {
		case <-ready.Done():
			c.Close()
			return nil, empty, errors.New("初始化超时，请检查本机库日志")
		case <-c.done:
			pipe.Close()
			c.http.CloseIdleConnections()
			msg := strings.TrimSpace(diagnostic.String())
			if len(msg) > 200 || msg == "" {
				msg = "本机服务意外退出，请检查实例日志"
			}
			return nil, empty, errors.New(msg)
		case <-time.After(200 * time.Millisecond):
			s, e := c.Session(ready)
			if e == nil && s.Instance == p.ID {
				return c, s, nil
			}
		}
	}
}

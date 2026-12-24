package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/clientapi/wire"
)

func TestVersions(t *testing.T) {
	for _, test := range []struct {
		v    string
		want bool
	}{{"1.10.0", true}, {"1.9.11", true}, {"2.0.0", true}, {"1.9.10", false}, {"0.99.99", false}, {"1.09.12", false}, {"1.10.0/../../app", false}, {"2.0.0-beta", false}} {
		if newer(test.v, "1.9.10") != test.want {
			t.Fatal(test.v)
		}
	}
	if len(Key()) != ed25519.PublicKeySize {
		t.Fatal("missing verification key")
	}
}
func TestUpdate(t *testing.T) {
	for _, kind := range []string{"current", "older", "valid", "intel", "tampered", "truncated", "redirect", "signature", "offline"} {
		t.Run(kind, func(t *testing.T) {
			key, priv, e := ed25519.GenerateKey(rand.Reader)
			if e != nil {
				t.Fatal(e)
			}
			pkg := []byte("test installer")
			hash := sha256.Sum256(pkg)
			f := Feed{Version: "200.12.4", Files: map[string]Artifact{}}
			if kind == "current" {
				f.Version = wire.Version
			}
			if kind == "older" {
				f.Version = "0.0.1"
			}
			for k := range formats {
				f.Files[k] = Artifact{int64(len(pkg)), hex.EncodeToString(hash[:])}
			}
			intel := f.Files["darwin-arm64"]
			f.Intel = &intel
			if kind == "intel" {
				f.Files["darwin-arm64"] = Artifact{5, hex.EncodeToString(hash[:])}
			}
			signed, e := f.Sign(priv)
			if e != nil {
				t.Fatal(e)
			}
			if kind == "signature" {
				signed[len(signed)-12] ^= 1
			}
			var downloads atomic.Int32
			dir := t.TempDir()
			m := New(dir)
			defer m.Stop()
			m.key = key
			if kind == "intel" {
				m.target = "darwin-amd64"
			}
			name := Filename(f.Version, m.target)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/latest.json":
					if kind == "offline" {
						http.Error(w, "offline", 503)
						return
					}
					w.Write(signed)
				case "/releases/" + f.Version + "/" + name:
					downloads.Add(1)
					switch kind {
					case "redirect":
						http.Redirect(w, r, "/other", 302)
					case "tampered":
						fmt.Fprint(w, "Test installer")
					case "truncated":
						w.Write(pkg[1:])
					default:
						w.Write(pkg)
					}
				default:
					t.Error("unexpected request", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			m.origin = server.URL
			m.Check()
			deadline := time.Now().Add(4 * time.Second)
			for m.Status().State == "checking" || m.Status().State == "downloading" {
				if time.Now().After(deadline) {
					t.Fatal("timeout")
				}
				time.Sleep(5 * time.Millisecond)
			}
			status := m.Status()
			want := "invalid"
			switch kind {
			case "older", "current":
				want = "current"
			case "valid", "intel":
				want = "ready"
			case "offline", "redirect":
				want = "failed"
			}
			if status.State != want {
				t.Fatalf("%+v, want %s", status, want)
			}
			if want == "ready" {
				if e = m.fetch(); e != nil || downloads.Load() != 1 {
					t.Fatal("download not reused", e)
				}
				server.Close()
				m.Check()
				for m.Status().State == "checking" && time.Now().Before(deadline) {
					time.Sleep(5 * time.Millisecond)
				}
				if m.Status().State != "ready" {
					t.Fatal("offline lost verified download")
				}
				if e = os.WriteFile(filepath.Join(dir, name), []byte("changed"), 0600); e != nil {
					t.Fatal(e)
				}
				if m.Install() == nil || m.Status().State != "invalid" {
					t.Fatal("tampering after download")
				}
			} else {
				if files, _ := os.ReadDir(dir); len(files) != 0 {
					t.Fatal("unexpected cached file", files)
				}
				if kind == "signature" || kind == "older" || kind == "current" {
					if downloads.Load() != 0 {
						t.Fatal("unexpected download")
					}
				}
			}
		})
	}
}

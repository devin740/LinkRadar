package agent

import (
	"fmt"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func serviceFields(s services) []wire.Field {
	var out []wire.Field
	for _, v := range s.items() {
		out = append(out, wire.Field{Key: v.ID, Value: v.Title})
	}
	return out
}
func TestProbeServices(t *testing.T) {
	a := localAccess{configFile: filepath.Join(t.TempDir(), "settings")}
	h := http.NewServeMux()
	h.HandleFunc("GET /json/version", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Browser":"Test","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/browser/demo"}`)
	})
	h.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":{"__typename":"Query"}}`) })
	srv := httptest.NewServer(h)
	defer srv.Close()
	p, e := a.control("probe", "", serviceFields(services{Browser: srv.URL, Bitmagnet: srv.URL + "/graphql"}))
	if e != nil || len(p.Recent) != 2 || !p.Recent[0].Enabled || !p.Recent[1].Enabled {
		t.Fatal("probe failed", p.Recent, e)
	}
	if readServices(a.configFile) != (services{}) || p.RestartRequired {
		t.Fatal("probe wrote settings")
	}
	wrong := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			http.Redirect(w, r, srv.URL+"/graphql", 307)
			return
		}
		fmt.Fprint(w, "<html>login</html>")
	}))
	defer wrong.Close()
	p, e = a.control("probe", "", serviceFields(services{Browser: wrong.URL, Bitmagnet: wrong.URL + "/graphql"}))
	if e != nil || len(p.Recent) != 2 || p.Recent[0].Enabled || p.Recent[1].Enabled {
		t.Fatal("false positive", p.Recent, e)
	}
}
func TestSearxConnection(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/config" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.RequestURI())
		}
		fmt.Fprint(w, `{"engines":[{"name":"bing"},{"name":"google"}]}`)
	}))
	defer srv.Close()
	s := services{Searx: srv.URL + "/search", Engines: "bing,google"}
	if msg := s.check(t.Context(), srv.Client(), "searx"); msg != "" {
		t.Fatal(msg)
	}
	s.Engines = "bing,unavailable"
	if msg := s.check(t.Context(), srv.Client(), "searx"); msg != "未找到指定引擎" {
		t.Fatal(msg)
	}
}

func TestSearxListNormalization(t *testing.T) {
	v, e := parseServices(serviceFields(services{Searx: "https://example.org/search", Engines: "bing, google", Hosts: "Docs.Example.org, News.EXAMPLE.org"}))
	if e != nil || v.Hosts != "docs.example.org,news.example.org" || v.Engines != "bing,google" {
		t.Fatal("spaces break engine and domain matching", e, v)
	}
}

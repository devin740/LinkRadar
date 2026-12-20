package agent

import (
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"path/filepath"
	"testing"
)

func TestOptionalServices(t *testing.T) {
	for _, v := range []services{{Browser: "http://192.168.0.1:9222"}, {Browser: "http://localhost:9222"}, {Bitmagnet: "http://127.0.0.1:3333/graphql?token=private"}, {Searx: "https://example.org/search"}, {Searx: "http://example.org/search", Engines: "a", Hosts: "example.org"}, {Browser: "http://127.0.0.1:99999"}} {
		if v.valid() {
			t.Fatal("invalid configuration accepted")
		}
	}
	a := localAccess{configFile: filepath.Join(t.TempDir(), "integrations.json")}
	cfg := services{Browser: "http://127.0.0.1:9222", Bitmagnet: "http://127.0.0.1:3333/graphql", Searx: "https://example.org/search", Engines: "a,b", Hosts: "docs.example.org"}
	var fields []wire.Field
	for _, v := range cfg.items() {
		fields = append(fields, wire.Field{Key: v.ID, Value: v.Title})
	}
	page, err := a.control("integrations", "", fields)
	if err != nil || !page.RestartRequired || readServices(a.configFile) != cfg || a.config == cfg {
		t.Fatal("save failed", err)
	}
	if _, err := a.control("integrations", "", fields[:1]); err == nil {
		t.Fatal("accepted incomplete input")
	}
	if err := (services{}).save(a.configFile); err != nil || readServices(a.configFile) != (services{}) {
		t.Fatal("clear failed")
	}
}

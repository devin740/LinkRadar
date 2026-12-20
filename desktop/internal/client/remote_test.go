package client

import (
	"encoding/json"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/google/uuid"
	"github.com/zalando/go-keyring"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestRemotePair(t *testing.T) {
	keyring.MockInit()
	for i := 0; i < 2; i++ {
		instance := uuid.NewString()
		var redeemed, revoked atomic.Bool
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/nas/api/client/v1/capabilities":
				if r.Header.Get("Authorization") != "" && (revoked.Load() || r.Header.Get("Authorization") != "Bearer "+instance) {
					w.WriteHeader(401)
					return
				}
				json.NewEncoder(w).Encode(wire.Session{Protocol: 1, Instance: instance})
			case "/nas/api/client/v1/pair":
				if r.URL.RawQuery != "" || redeemed.Swap(true) {
					w.WriteHeader(401)
					return
				}
				json.NewEncoder(w).Encode(wire.Exchange{Instance: instance, Token: instance})
			default:
				w.WriteHeader(404)
			}
		}))
		defer srv.Close()
		c, e := Remote(srv.URL + "/nas")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = c.Session(t.Context()); e == nil {
			t.Fatal("unexpected trust")
		}
		c.http.Transport = srv.Client().Transport
		if _, e = c.Pair(t.Context(), uuid.NewString(), "code"); e == nil || redeemed.Load() {
			t.Fatal("wrong instance redeemed")
		}
		if _, e = c.Pair(t.Context(), instance, "code"); e != nil {
			t.Fatal(e)
		}
		if _, e = c.Pair(t.Context(), instance, "code"); e == nil {
			t.Fatal("duplicate exchange")
		}
		d, _ := Remote(srv.URL + "/nas")
		d.http.Transport = srv.Client().Transport
		if _, e = d.Pair(t.Context(), instance, ""); e != nil {
			t.Fatal(e)
		}
		revoked.Store(true)
		if _, e = d.Session(t.Context()); e == nil {
			t.Fatal("revocation ignored")
		}
		d.Close()
		c.Close()
	}
}

package acceptance

import (
	"net/http/httptest"
	"testing"

	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
)

func TestLocalLibraryHasNoFederationEndpoints(t *testing.T) {
	pool := testdb.New(t)
	if count(t, pool, "SELECT count(*) FROM sources WHERE kind IN ('federation_pull','federation_push','peer')") != 0 {
		t.Fatal("obsolete sources")
	}
	s, err := web.New(pool, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, tc := range [][2]string{{"GET", "/admin/federation"}, {"POST", "/admin/federation"}, {"GET", "/api/federation/v1/export"}, {"POST", "/api/federation/v1/push"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc[0], tc[1], nil))
		if w.Code != 404 {
			t.Errorf("%v: %d", tc, w.Code)
		}
	}
}

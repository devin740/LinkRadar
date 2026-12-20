package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/clientapi"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
)

// Opt-in volume test. Only runs against the disposable testdb fixture.
func TestDesktopVolume(t *testing.T) {
	if os.Getenv("LR_DESKTOP_VOLUME") != "1" {
		t.Skip("set LR_DESKTOP_VOLUME=1 for the 100k-row fixture")
	}
	f := setup(t)
	f.unblock()
	ctx := t.Context()
	if _, err := f.pool.Exec(ctx, `INSERT INTO resources(title,category,tags)
 SELECT 'LinkRadar fixture '||i, CASE WHEN i%2=0 THEN 'movie' ELSE 'uncategorized' END,ARRAY['sample'] FROM generate_series(1,100000)i;
 ANALYZE resources`); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, token, body string, dst any) time.Duration {
		t.Helper()
		req := httptest.NewRequest(method, wire.Prefix+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		start := time.Now()
		f.h.ServeHTTP(rec, req)
		elapsed := time.Since(start)
		if rec.Code != 200 {
			t.Fatalf("%s returned %d", path, rec.Code)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
			t.Fatal(err)
		}
		return elapsed.Round(time.Microsecond)
	}
	code, err := clientapi.Issue(ctx, f.pool, false)
	if err != nil {
		t.Fatal(err)
	}
	var auth wire.Exchange
	call("POST", "/pair", "", fmt.Sprintf(`{"request_id":"%s"}`, code), &auth)
	for _, path := range []string{"/overview", "/facets/catalog?sections_only=true", "/catalog?category=movie&per_page=24", "/apps?provider=Visio"} {
		for round := 1; round <= 3; round++ {
			var page wire.Page
			elapsed := call("GET", path, auth.Token, "", &page)
			t.Logf("volume=100000 route=%s round=%d handler=%s", path, round, elapsed)
			switch path {
			case "/overview":
				if len(page.Items) < 4 || page.Items[0].Count < 100000 || len(page.Recent) != 5 {
					t.Fatal("overview missing rows")
				}
			case "/facets/catalog?sections_only=true":
				if len(page.Options) < 2 {
					t.Fatal("missing sections")
				}
			case "/catalog?category=movie&per_page=24":
				if page.Total < 50000 || len(page.Items) != 24 {
					t.Fatal("incomplete page", page.Total, len(page.Items))
				}
			default:
				if len(page.Apps) == 0 {
					t.Fatal("missing apps")
				}
			}
		}
	}
}

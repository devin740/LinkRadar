package web

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
)

// Opt in on a throwaway cluster. Exercise the rendered route, including
// counts, facets and the cold language-specific tag query.
func TestPaperLanguageScale(t *testing.T) {
	if os.Getenv("LR_PAPER_SCALE") != "1" {
		t.Skip("set LR_PAPER_SCALE=1 and TEST_DATABASE_URL")
	}
	ctx, db := t.Context(), testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,category,origin_source,origin_key,tags,meta,created_at)
 SELECT CASE WHEN i%101=0 THEN '中文期刊研究' ELSE 'Data analysis in computing' END||i,
 CASE WHEN i<=104865 THEN 'paper' ELSE 'book' END,'webcrawl','https://doi.org/10.1234/'||i,
 ARRAY['论文','2023'], '{"upstream_type":"release:paper","title_language":"en"}',now()-i*interval '1 second'
 FROM generate_series(1,155000)i;
 INSERT INTO resource_languages(resource_id,codes)
 SELECT id,ARRAY[CASE WHEN id%13=0 THEN 'zh' ELSE 'en' END] FROM resources;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id,'doi',id::text,origin_key,origin_key FROM resources;
 ANALYZE resources; ANALYZE resource_languages; ANALYZE resource_links;`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(db, &config.Config{AutoPublish: true, HideAdult: true})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		start := time.Now()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/c/paper?resource_lang=zh", nil)
		s.Handler().ServeHTTP(w, req)
		elapsed := time.Since(start)
		if w.Code != 200 || strings.Count(w.Body.String(), `class="res-card"`) != 24 || !strings.Contains(w.Body.String(), "中文期刊研究") {
			t.Fatalf("response=%d cards=%d", w.Code, strings.Count(w.Body.String(), `class="res-card"`))
		}
		t.Logf("papers=104865 matching=8066 route=/c/paper?resource_lang=zh trial=%d elapsed=%v", i+1, elapsed)
	}
}

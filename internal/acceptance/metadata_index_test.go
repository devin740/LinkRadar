package acceptance

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/seed"
)

func TestIndexIndependentOfLiveHits(t *testing.T) {
	f := setup(t)
	if _, e := f.pool.Exec(t.Context(), `INSERT INTO sources(id,kind,name,enabled) VALUES('meta-gutenberg','metadata','fixture',true),('meta-crossref','metadata','crossref',true)`); e != nil {
		t.Fatal(e)
	}
	if _, err := seed.Sources(t.Context(), f.pool); err != nil {
		t.Fatal(err)
	}
	csv := "Text#,Title,Authors,Language\n123," + term + ",Test Author,en\n"
	for _, want := range []int{1, 0} {
		changed, err := f.rt.ImportCatalog(t.Context(), "meta-gutenberg", strings.NewReader(csv))
		if err != nil || changed != want {
			t.Fatal(changed, err)
		}
	}
	if _, err := f.rt.ImportCatalog(t.Context(), "meta-gutenberg", strings.NewReader("invalid")); err == nil {
		t.Fatal("accepted invalid catalog")
	}
	id := f.submit(t, "catalog-123")
	get := func() (int, int) {
		t.Helper()
		var res struct {
			Total   int `json:"visible_total"`
			Indexed struct{ Resources, References []map[string]string }
		}
		w := f.send("GET", "/api/search/tasks/"+id+"?index=1", "", "a", false)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Total != 0 {
			t.Fatalf("%d %.240s", w.Code, w.Body.String())
		}
		return len(res.Indexed.Resources), len(res.Indexed.References)
	}
	if r, m := get(); r != 2 || m != 1 {
		t.Fatalf("local resources=%d refs=%d", r, m)
	}
	if w := f.send("GET", "/api/search/tasks/"+id+"?index=1", "", "b", false); w.Code == 200 {
		t.Fatal("owner isolation")
	}
	page := f.send("GET", "/search?task="+id, "", "a", false)
	if page.Code != 200 || !strings.Contains(page.Body.String(), "https://www.gutenberg.org/ebooks/123") {
		t.Fatal("missing initial catalog")
	}
	if w := f.send("GET", "/search?task="+id, "", "a", true); strings.Contains(w.Body.String(), "gutenberg.org/ebooks") {
		t.Fatal("index in poll response")
	}
	if _, err := f.pool.Exec(t.Context(), `UPDATE sources SET enabled=false WHERE id='meta-gutenberg';UPDATE resource_links SET check_state='invalid'`); err != nil {
		t.Fatal(err)
	}
	if r, m := get(); r != 0 || m != 0 {
		t.Fatal(r, m)
	}
}

func TestReferencePagingDoesNotResubmit(t *testing.T) {
	f := setup(t)
	if _, e := f.pool.Exec(t.Context(), `INSERT INTO sources(id,kind,name,enabled) VALUES('meta-gutenberg','metadata','fixture',true),('meta-crossref','metadata','crossref',true)`); e != nil {
		t.Fatal(e)
	}
	if _, err := seed.Sources(t.Context(), f.pool); err != nil {
		t.Fatal(err)
	}
	var csv strings.Builder
	csv.WriteString("Text#,Title,Authors,Language\n")
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&csv, "%d,%s %02d,Author,en\n", i, term, i)
	}
	if n, err := f.rt.ImportCatalog(t.Context(), "meta-gutenberg", strings.NewReader(csv.String())); err != nil || n != 25 {
		t.Fatal(n, err)
	}
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO metadata_documents(source_id,doc_key,title,byline,page,lang,adult,search_tsv)
    SELECT 'meta-crossref',doc_key,title,byline,page,lang,adult,search_tsv FROM metadata_documents WHERE source_id='meta-gutenberg'`); err != nil {
		t.Fatal(err)
	}
	id := f.submit(t, "catalog-page-123")
	page := f.send("GET", "/search?task="+id, "", "a", false)
	if strings.Count(page.Body.String(), "https://www.gutenberg.org/ebooks/") != 24 || !strings.Contains(page.Body.String(), "ref_page=2") {
		t.Fatal("first page", page.Code)
	}
	page = f.send("GET", "/search?task="+id+"&ref_page=2", "", "a", false)
	if strings.Count(page.Body.String(), "https://www.gutenberg.org/ebooks/") != 1 || !strings.Contains(page.Body.String(), "ref_page=1") || !strings.Contains(page.Body.String(), "ebooks/25") {
		t.Fatal("second page", page.Code)
	}
	api := f.send("GET", "/api/search/tasks/"+id+"?index=1&ref_page=2", "", "a", false)
	if strings.Count(api.Body.String(), "https://www.gutenberg.org/ebooks/") != 1 || !strings.Contains(api.Body.String(), `"visible_total":0`) {
		t.Fatal(api.Body.String())
	}
}

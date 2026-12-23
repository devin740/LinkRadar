package acceptance

import (
	"crypto/sha256"
	"fmt"
	"github.com/devin740/LinkRadar/internal/seed"
	"strings"
	"testing"
)

func TestPartitionReplay(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	if _, e := seed.Sources(ctx, f.pool); e != nil {
		t.Fatal(e)
	}
	for id, body := range map[string]string{
		"openlib":  "/type/work\t/works/OL128W\t2\t2020-01-01\t" + `{"title":"CatalogFixture open books","key":"/works/OL128W"}`,
		"openalex": `{"id":"https://openalex.org/W999","display_name":"CatalogFixture paper","locations":[{"source":{"id":"https://openalex.org/S999"},"license":"cc-by"}]}`,
		"datacite": `{"id":"10.1111/abc","attributes":{"titles":[{"title":"CatalogFixture dataset"}]},"relationships":{"client":{"data":{"id":"test.123"}}}}`,
		"fdroid":   `{"packageName":"com.example.demo","metadata":{"name":{"en-US":"CatalogFixture Android"},"license":"MIT"}}`,
		"crossref": `{"DOI":"10.1234/test","title":["CatalogFixture crossref"]}`,
		"winget":   `{"sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","html_url":"https://github.com/microsoft/winget-pkgs/commit/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","commit":{"message":"CatalogFixture manifest"}}`,
	} {
		source := "meta-" + id
		if _, e := f.pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled) VALUES($1,'metadata',$1,true) ON CONFLICT(id) DO UPDATE SET enabled=true`, source); e != nil {
			t.Fatal(e)
		}
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
		for _, n := range []int{1, 0} {
			changed, e := f.rt.ImportPartition(ctx, source, strings.NewReader(body), digest)
			if e != nil || changed != n {
				t.Fatalf("%s %d: %v", id, changed, e)
			}
		}
		if _, e := f.rt.ImportPartition(ctx, source, strings.NewReader(body+"x"), digest); e == nil {
			t.Fatal("checksum ignored")
		}
	}
	if count(t, f.pool, `SELECT count(*) FROM metadata_documents WHERE search_tsv @@ 'catalogfixture'::tsquery`) != 6 ||
		count(t, f.pool, `SELECT count(*) FROM metadata_partitions`) != 6 ||
		count(t, f.pool, `SELECT count(*) FROM metadata_documents WHERE repository<>''`) != 2 {
		t.Fatal("incomplete import")
	}
}

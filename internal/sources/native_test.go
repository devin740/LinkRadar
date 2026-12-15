package sources

import (
	"context"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/dht"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestNativeDHTGatesAndIngest(t *testing.T) {
	ctx := context.Background()
	t.Setenv("LR_NATIVE_DHT", "false")
	if _, err := (&NativeDHT{}).Discover(ctx, &Env{}, "incremental", nil); err == nil {
		t.Fatal("disabled DHT must not start")
	}
	t.Setenv("LR_NATIVE_DHT", "true")
	t.Setenv("LR_DHT_BOOTSTRAP", "127.0.0.1:6881")
	if _, err := (&NativeDHT{}).Discover(ctx, &Env{}, "incremental", nil); err == nil {
		t.Fatal("invalid bootstrap accepted")
	}
	pool := testdb.New(t)
	p := ingest.New(pool, ingest.Options{AutoPublish: true, HideAdult: true})
	if err := p.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	const hash = "0123456789abcdef0123456789abcdef01234567"
	base := ingest.Candidate{SourceID: "website", ItemKey: "abc", PageURL: "https://example.org/abc", Title: "Collection", Links: []ingest.CandidateLink{{URI: "magnet:?xt=urn:btih:" + hash}}}
	first, err := p.Ingest(ctx, base)
	if err != nil || first.NewLinks != 1 {
		t.Fatal(first, err)
	}
	torrent := dht.Metadata{Hash: hash, Name: "Archive", Size: 144, FileCount: 1, Status: "multi", Files: []classify.File{{Path: "zoology.epub", Size: 144}}}
	c := nativeCandidate("native-dht", torrent, time.Now().UTC())
	r, err := p.Ingest(ctx, c)
	if err != nil || r.ResourceID != first.ResourceID || r.NewLinks != 0 {
		t.Fatal(r, err)
	}
	base.UpdateExisting = true
	base.Meta.Size = 999
	if _, err := p.Ingest(ctx, base); err != nil {
		t.Fatal(err)
	}
	var ok bool
	err = pool.QueryRow(ctx, `SELECT l.check_state='unsupported' AND l.torrent_state->>'source'='native-dht' AND
	l.torrent_state ? 'metadata_fetched_at' AND r.search_tsv @@ 'zoology'::tsquery AND r.meta->>'size'='144' AND r.meta->>'upstream'='native-dht'
	FROM resources r JOIN resource_links l ON r.id=l.resource_id WHERE r.id=$1`, r.ResourceID).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("metadata not searchable or confused with availability: %v", err)
	}
}

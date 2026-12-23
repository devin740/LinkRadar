package crawler

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestPublisherNetworkRecovery(t *testing.T) {
	now := time.Now()
	c := Crawler{Cfg: Config{PreferredLanguage: "zh"}}
	v := publisherCursor{Pages: visits{}, Hosts: map[string]publisherDelay{}}
	for _, raw := range publisherPages {
		v.Pages[raw] = visit{Due: now.Add(time.Hour).Unix()}
	}
	a, b := steamPage(0, false), steamPage(1, true)
	v.Pages[a] = visit{}
	v.Pages[b] = visit{}
	v.Pages[ubuntu] = visit{}
	due, _, _ := c.publisherSchedule(v, now, 2)
	if len(due) != 2 || due[0].String() != b {
		t.Fatal(due)
	}
	u, _ := url.Parse(b)
	v.observeHost(publisherResult{u: u, err: &fetch.Error{Kind: fetch.KindTimeout}}, now)
	encoded, _ := json.Marshal(v)
	var restored publisherCursor
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	due, _, pending := c.publisherSchedule(restored, now, 5)
	if len(due) != 1 || due[0].String() != ubuntu || pending != 1 {
		t.Fatal(due, pending)
	}
	restored.Pages[ubuntu] = visit{Due: now.Add(time.Hour).Unix()}
	due, wake, _ := c.publisherSchedule(restored, now, 5)
	if len(due) != 0 || wake.Unix() != now.Add(2*time.Minute).Unix() {
		t.Fatal(wake)
	}
	restored.Pages[a] = visit{Digest: "cached", Offset: 30}
	due, _, _ = c.publisherSchedule(restored, now, 5)
	if len(due) != 1 || due[0].String() != a {
		t.Fatal(due)
	}
	restored.observeHost(publisherResult{u: u, requested: true, status: 200}, wake)
	if len(restored.Hosts) > 0 {
		t.Fatal(restored.Hosts)
	}
}

func TestPublisherFileLanguageUpgrade(t *testing.T) {
	ctx := t.Context()
	c := Crawler{Pool: testdb.New(t)}
	p := ingest.New(c.Pool, ingest.Options{AutoPublish: true})
	if _, err := c.Pool.Exec(ctx, "INSERT INTO sources(id,kind,name) VALUES('webcrawl','webcrawl','Web') ON CONFLICT DO NOTHING"); err != nil {
		t.Fatal(err)
	}
	parse := func(files string) ingest.Candidate {
		l := catalogue{seen: map[string]bool{}}
		if err := portals[0].read(&l, []byte(`{"success":true,"result":{"results":[{"name":"sample","title":"開放資料","state":"active","resources":`+files+`}]}}`)); err != nil || len(l.items) != 1 {
			t.Fatal(err)
		}
		return l.items[0]
	}
	old := parse("[]")
	initial, err := p.Ingest(ctx, old)
	if err != nil || initial.ResourceID == 0 {
		t.Fatal(err, initial)
	}
	improved := parse(`[{"state":"active","url":"https://example.com/a","inLanguage":"en, zh-Hans, zh-Hant"},{"state":"deleted","url":"x","inLanguage":"fr"}]`)
	if len(improved.Meta.Languages) != 3 {
		t.Fatal(improved.Meta)
	}
	for _, want := range []int{1, 0} {
		r := &sources.Result{Candidates: []ingest.Candidate{improved}}
		if err := c.skipIndexed(ctx, r); err != nil || len(r.Candidates) != want {
			t.Fatal(err, len(r.Candidates), want)
		}
		if want == 0 {
			break
		}
		updated, err := p.Ingest(ctx, r.Candidates[0])
		if err != nil || updated.ResourceID != initial.ResourceID {
			t.Fatal(err, updated)
		}
		var codes []string
		if err := c.Pool.QueryRow(ctx, "select codes from resource_languages where resource_id=$1", initial.ResourceID).Scan(&codes); err != nil || !slices.Equal(codes, []string{"en", "zh"}) {
			t.Fatal(err, codes)
		}
	}
}

func TestCachedBookBatchPressure(t *testing.T) {
	ctx := t.Context()
	c := Crawler{Pool: testdb.New(t), Cfg: Config{PreferredLanguage: "zh", QueueCap: 5000}}
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	fmt.Fprintln(z, "Text#,Type,Issued,Title,Language,Authors,Subjects,LoCC,Bookshelves")
	for i := 1; i <= 750; i++ {
		fmt.Fprintf(z, "%d,Text,2026,Book %d,en,Author,,,\n", i, i)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	if _, err := c.Pool.Exec(ctx, "INSERT INTO publisher_manifests(url,digest,body) VALUES($1,$2,$3)", pgBooks, digest, buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(pgBooks)
	first, err := readCatalogue(u, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	out := publisherResult{u: u, state: visit{Digest: digest, Offset: first.nextOffset, Prefetched: "zh"}}
	if _, err := c.Pool.Exec(ctx, `INSERT INTO staged_items(source_id,item_key,payload) VALUES ('webcrawl','busy','{}')`); err != nil {
		t.Fatal(err)
	}
	busy := out
	if err := c.readPublisher(ctx, &busy, time.Second); err != nil || len(busy.candidates) != bookBatch {
		t.Fatal(err, len(busy.candidates))
	}
	if _, err := c.Pool.Exec(ctx, `UPDATE staged_items SET state='done' WHERE item_key='busy'`); err != nil {
		t.Fatal(err)
	}
	if err := c.readPublisher(ctx, &out, time.Second); err != nil || out.requested || len(out.candidates) != 480 || out.state.Offset == 0 {
		t.Fatal(err, len(out.candidates))
	}
	if err := c.readPublisher(ctx, &out, time.Second); err != nil || len(out.candidates) != 30 || out.state.Offset != 0 {
		t.Fatal(err, len(out.candidates))
	}
}

func TestDuePublisherRetrySurvivesFreshBacklog(t *testing.T) {
	now := time.Now()
	c := Crawler{Cfg: Config{PreferredLanguage: "zh"}}
	v := visits{twIndex: {Failures: 1, Due: now.Add(time.Second).Unix()}}
	hasTW := func(now time.Time) bool {
		pages, _, _ := c.duePages(v, now, 5)
		if len(pages) != 5 {
			t.Fatal(len(pages))
		}
		return slices.ContainsFunc(pages, func(u *url.URL) bool { return u.String() == twIndex })
	}
	if hasTW(now) || !hasTW(now.Add(time.Second)) {
		t.Fatal("must honor cooldown and then retry")
	}
}

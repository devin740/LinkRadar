package crawler

import (
	"net/url"
	"slices"
	"testing"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
)

const pmcSample = `{"request":{"queryString":"OPEN_ACCESS:y AND HAS_PDF:y AND LANG:chi AND PUB_YEAR:2024"},"resultList":{"result":[
 {"pmcid":"PMC12345","title":"Cell growth and regulation","isOpenAccess":"Y","hasPDF":"Y","inEPMC":"Y"},
 {"pmcid":"PMC12345","title":"Duplicate","isOpenAccess":"Y","hasPDF":"Y","inEPMC":"Y"},
 {"pmcid":"PMC12346","title":"Closed","isOpenAccess":"N","hasPDF":"Y","inEPMC":"Y"},
 {"pmcid":"PMC12347","title":"No full text","isOpenAccess":"Y","hasPDF":"N","inEPMC":"Y"},
 {"pmcid":"PMC12348?x","title":"Bad identifier","isOpenAccess":"Y","hasPDF":"Y","inEPMC":"Y"}]}}`

func TestPaperCatalogues(t *testing.T) {
	for _, tc := range []struct{ page, body, want string }{
		{arxivRoot + "cs.AI", `<rss><channel><item><title>Study</title><link>https://arxiv.org/abs/2410.12345</link></item><item><title>Bad</title><link>https://example.org/file.zip</link></item></channel></rss>`, "https://arxiv.org/abs/2410.12345"},
		{pmcFeed("chi", 2024), pmcSample, "https://europepmc.org/articles/PMC12345"},
		{halByLanguage("zh"), `{"response":{"docs":[{"halId_s":"hal-01234567","title_s":["实验研究"],"language_s":["zh"]},{"halId_s":"../x","title_s":["Fake"]}]}}`, "https://hal.science/hal-01234567"},
		{mlRoot + "v235/", `<div class="paper"><p class="title">Testing</p><p class="links"><a href="https://proceedings.mlr.press/v235/li24a.html">abs</a><a href="https://example.org/file.pdf">PDF</a></p></div>`, mlRoot + "v235/li24a.html"},
		{aclVolumesRoot + "2025.acl-long/", `<div class="d-sm-flex"><a href="https://aclanthology.org/2025.acl-long.1.pdf"></a><strong><a href="/2025.acl-long.1/">Parsing</a><a href="/2025.acl-long.0/">Front matter</a><a href="/2024.acl-long.1/">Other</a><a href="/2025.acl-long.3/">Missing PDF</a></strong></div>`, aclRoot + "2025.acl-long.1/"},
	} {
		u, _ := url.Parse(tc.page)
		c, err := readCatalogue(u, []byte(tc.body))
		if err != nil || len(c.items) != 1 || c.items[0].Links[0].URI != tc.want || c.items[0].Meta.UpstreamType != "release:paper" {
			t.Errorf("%s: %v %v", tc.page, c.items, err)
		}
	}
	for _, raw := range []string{halByLanguage("zh"), pmcFeed("chi", 0)} {
		u, _ := url.Parse(raw)
		if !slices.Contains(publisherPages, raw) || seedLanguage(u) != "zh" {
			t.Errorf("missing Chinese priority: %s", raw)
		}
	}
}

func TestProceedingsDiscovery(t *testing.T) {
	for _, tc := range []struct{ root, body, child string }{
		{mlRoot, `<li><a href="v235">vol</a><a href="../v999/">invalid</a></li>`, mlRoot + "v235/"},
		{aclRoot + "venues/acl/", `<a href="/volumes/2025.acl-long/"></a><a href="/volumes/2025.emnlp-main/"></a>`, aclVolumesRoot + "2025.acl-long/"},
	} {
		u, _ := url.Parse(tc.root)
		c, err := readCatalogue(u, []byte(tc.body))
		if err != nil || len(c.dirs) != 1 || childPage(tc.root, c.dirs[0]) != tc.child || childPage(tc.root, "../") != "" {
			t.Fatalf("%s: %v %v", tc.root, c.dirs, err)
		}
	}
}

func TestChinesePaperInDocument(t *testing.T) {
	db := testdb.New(t)
	p := ingest.New(db, ingest.Options{AutoPublish: true})
	u, _ := url.Parse(pmcFeed("chi", 2024))
	c, err := readCatalogue(u, []byte(pmcSample))
	if err != nil || len(c.items) != 1 {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := p.Ingest(t.Context(), c.items[0]); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	err = db.QueryRow(t.Context(), `SELECT count(*) FROM resources r JOIN categories c ON c.slug=r.category JOIN resource_languages l ON l.resource_id=r.id WHERE c.parent='document' AND c.name='论文' AND r.status='published' AND 'zh'=ANY(l.codes)`).Scan(&n)
	if err != nil || n != 1 {
		t.Fatalf("expected one Chinese paper, got %d: %v", n, err)
	}
}

func TestEmptyPaperFeed(t *testing.T) {
	u, _ := url.Parse(arxivRoot + "cs.AI")
	c, err := readCatalogue(u, []byte(`<rss><channel><title>cs.AI updates on arXiv.org</title></channel></rss>`))
	if err != nil || !c.validEmpty {
		t.Fatal("quiet day treated as failure", err)
	}
	if _, err = readCatalogue(u, []byte("<html>maintenance</html>")); err == nil {
		t.Fatal("accepted non-feed")
	}
}

func TestExpandedCatalogues(t *testing.T) {
	for _, raw := range []string{pmcFeed("chi", 1998), pmcFeed("eng", 2022), arxivRoot + "cs.PL", aclRoot + "venues/wmt/"} {
		if !slices.Contains(publisherPages, raw) {
			t.Errorf("missing %s", raw)
		}
	}
	for raw, file := range map[string]string{"https://www.unicode.org/Public/security/latest/": "uts39-data-18.0.0.zip", "https://www.unicode.org/Public/UCD/latest/ucd/": "Unihan.zip"} {
		u, _ := url.Parse(raw)
		c, err := readCatalogue(u, []byte(`<a href="`+file+`">data</a><a href="https://elsewhere.example/CN.zip">external</a><a href="unknown.zip">unknown</a>`))
		if err != nil || len(c.items) != 1 || c.items[0].Links[0].URI != raw+file || c.items[0].Meta.UpstreamType != "release:dataset" {
			t.Errorf("%s: %v %v", raw, c.items, err)
		}
	}
}

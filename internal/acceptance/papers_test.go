package acceptance

import (
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/migrations"
)

func TestDocumentPaperFilter(t *testing.T) {
	f := setup(t)
	const page = "https://arxiv.org/abs/2410.12345"
	const title = "Robust Estimation for Complex Networks"
	_, err := f.rt.Pipeline.Ingest(t.Context(), ingest.Candidate{SourceID: "webcrawl", ItemKey: page, PageURL: page, Title: title, SourceCategory: "论文", Meta: ingest.Meta{UpstreamType: "release:paper"}, Links: []ingest.CandidateLink{{URI: page}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/c/document", "/c/paper", "/c/report"} {
		w := f.send("GET", path, "", "a", false)
		html := w.Body.String()
		if w.Code != 200 || !strings.Contains(html, "/c/paper") || strings.Contains(html, title) != (path != "/c/report") {
			t.Errorf("%s status=%d chip=%v title=%v", path, w.Code, strings.Contains(html, "/c/paper"), strings.Contains(html, title))
		}
	}
}

func TestPaperMigrationRespectsManualCategories(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	if _, err := db.Exec(ctx, `UPDATE categories SET name='论文报告' WHERE slug='paper';
 INSERT INTO resources(title,description,category,manual_locks) VALUES
 ('locked','World Bank · English','paper','{category}'),
 ('institutional','World Bank · English','paper','{}'),
 ('untouched','Research article','paper','{}')`); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0068_papers.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	if count(t, db, `SELECT count(*) FROM resources WHERE (category='paper' AND title IN ('locked','untouched')) OR (category='report' AND title='institutional')`) != 3 {
		t.Fatal("incorrect paper migration")
	}
}

package worker

import (
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
	"strings"
	"testing"
)

func TestBookMetadataOnly(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	for name, sample := range map[string]string{
		"aozora":    "作品ID,作品名,作品名読み,姓,名,作品著作権フラグ,図書カードURL\n1,吾輩は猫である,わがはいはねこである,夏目,漱石,なし,https://www.aozora.gr.jp/cards/1/card1.html\n2,Wrong,reading,a,b,あり,https://unrelated.invalid/cards/test.html\n",
		"gutenberg": "Text#,Title,Authors\n42,Public Text,Test Author\n",
	} {
		for range 2 {
			if err := rt.importBooks(ctx, name, "1", strings.NewReader(sample)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := rt.importBooks(ctx, "aozora", "2", strings.NewReader("missing\nheaders\n")); err == nil {
		t.Fatal("missing header accepted")
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT count(*)=2 AND bool_or(author='夏目漱石' AND reading='わがはいはねこである' AND rights='なし') AND NOT EXISTS(SELECT FROM resource_links) FROM book_catalog`).Scan(&ok); err != nil || !ok {
		t.Fatal(err, ok)
	}
}

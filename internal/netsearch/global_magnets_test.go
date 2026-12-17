package netsearch

import (
	"strings"
	"testing"
)

func TestMagnetCatalogs(t *testing.T) {
	const h = "0123456789abcdef0123456789abcdef01234567"
	t.Setenv("LR_TORZNAB_URL", "https://index.example/torznab/api?apikey=secret")
	if TorznabURL() != "" {
		t.Fatal("accepted secret in base URL")
	}
	t.Setenv("LR_TORZNAB_URL", "https://index.example/torznab/api")
	for a, b := range map[catalog]string{
		"torznab":     `<rss xmlns:torznab="x"><channel><item><title>Linux</title><torznab:attr name="magneturl" value="magnet:?xt=urn:btih:` + h + `&amp;tr=secret"/><torznab:attr name="size" value="9"/></item></channel></rss>`,
		"torrentscsv": `{"torrents":[{"name":"Linux","infohash":"` + h + `","size_bytes":9},{"name":"duplicate","infohash":"` + h + `"},{"name":"invalid","infohash":"short"}]}`,
	} {
		hits, err := parseMagnetResults(a, []byte(b))
		if err != nil || len(hits) != 1 || hits[0].Meta.Size != 9 || strings.Contains(hits[0].Links[0].URI, "secret") || !strings.Contains(hits[0].Links[0].URI, h) {
			t.Fatalf("%v %v", err, hits)
		}
		if _, err = parseMagnetResults(a, []byte("<error/>")); err == nil {
			t.Fatal("silent malformed response")
		}
	}
}

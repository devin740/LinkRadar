package ingest

import (
	"testing"

	"github.com/devin740/LinkRadar/internal/linkid"
)

func TestPaperLandingEvidence(t *testing.T) {
	var links []parsedLink
	for _, u := range []string{"https://arxiv.org/abs/2205.02821", "https://hal.science/hal-01526272", "https://www.gutenberg.org/ebooks/1342"} {
		l, err := linkid.Parse(u)
		if err != nil {
			t.Fatal(err)
		}
		links = append(links, parsedLink{l: l})
	}
	for _, tc := range []struct {
		n              int
		existing, want string
	}{
		{0, "", ""}, {1, "", "release:paper"}, {2, "", "release:paper"}, {3, "", ""}, {1, "release:book", "release:book"},
	} {
		m := Meta{UpstreamType: tc.existing}
		inferFileMetadata(&m, links[:tc.n])
		if m.UpstreamType != tc.want || len(m.Files) != 0 {
			t.Errorf("%+v got %q and %d files", tc, m.UpstreamType, len(m.Files))
		}
	}
}

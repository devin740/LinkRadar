package classify

import "testing"

func TestArchiveEvidence(t *testing.T) {
	for name, want := range map[string]string{
		"refman-2.2.ps.gz": "document", "ZLIBDLL.ZIP": "windows", "lua-all.tar.gz": "source-archive",
		"lua-5.4.0-alpha-rc1.tar.gz": "source-archive", "lua-5.4.0-w2-tests.tar.gz": "source-archive",
		"lua-5.4.9-tests.tar.gz": "source-archive", "zlib-1.0-pre.tar.gz": "source-archive",
		"jpegsrc.v9f.tar.gz": "source-archive", "jpegsr9f.zip": "source-archive",
		"7z2301-mac.tar.xz": "macos",
		"random.zip":        "", "backup-1.0-tests.tar.gz": "", "manual.pdf": "", "lesson-1.tar.gz": "",
	} {
		if got := distributionKind(Input{Title: "Download", Files: []File{{Path: name}}}); got != want {
			t.Errorf("%s: %q want %q", name, got, want)
		}
	}
	in := Input{Files: []File{{Path: "first.ps.gz"}, {Path: "second.ps.gz"}}}
	if distributionKind(in) != "document" {
		t.Error("manual collection")
	}
	in.UpstreamType = "release:book"
	if distributionKind(in) != "" {
		t.Error("book overridden")
	}
}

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

func TestDocumentationAndToolBundles(t *testing.T) {
	for _, tc := range []struct {
		title string
		names []string
		want  string
	}{
		{"MPFR - Git Repository", []string{"mpfr-conversion.tar.xz"}, "source-archive"},
		{"GNU MPFR", []string{"mpfr-4.2.2.tar.xz", "mpfr-4.2.2.tar.bz2", "mpfr-4.2.2.tar.gz", "mpfr-4.2.2.zip", "mpfr.dvi.gz", "mpfr.ps.gz"}, "source-archive"},
		{"Other work", []string{"tool-1.2.tar.gz", "other-3.0.tar.xz"}, ""},
		{"Other manual", []string{"tool-1.2.tar.gz", "travel.pdf"}, ""},
		{"Backup", []string{"backup-1.2.tar.gz", "backup-1.2.zip"}, ""},
		{"Other media", []string{"tool-1.2.tar.gz", "tool.mp4"}, ""},
		{"Documentation", []string{"pm.errata.gz"}, "document"},
		{"Code to merge multiple zip files", []string{"zipknit17.tar.gz"}, "source-archive"},
		{"Tools", []string{"zlibdll.zip", "zlibtool.zip"}, "windows"},
		{"Mixed", []string{"zlibdll.zip", "other.mp4"}, ""},
		{"Tools", []string{"tool.zip"}, ""},
		{"Object files", []string{"jdosaobj.zip"}, "binary-archive"},
	} {
		in := Input{Title: tc.title}
		for _, name := range tc.names {
			in.Files = append(in.Files, File{Path: name})
		}
		if got := distributionKind(in); got != tc.want {
			t.Errorf("%v: %q want %q", tc.names, got, tc.want)
		}
	}
}

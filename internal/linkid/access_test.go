package linkid

import (
	"strings"
	"testing"
)

func TestI10AccessKeys(t *testing.T) {
	for _, tt := range [][2]string{
		{"https://drive.google.com/file/d/123456789ABCDEF/view?resourcekey=0-test&usp=sharing", "resourcekey=0-test"},
		{"https://onedrive.live.com/?resid=ABC!123&authkey=!DEMO", "authkey=%21DEMO"},
		{"https://www.dropbox.com/scl/fi/123456789abc/test.pdf?rlkey=123demo&dl=0", "rlkey=123demo"},
		{"https://mega.nz/file/12345678#fake-example", "#fake-example"},
	} {
		a, e := Parse(tt[0])
		if e != nil || !strings.Contains(a.Canonical, tt[1]) || strings.Contains(a.Identity, tt[1]) {
			t.Fatal(a.Provider, e)
		}
		b, e := Parse(a.Canonical)
		if e != nil || a.Identity != b.Identity {
			t.Fatal(a.Provider, e)
		}
	}
	for _, file := range []string{"x.pdf", "y.csv", "file.xlsx", "download"} {
		if _, ok := ParseDirect("https://example.org/" + file); ok {
			t.Fatal(file)
		}
	}
}

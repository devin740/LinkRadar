package crawler

import (
	"strings"
	"testing"
)

func TestRobotsWildcardSegments(t *testing.T) {
	for _, tt := range []struct {
		pattern, path string
		match         bool
	}{
		{"/", "/more", true},
		{"/abc$", "/abcd", false},
		{"/abc$", "/abc", true},
		{"/x*y*z", "/xxYYyyzmore", true},
		{"/x*y*z$", "/xyzz", true},
		{"/x*y*z$", "/xyzmore", false},
		{"/ab*bc$", "/abc", false},
		{"*ab*ab$", "abab", true},
		{"*ab*ab$", "aba", false},
		{"/*/*", "/test", false},
		{"/*************.js", "/assets/lib.js?q=x", true},
		{"/" + strings.Repeat("*", 19) + ".js", "/catalogue/records?page=1", false},
		{"/" + strings.Repeat("*a", 100) + "b", "/" + strings.Repeat("a", 500), false},
	} {
		n, ok := robotsMatch(tt.pattern, tt.path)
		if ok != tt.match || n != len(tt.pattern) {
			t.Errorf("%q %q: got %v length %d", tt.pattern, tt.path, ok, n)
		}
	}
	r := ParseRobots("User-agent: *\nDisallow: /\nAllow: /*******************.js$\n", "linkradar")
	if r.Allowed("/catalogue/records") || !r.Allowed("/scripts/main.js") || r.Allowed("/scripts/main.js.map") {
		t.Fatal("changed access rules")
	}
}

func BenchmarkRobotsRepeatedStars(b *testing.B) {
	for b.Loop() {
		robotsMatch("/*******************.js", "/catalogue/records?page=1")
	}
}

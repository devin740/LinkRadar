package codecat

import "testing"

func TestClassify(t *testing.T) {
	if len(All) != 81 || len(Children("")) != 11 {
		t.Fatalf("taxonomy: %d categories, %d top", len(All), len(Children("")))
	}
	for _, c := range []struct {
		r    Repo
		want string
	}{
		{Repo{Name: "docker/compose", Topics: []string{"docker", "containers"}}, "containers"},
		{Repo{Name: "x/awesome-mcp", Description: "A collection of Model Context Protocol servers", Topics: []string{"mcp"}}, "mcp"},
		{Repo{Name: "a/b", Description: "A fast terminal emulator written in Rust"}, "terminal"},
		{Repo{Name: "a/experiments", Language: "Jupyter Notebook"}, "data-analysis"},
		{Repo{Name: "a/b", Description: "nothing to see"}, ""},
	} {
		if got := Classify(c.r).Slug; got != c.want {
			t.Errorf("%+v: got %q want %q", c.r, got, c.want)
		}
	}
	if p := Path("ssh"); len(p) != 3 || p[0].Slug != "terminal-remote" {
		t.Fatalf("path: %+v", p)
	}
}

package codecat

import "testing"

func TestClassify(t *testing.T) {
	if len(All) < 200 || len(Children("")) != 14 {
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
		{Repo{Name: "codecrafters-io/build-your-own-x", Description: "Master programming by recreating your favorite technologies from scratch.", Topics: []string{"awesome-list", "free", "programming", "tutorial-code"}}, "awesome-list"},
		{Repo{Name: "fatedier/frp", Description: "A fast reverse proxy to help you expose a local server behind a NAT or firewall to the internet.", Topics: []string{"frp", "nat", "proxy"}}, "nat-traversal"},
		{Repo{Name: "ollama/ollama", Description: "Get up and running with large language models.", Topics: []string{"llm", "ollama", "llama"}}, "inference"},
		{Repo{Name: "home-assistant/core", Description: "Open source home automation", Topics: []string{"home-assistant", "iot", "python"}}, "iot"},
		{Repo{Name: "yt-dlp/yt-dlp", Description: "A feature-rich command-line audio/video downloader", Topics: []string{"youtube-dl", "downloader"}}, "download-manager"},
	} {
		if got := Classify(c.r).Slug; got != c.want {
			t.Errorf("%+v: got %q want %q", c.r, got, c.want)
		}
	}
	if p := Path("ssh"); len(p) != 3 || p[0].Slug != "terminal-remote" {
		t.Fatalf("path: %+v", p)
	}
}

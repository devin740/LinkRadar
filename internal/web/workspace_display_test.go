package web

import (
	"net/url"
	"strings"
	"testing"
)

func TestDesktopSeriesAndIconControls(t *testing.T) {
	markup := `<main><section class="panel lr-times"><h2>Time</h2>
 <select hidden data-series><option value="en" data-hours="[3 4]" data-days="[7]">English</option></select>
 <ol data-window="hours"><li><time>00</time></li><li><time>01</time></li></ol>
 <ol data-window="days" hidden><li><time>Today</time></li></ol></section>
 <span class="lr-avatar site-ava">A<img src="/icon/site/5"></span>
 <span class="lr-avatar">B<img src="https://example.org/not-an-icon"></span></main>`
	c, e := workspaceControls(strings.NewReader(markup), &url.URL{Path: "/status"}, true, true)
	if e != nil {
		t.Fatal(e)
	}
	found := map[string]bool{}
	for _, x := range c {
		switch x.Role {
		case "avatar":
			if x.Target != "/icon/site/5" || x.Text != "A" {
				t.Fatal(x)
			}
			found["avatar"] = true
		case "points":
			if x.Name != "en" || x.Hint != "[7]" || x.Value != "[3 4]" {
				t.Fatal(x)
			}
			found["points"] = true
		case "axis":
			found[x.Value] = true
		}
	}
	for _, key := range []string{"avatar", "points", "00|01", "Today"} {
		if !found[key] {
			t.Fatal(key, c)
		}
	}
}

func TestDesktopHonorsPauseVisibility(t *testing.T) {
	controls, err := workspaceControls(strings.NewReader(`<main><span data-paused hidden>inactive</span><span data-paused>paused</span></main>`), &url.URL{Path: "/status"}, true, true)
	if err != nil || len(controls) != 2 || controls[1].Text != "paused" {
		t.Fatalf("controls=%+v err=%v", controls, err)
	}
}

func TestActivityConsole(t *testing.T) {
	controls, err := workspaceControls(strings.NewReader(`<main><section class="console"><ul class="feed mono"><li class="ok"><span class="feed-text">example.org</span></li></ul><div class="gauge warn" style="--p:81"><div class="gauge-ring"></div></div></section></main>`), &url.URL{Path: "/status"}, true, true)
	if err != nil {
		t.Fatal(err)
	}
	classes := map[string]bool{}
	for _, c := range controls {
		classes[c.Style] = true
		if c.Style == "gauge" && (c.Value != "81" || c.Name != "warn") {
			t.Fatal(c)
		}
	}
	for _, name := range []string{"console", "feed", "feed-text", "ok", "gauge", "gauge-ring"} {
		if !classes[name] {
			t.Error(name)
		}
	}
}

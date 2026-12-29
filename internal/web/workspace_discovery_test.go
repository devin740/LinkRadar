package web

import (
	"net/url"
	"strings"
	"testing"
)

func TestNativeSeedInventory(t *testing.T) {
	base, _ := url.Parse("/admin/sources?origin=custom")
	page := `<main><section class="panel seed-panel" id="seed-sites">
 <form action="/admin/sources#seed-sites" method="get" class="seed-search"><input type="search" name="seed_q"></form>
 <div class="seed-filters"><a aria-current="page" href="?origin=custom&amp;resources=with#seed-sites">With resources</a></div>
 <div class="seed-grid"><article class="seed-line seed-own"><small>1 page</small><strong class="seed-total seed-positive">2</strong></article></div>
 </section></main>`
	controls, err := workspaceControls(strings.NewReader(page), base, true, true)
	if err != nil {
		t.Fatal(err)
	}
	styles := map[string]bool{}
	for _, c := range controls {
		styles[c.Style] = true
		if c.Role == "link" && c.Target != "/admin/sources?origin=custom&resources=with#seed-sites" {
			t.Fatal(c.Target)
		}
	}
	for _, key := range []string{"active", "seed-search", "seed-grid", "seed-line", "small", "seed-positive"} {
		if !styles[key] {
			t.Errorf("missing %s in %+v", key, controls)
		}
	}
}
func TestNativeResourceReportPermissions(t *testing.T) {
	base, _ := url.Parse("/r/101")
	page := `<main><div id="feedback"><form method="post" action="/r/101/feedback" class="detail-tools">
 <select name="reason"><option value="category">Category</option></select>
 <button type="submit">Report</button></form></div></main>`
	for _, full := range []bool{false, true} {
		controls, err := workspaceControls(strings.NewReader(page), base, true, full)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, c := range controls {
			if c.Role == "form" && c.Target == "/r/101/feedback" && c.Value == "apply" {
				found = true
			}
		}
		if found != full {
			t.Errorf("full=%v: %+v", full, controls)
		}
	}
}

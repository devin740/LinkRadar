package bridge

import (
	"context"
	"strings"
	"testing"
)

func TestSoftwareRelease(t *testing.T) {
	if _, e := new(Service).SoftwareRelease(context.Background(), "../other"); e == nil {
		t.Fatal("unknown project accepted")
	}
	p, e := parseRelease("org/app", strings.NewReader(`{"tag_name":"v3","assets":[
 {"state":"uploaded","size":123,"name":"setup.exe","browser_download_url":"https://github.com/org/app/releases/download/v3/setup.exe"},
 {"state":"uploaded","size":123,"name":"setup.exe","browser_download_url":"https://example.org/org/app/releases/download/v3/setup.exe"},
 {"state":"uploaded","size":123,"name":"setup.exe","browser_download_url":"https://github.com/org/other/releases/download/v3/setup.exe"},
 {"state":"uploaded","size":123,"name":"setup.exe.sig","browser_download_url":"https://github.com/org/app/releases/download/v3/setup.exe.sig"}]}`))
	if e != nil || len(p.Items) != 1 || p.Items[0].Size != "123" || p.Generated != "v3" {
		t.Fatal(p, e)
	}
}

func TestOfflineRelease(t *testing.T) {
	p := offlineRelease("ShareX/ShareX", "github_rate_limit")
	if len(p.Items) == 0 || p.Generated == "" || p.Reason != "github_rate_limit" {
		t.Fatal("missing offline release")
	}
	for _, item := range p.Items {
		if !strings.HasPrefix(item.URL, "https://github.com/ShareX/ShareX/releases/download/"+p.Generated+"/") {
			t.Fatal("invalid location")
		}
	}
	if len(offlineRelease("not/a-project", "github_unavailable").Items) > 0 {
		t.Fatal("mismatched publisher")
	}
}

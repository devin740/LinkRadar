package crawler

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/testdb"
	"net/url"
	"strings"
	"testing"
)

func TestAdditionalPublishers(t *testing.T) {
	for _, tc := range []struct{ raw, body, kind, part string }{
		{sysinternals, `<a href="/ZoomIt64.exe">good</a><a href="//bad.invalid/a.exe">x</a><a href="/a.exe?next=bad">x</a>`, "software", "ZoomIt64.exe"},
		{scumm, `<a href="https://downloads.scummvm.org/frs/extras/Example Game/g.zip">Example - Freeware CD Version</a><a href="https://downloads.scummvm.org/frs/extras/Game/y.zip">Subtitles</a>`, "game", "Example%20Game/g.zip"},
		{pieces, `[{"title":"Example","filename":"Sound 1.mp3","isrc":"USUAN123"},{"title":"Bad","filename":"../x.mp3","isrc":"USUAN1"}]`, "music", "Sound%201.mp3"},
		{zimRoot + "ted/", `<a href="ted_mul_space_2026-03.zim"></a><a href="ted_mul_space_2026-07.zim"></a><a href="ted_mul_space_2026-08.zim.meta4"></a><a href="other_en_space_2026-09.zim"></a>`, "video", "space_2026-07.zim"},
		{zimRoot + "wikipedia/", `<a href="wikipedia_zh_all_maxi_2026-02.zim"></a><a href="../wikipedia_en_all_2026-01.zim"></a>`, "document", "zh_all_maxi_2026-02.zim"},
		{filmIndex + "1", `{"response":{"docs":[{"identifier":"Example","title":"Film","licenseurl":"https://creativecommons.org/publicdomain/mark/1.0/"},{"title":"Unknown","identifier":"Ignore","licenseurl":"https://example.org/publicdomain/"},{"identifier":"../../bad","title":"bad","licenseurl":"https://creativecommons.org/licenses/publicdomain/"}]}}`, "video", "details/Example"},
		{gameIndex, `[{"name":"demo","author":"alice","type":"game","title":"Game","release":1},{"name":"bad","author":"bob","type":"mod","title":"Mod","release":2}]`, "game", "alice/demo/"},
		{codeProducts, `{"products":[{"url":"https://vscode.download.prss.microsoft.com/dbazure/download/stable/5333c1dd678257d8b3d71cbd683e0923ad2d3d0d/VSCodeSetup-x64-1.151.1.exe"},{"url":"https://evil.invalid/run.exe"}]}`, "software", "VSCodeSetup-x64-1.151.1.exe"},
		{edgeProducts, `[{"Product":"Stable","Releases":[{"Artifacts":[{"Location":"https://packages.microsoft.com/yumrepos/edge/microsoft-edge-stable-134.0.0-1.x86_64.rpm"},{"Location":"https://evil.invalid/f.exe"}]}]}]`, "software", "x86_64.rpm"},
	} {
		u, _ := url.Parse(tc.raw)
		got, err := readCatalogue(u, []byte(tc.body))
		if err != nil || len(got.items) != 1 || !strings.HasSuffix(got.items[0].ItemKey, tc.part) || got.items[0].Meta.UpstreamType != "release:"+tc.kind {
			t.Errorf("%s %v %+v", tc.raw, err, got.items)
		}
	}
}

func TestBookBatchesAndLandingPages(t *testing.T) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	fmt.Fprintln(z, "Text#,Type,Issued,Title,Language,Authors,Subjects,LoCC,Bookshelves")
	for i := 1; i <= 241; i++ {
		fmt.Fprintf(z, "%d,Text,2020,\"Book, part\n%d\",\"zh, en\",Writer,,,\n", i, i)
	}
	z.Close()
	u, _ := url.Parse(pgBooks)
	a, err := readCatalogue(u, buf.Bytes())
	if err != nil || len(a.items) != 240 || a.nextOffset <= 0 {
		t.Fatal(len(a.items), err)
	}
	fast := catalogue{seen: map[string]bool{}}
	if err := fast.books(buf.Bytes(), 0, "zh", bookBatch); err != nil || len(fast.items) != 241 || fast.nextOffset != a.nextOffset {
		t.Fatal(err, len(fast.items), fast.nextOffset)
	}
	b, err := readCatalogueBatch(u, buf.Bytes(), a.nextOffset)
	if err != nil || len(b.items) != 1 || b.nextOffset != 0 || b.items[0].ItemKey != "https://www.gutenberg.org/ebooks/241" || len(b.items[0].Meta.Languages) != 2 {
		t.Fatal(err, b)
	}
	if _, err = readCatalogueBatch(u, buf.Bytes(), -2); err == nil {
		t.Fatal("invalid offset")
	}
	if _, err = readCatalogue(u, buf.Bytes()[:buf.Len()-2]); err == nil {
		t.Fatal("truncated gzip")
	}
	for _, bad := range []string{"https://www.gutenberg.org/ebooks/1?x=y", "https://archive.org/details/../abc", "https://content.luanti.org/packages/a/../"} {
		if v, err := linkid.Parse(bad); err == nil && linkid.IsLandingPage(v.Provider) {
			t.Fatal(bad)
		}
	}
}

func TestPublishedDistributionPriority(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	p := ingest.New(db, ingest.Options{AutoPublish: true})
	if e := p.ReloadRules(ctx); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct{ name, kind, want string }{
		{"Fedora-LXDE-Live-45-1.4.x86_64.iso", "software", "os-image"},
		{"ubuntu-24.04.5.1-desktop-amd64.iso", "software", "os-image"},
		{"debian-mac-13.8.0-amd64-netinst.iso", "software", "os-image"},
		{"vera-1.4a.tar.gz", "sourcecode", "source-archive"},
		{"ffmpeg-7.2.tar.xz", "sourcecode", "source-archive"},
		{"go1.25.5.linux-amd64.tar.gz", "software", "linux"},
		{"go1.25.5.netbsd-arm64.tar.gz", "software", "binary-archive"},
		{"app-x64.AppImage", "software", "linux"},
		{"Example-Setup.exe", "software", "windows"},
		{"ted_mul_3d-printing_2026-09.zim", "video", "talk"},
	} {
		l := catalogue{seen: map[string]bool{}}
		title := tc.name
		if tc.want == "talk" {
			title = "TED · 3d printing [mul]"
		}
		l.add("https://example.org/", "https://example.org/"+tc.name, title, tc.name, tc.kind)
		r, err := p.Ingest(ctx, l.items[0])
		if err != nil {
			t.Fatal(err)
		}
		var cat string
		if err = db.QueryRow(ctx, `select category from resources where id=$1`, r.ResourceID).Scan(&cat); err != nil || cat != tc.want {
			t.Errorf("%s got %s want %s %v", tc.name, cat, tc.want, err)
		}
	}
}

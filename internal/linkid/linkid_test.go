package linkid

import "testing"

func TestParseNetdisk(t *testing.T) {
	cases := []struct {
		raw, provider, id, code string
	}{
		{"https://pan.baidu.com/s/1AbC_d-9xY?pwd=ab12", Baidu, "1AbC_d-9xY", "ab12"},
		{"https://pan.baidu.com/share/init?surl=AbC_d-9xY", Baidu, "1AbC_d-9xY", ""},
		{"https://pan.quark.cn/s/28d3350c9155", Quark, "28d3350c9155", ""},
		{"https://www.aliyundrive.com/s/XyZ12345abc", Aliyun, "XyZ12345abc", ""},
		{"https://www.alipan.com/s/XyZ12345abc", Aliyun, "XyZ12345abc", ""},
		{"https://pan.xunlei.com/s/VP8_tTPvK-nAUXZ338Tyc8gyA1?pwd=49cp#", Xunlei, "VP8_tTPvK-nAUXZ338Tyc8gyA1", "49cp"},
		{"https://cloud.189.cn/t/meqm63AZBFbq（访问码：ab12）", Tianyi, "meqm63AZBFbq", "ab12"},
		{"https://115cdn.com/s/swabc123?password=x9y8", P115, "swabc123", "x9y8"},
		{"https://xiaodao.lanzout.com/b032dtnkhe", Lanzou, "b032dtnkhe", ""},
		{"https://drive.uc.cn/s/abc123def", UC, "abc123def", ""},
	}
	for _, c := range cases {
		l, err := Parse(c.raw)
		if err != nil {
			t.Fatalf("%s: %v", c.raw, err)
		}
		if l.Provider != c.provider || l.Identity != c.id || l.URLCode != c.code {
			t.Errorf("%s => %+v", c.raw, l)
		}
	}
	// Case of share ids is significant and must be preserved.
	a, _ := Parse("https://pan.baidu.com/s/1AbC")
	b, _ := Parse("https://pan.baidu.com/s/1abc")
	if a.Identity == b.Identity {
		t.Error("share id case must not be folded")
	}
	// Tracking params do not change identity.
	c1, _ := Parse("https://pan.quark.cn/s/28d3350c9155?entry=sjss&from=x")
	if c1.Identity != "28d3350c9155" {
		t.Error(c1)
	}
	if _, err := Parse("https://example.com/s/abc"); err == nil {
		t.Error("unknown host accepted")
	}
	if _, err := Parse("javascript:alert(1)"); err == nil {
		t.Error("javascript accepted")
	}
}

func TestMagnetNormalisation(t *testing.T) {
	hexURI := "magnet:?xt=urn:btih:C12FE1C06BBA254A9DC9F519B335AA7C1367A88A&dn=Foo&tr=udp%3A%2F%2Ftracker.example%3A80"
	b32URI := "magnet:?xt=urn:btih:YEX6DQDLXISUVHOJ6UM3GNNKPQJWPKEK&tr=udp://other:1337"
	l1, err := Parse(hexURI)
	if err != nil {
		t.Fatal(err)
	}
	l2, err := Parse(b32URI)
	if err != nil {
		t.Fatal(err)
	}
	if l1.Identity != l2.Identity || l1.Identity != "btih:c12fe1c06bba254a9dc9f519b335aa7c1367a88a" {
		t.Fatalf("identities differ: %s vs %s", l1.Identity, l2.Identity)
	}
	if l1.Magnet.DisplayName != "Foo" || len(l1.Magnet.Trackers) != 1 {
		t.Errorf("%+v", l1.Magnet)
	}
	v2 := "magnet:?xt=urn:btmh:1220caf1e1c30e81cb361b9ee167c4aa64228a7fa4fa9f6105232b28ad099f3a302e&dn=v2only"
	l3, err := Parse(v2)
	if err != nil {
		t.Fatal(err)
	}
	if l3.Magnet.Version != "v2" || l3.Identity[:5] != "btmh:" {
		t.Errorf("v2 handled as %+v", l3)
	}
	hy := "magnet:?xt=urn:btih:c12fe1c06bba254a9dc9f519b335aa7c1367a88a&xt=urn:btmh:1220caf1e1c30e81cb361b9ee167c4aa64228a7fa4fa9f6105232b28ad099f3a302e"
	l4, _ := Parse(hy)
	if l4.Magnet.Version != "hybrid" || l4.Identity != l1.Identity {
		t.Errorf("hybrid %+v", l4)
	}
	if _, err := Parse("magnet:?xt=urn:sha1:abc"); err == nil {
		t.Error("unsupported xt accepted")
	}
}

func TestExtractTextCodes(t *testing.T) {
	text := `链接：https://pan.baidu.com/s/1abcDEF 提取码：x7k2  夸克：https://pan.quark.cn/s/0a1b2c3d4e5f
	第二个百度 https://pan.baidu.com/s/1zzzz 密码: QQ99`
	fs := ExtractText(text)
	if len(fs) != 3 {
		t.Fatalf("got %d: %+v", len(fs), fs)
	}
	if fs[0].Code != "x7k2" || fs[1].Code != "" || fs[2].Code != "QQ99" {
		t.Errorf("codes wrong: %+v", fs)
	}
}

func TestParseMoreProviders(t *testing.T) {
	cases := []struct{ raw, provider, id, code string }{
		{"https://share.weiyun.com/AbCd1234", Weiyun, "AbCd1234", ""},
		{"https://www.jianguoyun.com/p/DXyZ12abc", Jianguo, "DXyZ12abc", ""},
		{"https://url.ctfile.com/f/123456-789012-abcdef?p=8899", Ctfile, "123456-789012-abcdef", "8899"},
		{"https://474b.com/f/123456-789012-abcdef", Ctfile, "123456-789012-abcdef", ""},
		{"https://www.wenshushu.cn/f/abc123xyz", Wenshushu, "abc123xyz", ""},
		{"https://cowtransfer.com/s/8f3a2b1c0d", Cowtrans, "8f3a2b1c0d", ""},
		{"https://www.feijipan.com/s/AbCdEf12", Feiji, "AbCdEf12", ""},
		{"https://pan.wo.cn/s/1A2b3C4d", Unicom, "1A2b3C4d", ""},
		{"https://1drv.ms/f/s!AkLmN0pQrStUv", OneDrive, "f/s!AkLmN0pQrStUv", ""},
		{"https://drive.google.com/file/d/1AbCdEfGhIjKlMnOp/view?usp=sharing", GDrive, "1AbCdEfGhIjKlMnOp", ""},
		{"https://drive.google.com/drive/folders/1ZyXwVuTsRqPoNm", GDrive, "1ZyXwVuTsRqPoNm", ""},
		{"https://mega.nz/folder/AbCdEfGh#KeyKeyKey123", Mega, "AbCdEfGh", ""},
		{"https://www.dropbox.com/scl/fi/abc123xyz/file.zip?rlkey=x", Dropbox, "abc123xyz", ""},
		{"ed2k://|file|Some.Movie.mkv|1234567890|0123456789ABCDEF0123456789ABCDEF|/", ED2K, "ed2k:0123456789abcdef0123456789abcdef", ""},
	}
	for _, c := range cases {
		l, err := Parse(c.raw)
		if err != nil {
			t.Errorf("%s: %v", c.raw, err)
			continue
		}
		if l.Provider != c.provider || l.Identity != c.id || l.URLCode != c.code {
			t.Errorf("%s => %+v", c.raw, l)
		}
		if ProviderNames[l.Provider] == "" {
			t.Errorf("no display name for %s", l.Provider)
		}
	}
	m, _ := Parse("https://mega.nz/folder/AbCdEfGh#KeyKeyKey123")
	if m.Canonical != "https://mega.nz/folder/AbCdEfGh#KeyKeyKey123" {
		t.Errorf("mega key dropped: %s", m.Canonical)
	}
	// found in free text, including ed2k
	got := ExtractText("下载：https://share.weiyun.com/AbCd1234 备用 https://pan.wo.cn/s/1A2b3C4d 电驴 ed2k://|file|a.mkv|100|0123456789ABCDEF0123456789ABCDEF|/ 完")
	if len(got) != 3 {
		t.Fatalf("ExtractText found %d: %+v", len(got), got)
	}
}

func TestDirectLinks(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://dl.example.com/tools/Setup-1.2.exe":         true,
		"https://www.example.com/files/game.part1.rar?id=3":  true,
		"https://example.com/book.azw3":                      true,
		"https://example.com/notice.pdf":                     false,
		"https://example.com/page.html":                      false,
		"https://example.com/x.iso?token=abc&expires=1":      true,
		"thunder://QUFodHRwczovL2V4YW1wbGUuY29tL2EuemlwWlo=": true,
	} {
		l, err := Parse(raw)
		if (err == nil) != ok {
			t.Errorf("%s: err=%v", raw, err)
			continue
		}
		if ok && l.Provider != Direct {
			t.Errorf("%s: provider %s", raw, l.Provider)
		}
	}
	a, _ := Parse("https://example.com/x.iso?token=abc&expires=1")
	b, _ := Parse("https://www.example.com/x.iso?token=zzz&expires=2")
	if a.Identity != b.Identity {
		t.Errorf("signed URLs of one file must share an identity: %s vs %s", a.Identity, b.Identity)
	}
}

package linkcheck

import (
	"context"
	"net/http"
	"testing"

	"github.com/devin740/LinkRadar/internal/fetch"
)

type fixture struct {
	resp *fetch.Response
	err  error
}

func (f fixture) Do(_ context.Context, u string, _ fetch.Options) (*fetch.Response, error) {
	if u == "https://drive-h.quark.cn/1/clouddrive/share/sharepage/token?pr=ucpro&fr=pc" {
		return &fetch.Response{Status: 200, Body: []byte(`{"code":0,"data":{"stoken":"test"}}`)}, nil
	}
	return f.resp, f.err
}

func TestProviderEvidence(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ kind, body, state string }{
		{"123", `{}`, Uncertain}, {"123", `{"code":0,"data":{}}`, Uncertain},
		{"123", `{"code":0,"data":{"HasPwd":true}}`, Locked}, {"123", `{"code":0,"data":{"HasPwd":false}}`, OK},
		{"123", `{"code":321,"message":"分享已过期"}`, Bad}, {"123", `{"code":99,"message":"系统维护"}`, Uncertain},
		{"quark", `{"code":0}`, Uncertain}, {"quark", `<html>login</html>`, Uncertain}, {"quark", `{"code":0,"data":{"list":[]}}`, Bad},
		{"quark", `{"code":0,"data":{"list":[{}]}}`, OK}, {"baidu", `{}`, Uncertain}, {"baidu", `{"errno":0}`, Uncertain},
		{"baidu", `{"errno":-7}`, Bad}, {"ali", `{"code":"ShareLink.PasswordRequired"}`, Locked}, {"ali", `{"code":"ShareLink.RateLimit"}`, Uncertain},
		{"189", `<error><code>Busy</code></error>`, Uncertain}, {"189", `{"shareId":12,"needAccessCode":1}`, Locked},
		{"uc", "欢迎使用分享服务", Uncertain},
	} {
		c := Checker{Fetch: fixture{resp: &fetch.Response{Status: 200, Body: []byte(tc.body)}}}
		var got Result
		switch tc.kind {
		case "123":
			got = c.pan123(ctx, "x")
		case "quark":
			got = c.quark(ctx, "x", "")
		case "baidu":
			got = c.baidu(ctx, "x", "")
		case "ali":
			got = c.aliyun(ctx, "x")
		case "189":
			got = c.tianyi(ctx, "x", "")
		case "uc":
			got = c.uc(ctx, "x")
		}
		if got.State != tc.state {
			t.Errorf("%s %s => %+v", tc.kind, tc.body, got)
		}
	}
	for _, status := range []int{200, 401, 403, 429, 503} {
		c := Checker{Fetch: fixture{resp: &fetch.Response{Status: status, Body: []byte(`{"code":0,"data":{"HasPwd":false}}`)}, err: &fetch.Error{Status: status, Kind: fetch.KindRestricted}}}
		if r := c.pan123(ctx, "x"); r.State != Uncertain || r.Status != status {
			t.Fatal(r)
		}
	}
}

func TestDirectEvidence(t *testing.T) {
	for _, tc := range []struct {
		status             int
		body, ct, cr, want string
	}{
		{206, "x", "application/zip", "bytes 0-0/10", OK}, {206, "", "application/zip", "bytes 0-0/10", Uncertain},
		{206, "x", "application/zip", "", Uncertain}, {200, "<html>login</html>", "application/octet-stream", "", Uncertain},
		{200, "{}", "application/json", "", Uncertain}, {410, "", "", "", Bad},
	} {
		c := Checker{Fetch: fixture{resp: &fetch.Response{Status: tc.status, Body: []byte(tc.body), ContentType: tc.ct, Header: http.Header{"Content-Range": {tc.cr}}}}}
		if got := c.direct(context.Background(), "file"); got.State != tc.want {
			t.Errorf("%+v: %+v", tc, got)
		}
	}
}

func TestI10I11Evidence(t *testing.T) {
	r := &fetch.Response{Status: 200, ContentType: "application/pdf", Body: []byte("<html>Login</html>")}
	c := &Checker{Fetch: fixture{resp: r}}
	u := "https://www.stat.go.jp/report.pdf"
	if c.Check(t.Context(), u, "").State == OK {
		t.Fatal("login accepted")
	}
	r.Body = []byte("%PDF-1.4")
	if c.Check(t.Context(), u, "").State != OK {
		t.Fatal("pdf rejected")
	}
	for _, u := range []string{"https://drive.google.com/file/d/123456789ABCDEF/view", "https://onedrive.live.com/?resid=ABC!123", "https://www.dropbox.com/scl/fi/123456789abc/test.pdf?rlkey=123demo", "https://mega.nz/file/12345678#fake"} {
		if c.Check(t.Context(), u, "").State != Unsupported {
			t.Error("unsupported share reported checked")
		}
	}
}

func TestDownloadEvidence(t *testing.T) {
	for _, s := range []string{"bytes 0-0/0", "bytes 0-2/9", "bytes 1-1/2", "bytes 0-0/garbage"} {
		if validRange(s, 1) {
			t.Error(s)
		}
	}
	for _, body := range []string{"<", " <form>login", `{"error":"denied"}`} {
		c := Checker{Fetch: fixture{resp: &fetch.Response{Status: 200, ContentType: "application/octet-stream", Body: []byte(body)}}}
		if c.direct(t.Context(), "file").State == OK {
			t.Errorf("accepted %q", body)
		}
	}
}

func TestKiwixMetadata(t *testing.T) {
	u := "https://lb.download.kiwix.org/zim/wikipedia/wikipedia_en_100_full_2026-11.zim.meta4"
	r := &fetch.Response{Status: 200, ContentType: "application/metalink4+xml", Body: []byte(`<?xml version="1.0"?><metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="archive.zim">`)}
	c := Checker{Fetch: fixture{resp: r}}
	if got := c.Check(t.Context(), u, ""); got.State != OK {
		t.Error(got)
	}
	r.Body = []byte("<html>login</html>")
	if c.Check(t.Context(), u, "").State == OK {
		t.Fatal("accepted login")
	}
}

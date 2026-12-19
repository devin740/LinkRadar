// Package linkcheck checks whether netdisk share links still work, by asking each netdisk's
// public share-information endpoint the same question its own share page asks. Results are:
//
//	ok        the share exists and lists files
//	bad       the share was removed, expired or is empty
//	locked    the share needs an extraction code (or the stored code is wrong)
//	uncertain the answer could not be read (rate limits, changed responses, network)
//
// A provider without a checker returns "unsupported"; links are never deleted by a check.
package linkcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/linkid"
)

const (
	OK          = "ok"
	Bad         = "bad"
	Locked      = "locked"
	Uncertain   = "uncertain"
	Unsupported = "unsupported"
)

// Version identifies the checker logic in check records.
const Version = "linkcheck-3"

// Supported lists the providers this package can check.
var Supported = map[string]bool{linkid.Baidu: true, linkid.Quark: true, linkid.Aliyun: true, linkid.UC: true, linkid.Tianyi: true, linkid.P123: true, linkid.Direct: true}

type Result struct {
	State   string `json:"state"`
	Summary string `json:"summary"`
	Status  int    `json:"http_status,omitempty"`
}

type Checker struct {
	Fetch interface {
		Do(context.Context, string, fetch.Options) (*fetch.Response, error)
	}
}

func (c *Checker) do(ctx context.Context, method, u string, body []byte, hdr map[string]string) (*fetch.Response, error) {
	h := http.Header{}
	h.Set("Accept", "application/json, text/plain, */*")
	h.Set("Accept-Language", "zh-CN,zh;q=0.9")
	for k, v := range hdr {
		h.Set(k, v)
	}
	resp, err := c.Fetch.Do(ctx, u, fetch.Options{Method: method, Body: body, Header: h, Timeout: 12 * time.Second,
		RequestInterval: 700 * time.Millisecond, MaxWait: 30 * time.Second, MaxBytes: 1 << 20})
	// Fetcher also returns the body on HTTP errors and on challenge pages.
	// These are not authoritative share metadata.
	if err != nil {
		return nil, err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return nil, &fetch.Error{Kind: fetch.KindRestricted, Status: resp.Status}
	}
	return resp, nil
}

// Check checks one share link (raw or canonical URL) with an optional extraction code.
func (c *Checker) Check(ctx context.Context, rawURL, code string) Result {
	l, err := linkid.Parse(rawURL)
	if err != nil {
		if u, e := url.Parse(rawURL); e == nil && linkid.AttachmentURL(u, "") {
			res, problem := c.Fetch.Do(ctx, rawURL, fetch.Options{Timeout: 15 * time.Second, NoRedirect: true, AllowedHosts: []string{u.Hostname()}, RequestInterval: 2 * time.Second, MaxBytes: 4096, ReadPrefix: true, Header: http.Header{"Range": {"bytes=0-1023"}}})
			if res != nil && (res.Status == 404 || res.Status == 410) {
				return Result{State: Bad, Summary: "文件不存在", Status: res.Status}
			}
			if problem != nil {
				return transportResult(problem)
			}
			if res != nil && linkid.AttachmentMatches(u, res.Status, res.Header, res.ContentType, res.Body) {
				return Result{State: OK, Summary: "文件可读取", Status: res.Status}
			}
			return Result{State: Uncertain, Summary: "未收到可确认的文件内容"}
		}
	}
	if err != nil {
		return Result{State: Uncertain, Summary: "无法解析分享地址"}
	}
	if code == "" {
		code = l.URLCode
	}
	switch l.Provider {
	case linkid.Aliyun:
		return c.aliyun(ctx, l.ShareID)
	case linkid.Quark:
		return c.quark(ctx, l.ShareID, code)
	case linkid.UC:
		return c.uc(ctx, l.Canonical)
	case linkid.Baidu:
		return c.baidu(ctx, l.ShareID, code)
	case linkid.Tianyi:
		return c.tianyi(ctx, l.ShareID, code)
	case linkid.P123:
		return c.pan123(ctx, l.ShareID)
	case linkid.Direct:
		return c.direct(ctx, l.Canonical)
	}
	return Result{State: Unsupported, Summary: "该平台暂不支持检查"}
}

func has(s string, words ...string) bool {
	s = strings.ToLower(s)
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// transport errors are "uncertain"; 403/429 and challenges become uncertain with a reason
func transportResult(err error) Result {
	var fe *fetch.Error
	if errors.As(err, &fe) {
		reason := "请求失败"
		switch fe.Kind {
		case fetch.KindLoginRequired:
			reason = "需要登录"
		case fetch.KindRestricted, fetch.KindRateLimited, fetch.KindThrottled:
			reason = "访问受限，稍后重试"
		}
		return Result{State: Uncertain, Summary: fmt.Sprintf("%s（HTTP %d, %s）", reason, fe.Status, fe.Kind), Status: fe.Status}
	}
	return Result{State: Uncertain, Summary: "请求失败"}
}

func unreadable(r *fetch.Response) Result {
	return Result{State: Uncertain, Summary: "响应格式异常，稍后重试", Status: r.Status}
}

func expired(s string) bool {
	return has(s, "sharenotfound", "shareinfonotfound", "filenotfound", "shareexpirederror", "shareauditnotpass", "分享不存在", "分享已失效", "分享已取消", "分享已过期", "链接已失效", "链接不存在", "文件已删除")
}

// ---------------- Aliyun Drive ----------------

func (c *Checker) aliyun(ctx context.Context, id string) Result {
	body, _ := json.Marshal(map[string]string{"share_id": id})
	resp, err := c.do(ctx, http.MethodPost, "https://api.aliyundrive.com/adrive/v3/share_link/get_share_by_anonymous?share_id="+url.QueryEscape(id), body,
		map[string]string{"Content-Type": "application/json", "Origin": "https://www.alipan.com", "Referer": "https://www.alipan.com/"})
	if resp == nil {
		return transportResult(err)
	}
	var r struct {
		ShareName  string `json:"share_name"`
		Code       string `json:"code"`
		Message    string `json:"message"`
		FileCount  *int   `json:"file_count"`
		ShareState string `json:"share_status"`
	}
	if json.Unmarshal(resp.Body, &r) != nil {
		return unreadable(resp)
	}
	switch {
	case has(r.Code, "password", "sharepwd", "passcode") || has(r.Message, "提取码", "访问码"):
		return Result{State: Locked, Summary: "需要提取码"}
	case r.Code != "" && (has(r.Code, "notfound.sharelink", "sharelinknotfound", "sharelink.cancel", "sharelink.expired", "sharelinkexpired") || expired(r.Message)):
		return Result{State: Bad, Summary: firstNonEmpty(r.Message, r.Code)}
	case r.Code != "":
		return Result{State: Uncertain, Summary: firstNonEmpty(r.Message, r.Code)}
	case r.ShareState != "" && has(r.ShareState, "forbidden", "cancel", "expired", "illegal", "invalid", "disabled"):
		return Result{State: Bad, Summary: "分享已失效"}
	case r.FileCount != nil && *r.FileCount == 0 && r.ShareName == "":
		return Result{State: Bad, Summary: "分享内容为空"}
	case r.ShareName != "" || r.FileCount != nil && *r.FileCount > 0:
		return Result{State: OK, Summary: "链接有效"}
	}
	return Result{State: Uncertain, Summary: firstNonEmpty(r.Message, fmt.Sprintf("HTTP %d", resp.Status)), Status: resp.Status}
}

// ---------------- Quark ----------------

func (c *Checker) quark(ctx context.Context, id, code string) Result {
	hdr := map[string]string{"Content-Type": "application/json", "Origin": "https://pan.quark.cn", "Referer": "https://pan.quark.cn/"}
	body, _ := json.Marshal(map[string]any{"pwd_id": id, "passcode": code, "support_visit_limit_private_share": true})
	resp, err := c.do(ctx, http.MethodPost, "https://drive-h.quark.cn/1/clouddrive/share/sharepage/token?pr=ucpro&fr=pc", body, hdr)
	if resp == nil {
		return transportResult(err)
	}
	var tok struct {
		Status  int    `json:"status"`
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Stoken string `json:"stoken"`
		} `json:"data"`
	}
	if json.Unmarshal(resp.Body, &tok) != nil {
		return unreadable(resp)
	}
	switch {
	case tok.Code == 41008 || tok.Code != 0 && has(tok.Message, "提取码", "密码"):
		return Result{State: Locked, Summary: "需要提取码"}
	case tok.Code == 41004 || tok.Code == 41010 || tok.Code == 41011 || tok.Code != 0 && has(tok.Message, "不存在", "失效", "违规", "过期", "取消"):
		return Result{State: Bad, Summary: firstNonEmpty(tok.Message, "分享已失效")}
	case tok.Code != 0:
		return Result{State: Uncertain, Summary: tok.Message}
	case tok.Data.Stoken == "":
		return Result{State: Uncertain, Summary: "未取得访问令牌"}
	}
	u := fmt.Sprintf("https://drive-pc.quark.cn/1/clouddrive/share/sharepage/detail?pwd_id=%s&stoken=%s&ver=2&pr=ucpro&_page=1&_size=20",
		url.QueryEscape(id), url.QueryEscape(tok.Data.Stoken))
	resp, err = c.do(ctx, http.MethodGet, u, nil, hdr)
	if resp == nil {
		return transportResult(err)
	}
	var det struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			List  []json.RawMessage `json:"list"`
			Share struct {
				Status           int  `json:"status"`
				PartialViolation bool `json:"partial_violation"`
			} `json:"share"`
			IsExpire bool `json:"is_expire"`
		} `json:"data"`
	}
	if json.Unmarshal(resp.Body, &det) != nil {
		return unreadable(resp)
	}
	sh := det.Data.Share
	switch {
	case det.Code != 0 && has(det.Message, "提取码", "密码"):
		return Result{State: Locked, Summary: det.Message}
	case det.Code != 0 && has(det.Message, "不存在", "失效", "违规", "过期", "取消"):
		return Result{State: Bad, Summary: det.Message}
	case det.Code != 0:
		return Result{State: Uncertain, Summary: det.Message}
	case det.Data.List == nil && !det.Data.IsExpire:
		return unreadable(resp)
	case len(det.Data.List) == 0 || det.Data.IsExpire:
		return Result{State: Bad, Summary: "分享已失效或文件列表为空"}
	case sh.Status == 3 && sh.PartialViolation:
		return Result{State: Bad, Summary: "分享因违规已失效"}
	case sh.Status > 1 && sh.Status != 3:
		return Result{State: Bad, Summary: fmt.Sprintf("分享已失效（状态 %d）", sh.Status)}
	case sh.PartialViolation:
		return Result{State: OK, Summary: "链接有效（部分文件违规）"}
	}
	return Result{State: OK, Summary: "链接有效"}
}

// ---------------- UC ----------------

func (c *Checker) uc(ctx context.Context, canonical string) Result {
	resp, err := c.do(ctx, http.MethodGet, canonical, nil, map[string]string{"Accept": "text/html"})
	if resp == nil {
		return transportResult(err)
	}
	t := string(resp.Body)
	switch {
	case expired(t):
		return Result{State: Bad, Summary: "分享已失效"}
	case has(t, "提取码", "访问码", "请输入密码"):
		return Result{State: Locked, Summary: "需要提取码"}
	case has(t, "文件大小", "保存到网盘", "转存到网盘") && has(t, "分享", "下载"):
		return Result{State: OK, Summary: "链接有效"}
	}
	return Result{State: Uncertain, Summary: "无法确认链接状态", Status: resp.Status}
}

// ---------------- Baidu ----------------

func (c *Checker) baidu(ctx context.Context, id, code string) Result {
	short := strings.TrimPrefix(id, "1") // share id "1xxxx" → surl "xxxx"
	ref := "https://pan.baidu.com/s/" + id
	hdr := map[string]string{"Referer": ref}
	if code != "" {
		form := url.Values{"pwd": {code}, "vcode": {""}, "vcode_str": {""}}.Encode()
		resp, err := c.do(ctx, http.MethodPost, "https://pan.baidu.com/share/verify?surl="+url.QueryEscape(short)+"&pwd="+url.QueryEscape(code),
			[]byte(form), map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Referer": ref})
		if resp == nil {
			return transportResult(err)
		}
		var v struct {
			Errno  *int   `json:"errno"`
			Errmsg string `json:"errmsg"`
			Randsk string `json:"randsk"`
		}
		if json.Unmarshal(resp.Body, &v) != nil || v.Errno == nil {
			return unreadable(resp)
		}
		switch *v.Errno {
		case 0:
			if v.Randsk == "" {
				return unreadable(resp)
			}
			hdr["Cookie"] = "BDCLND=" + v.Randsk
		case -9, -12:
			return Result{State: Locked, Summary: "提取码错误或缺失"}
		case -62:
			return Result{State: Uncertain, Summary: "需要验证码（请求过多）"}
		default:
			if *v.Errno == 105 || *v.Errno == -7 {
				return Result{State: Bad, Summary: "分享已失效"}
			}
			return Result{State: Uncertain, Summary: firstNonEmpty(v.Errmsg, fmt.Sprintf("errno %d", *v.Errno))}
		}
	}
	resp, err := c.do(ctx, http.MethodGet, "https://pan.baidu.com/share/list?web=1&page=1&num=20&order=time&desc=1&showempty=0&root=1&clienttype=0&shorturl="+url.QueryEscape(short), nil, hdr)
	if resp == nil {
		return transportResult(err)
	}
	var r struct {
		Errno  *int              `json:"errno"`
		Errmsg string            `json:"errmsg"`
		List   []json.RawMessage `json:"list"`
	}
	if json.Unmarshal(resp.Body, &r) != nil || r.Errno == nil {
		return unreadable(resp)
	}
	switch *r.Errno {
	case 0:
		if r.List == nil {
			return unreadable(resp)
		}
		if len(r.List) > 0 {
			return Result{State: OK, Summary: "链接有效"}
		}
		return Result{State: Bad, Summary: "分享内容为空"}
	case -9, -12:
		return Result{State: Locked, Summary: "需要提取码"}
	case -7, 105, 115, 117, 145:
		return Result{State: Bad, Summary: "分享已失效"}
	}
	return Result{State: Uncertain, Summary: firstNonEmpty(r.Errmsg, fmt.Sprintf("errno %d", *r.Errno))}
}

// ---------------- Tianyi (China Telecom) ----------------

func (c *Checker) tianyi(ctx context.Context, id, code string) Result {
	param := id
	if code != "" {
		param = id + "（访问码：" + code + "）"
	}
	q := url.Values{"noCache": {fmt.Sprintf("%f", rand.Float64())}, "shareCode": {param}}
	resp, err := c.do(ctx, http.MethodGet, "https://cloud.189.cn/api/open/share/getShareInfoByCodeV2.action?"+q.Encode(), nil,
		map[string]string{"Referer": "https://cloud.189.cn/web/share?code=" + id, "Sign-Type": "1", "Accept": "application/json;charset=UTF-8"})
	if resp == nil {
		return transportResult(err)
	}
	body := strings.TrimSpace(string(resp.Body))
	var j struct {
		ResCode    int    `json:"res_code"`
		ResMessage string `json:"res_message"`
		ErrorCode  string `json:"error_code"`
		FileName   string `json:"fileName"`
		NeedCode   int    `json:"needAccessCode"`
		ShareID    int64  `json:"shareId"`
	}
	if json.Unmarshal(resp.Body, &j) == nil && (j.ShareID > 0 || j.FileName != "" || j.ErrorCode != "" || j.ResMessage != "" || j.NeedCode == 1) {
		switch {
		case j.NeedCode == 1 || has(j.ResMessage+j.ErrorCode, "accesscode", "访问码", "提取码", "密码"):
			return Result{State: Locked, Summary: "需要访问码"}
		case expired(j.ResMessage + j.ErrorCode):
			return Result{State: Bad, Summary: firstNonEmpty(j.ResMessage, j.ErrorCode)}
		case j.ErrorCode != "" || j.ResCode != 0:
			return Result{State: Uncertain, Summary: firstNonEmpty(j.ResMessage, j.ErrorCode)}
		case j.ShareID > 0 || j.FileName != "":
			return Result{State: OK, Summary: "链接有效"}
		}
	}
	var x struct {
		XMLName  xml.Name
		ShareID  int64  `xml:"shareId"`
		FileName string `xml:"fileName"`
		NeedCode int    `xml:"needAccessCode"`
		Code     string `xml:"code"`
		Message  string `xml:"message"`
	}
	if xml.Unmarshal(resp.Body, &x) == nil {
		switch {
		case x.XMLName.Local == "shareVO" && x.NeedCode == 1:
			return Result{State: Locked, Summary: "需要访问码"}
		case x.XMLName.Local == "shareVO" && (x.ShareID > 0 || x.FileName != ""):
			return Result{State: OK, Summary: "链接有效"}
		case x.XMLName.Local == "error" && has(x.Code+x.Message, "accesscode", "访问码", "提取码"):
			return Result{State: Locked, Summary: "需要访问码"}
		case x.XMLName.Local == "error" && expired(x.Code+x.Message):
			return Result{State: Bad, Summary: firstNonEmpty(x.Message, x.Code)}
		}
	}
	if len(body) < 1024 && !strings.Contains(body, "<") && expired(body) {
		return Result{State: Bad, Summary: "分享已失效"}
	}
	return Result{State: Uncertain, Summary: "无法确认链接状态", Status: resp.Status}
}

// ---------------- 123 Pan ----------------

func (c *Checker) pan123(ctx context.Context, key string) Result {
	resp, err := c.do(ctx, http.MethodGet, "https://www.123pan.com/api/share/info?shareKey="+url.QueryEscape(key), nil, nil)
	if resp == nil {
		return transportResult(err)
	}
	var r struct {
		Code *int `json:"code"`
		Data struct {
			HasPwd    *bool  `json:"HasPwd"`
			ShareName string `json:"ShareName"`
		} `json:"data"`
		Message string `json:"message"`
	}
	if json.Unmarshal(resp.Body, &r) != nil || r.Code == nil {
		return unreadable(resp)
	}
	switch {
	case *r.Code != 0 && expired(r.Message):
		return Result{State: Bad, Summary: r.Message}
	case has(r.Message, "提取码", "访问码") || *r.Code == 0 && r.Data.HasPwd != nil && *r.Data.HasPwd:
		return Result{State: Locked, Summary: "需要提取码"}
	case *r.Code == 0 && (r.Data.HasPwd != nil || r.Data.ShareName != ""):
		return Result{State: OK, Summary: "链接有效"}
	}
	return Result{State: Uncertain, Summary: firstNonEmpty(r.Message, "无法确认分享状态"), Status: resp.Status}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// direct checks an ordinary download link with a bounded range request.
func (c *Checker) direct(ctx context.Context, u string) Result {
	resp, err := c.Fetch.Do(ctx, u, fetch.Options{Timeout: 20 * time.Second, MaxBytes: 4096, ReadPrefix: true, RequestInterval: 2 * time.Second,
		Header: map[string][]string{"Range": {"bytes=0-4095"}, "Accept-Encoding": {"identity"}, "Accept": {"*/*"}}})
	if resp != nil && (resp.Status == 404 || resp.Status == 410) {
		return Result{State: Bad, Summary: "文件不存在", Status: resp.Status}
	}
	if err != nil {
		return transportResult(err)
	}
	if resp == nil {
		return transportResult(nil)
	}
	ct := strings.ToLower(resp.ContentType)
	sniff := strings.ToLower(http.DetectContentType(resp.Body))
	body := bytes.TrimSpace(bytes.TrimPrefix(resp.Body, []byte{0xef, 0xbb, 0xbf}))
	if len(resp.Body) == 0 || (resp.Status != 200 && resp.Status != 206) || has(ct, "html", "json") || has(sniff, "html") {
		return unreadable(resp)
	}
	if resp.Status == 206 && !validRange(resp.Header.Get("Content-Range"), len(resp.Body)) {
		return unreadable(resp)
	}
	if linkid.KiwixMetalink(u) {
		// A readable descriptor is not proof of availability of its ZIM mirrors.
		d := xml.NewDecoder(bytes.NewReader(resp.Body))
		for {
			token, err := d.Token()
			if err != nil {
				return unreadable(resp)
			}
			if start, ok := token.(xml.StartElement); ok {
				if start.Name.Local != "metalink" || start.Name.Space != "urn:ietf:params:xml:ns:metalink" {
					return unreadable(resp)
				}
				return Result{State: OK, Summary: "Metalink 描述文件可读取", Status: resp.Status}
			}
		}
	}
	if has(ct, "xml") || has(sniff, "xml") || bytes.HasPrefix(body, []byte("<")) || json.Valid(body) && (body[0] == '{' || body[0] == '[') {
		return Result{State: Uncertain, Summary: "未收到可确认的文件内容", Status: resp.Status}
	}
	if linkid.ArxivPDF(u) && !bytes.HasPrefix(body, []byte("%PDF-")) {
		return unreadable(resp)
	}
	return Result{State: OK, Summary: "文件可读取", Status: resp.Status}
}

// The probe starts at zero. Reject truncated responses and impossible sizes.
func validRange(header string, n int) bool {
	value, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(header)), "bytes 0-")
	if !ok || n < 1 {
		return false
	}
	last, size, ok := strings.Cut(value, "/")
	end, err := strconv.ParseUint(last, 10, 64)
	if !ok || err != nil || end != uint64(n-1) {
		return false
	}
	if size == "*" {
		return true
	}
	total, err := strconv.ParseUint(size, 10, 64)
	return err == nil && total > end
}

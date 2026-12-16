package linkid

import (
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
)

func blockedAttachment(s string) bool {
	for _, bad := range []string{"privacy", "cookie", "policy", "terms", "login", "sign-in", "error", "隐私", "条款", "プライバシー", "利用規約"} {
		if strings.Contains(strings.ToLower(s), bad) {
			return true
		}
	}
	return false
}

func AttachmentURL(u *url.URL, label string) bool {
	if u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	switch u.Host {
	case "zenodo.org", "data.gov.uk", "www.data.gouv.fr", "www.e-stat.go.jp", "www.stat.go.jp", "www.gutenberg.org":
	default:
		return false
	}
	if blockedAttachment(label + " " + u.Path) {
		return false
	}
	ext := strings.ToLower(path.Ext(u.Path))
	switch ext {
	case "", ".pdf", ".csv", ".xlsx":
	default:
		return false
	}
	return true
}

// AttachmentMatches requires publisher URL, disposition, MIME and a file
// signature. Use the same rules during discovery and follow-up checks.
func AttachmentMatches(u *url.URL, status int, header http.Header, ct string, body []byte) bool {
	if !AttachmentURL(u, "") {
		return false
	}
	ext := strings.ToLower(path.Ext(u.Path))
	if (status != 200 && status != 206) || len(body) < 5 || (status == 206 && !strings.HasPrefix(header.Get("Content-Range"), "bytes 0-")) {
		return false
	}
	name := path.Base(u.Path)
	_, params, _ := mime.ParseMediaType(header.Get("Content-Disposition"))
	if n := params["filename"]; n != "" {
		if blockedAttachment(n) || path.Base(n) != n || ext != "" && ext != strings.ToLower(path.Ext(n)) {
			return false
		}
		name = n
	}
	if len(strings.TrimSuffix(name, path.Ext(name))) < 2 {
		return false
	}
	ct, _, _ = mime.ParseMediaType(ct)
	data := strings.TrimSpace(string(body))
	ok := false
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		ok = ct == "application/pdf" && strings.HasPrefix(data, "%PDF-")
	case ".xlsx":
		ok = ct == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" && strings.HasPrefix(data, "PK\x03\x04")
	case ".csv":
		ok = ct == "text/csv" && !strings.Contains(data, "<") && strings.ContainsAny(data, ",;") && strings.Contains(data, "\n")
	}
	return ok
}

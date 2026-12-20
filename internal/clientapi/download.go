package clientapi

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/devin740/LinkRadar/internal/backup"
)

// The native host streams to a file selected by the user. Neither archive
// bytes nor untrusted sample HTML are included in the WebView's response.
func (a *API) download(w http.ResponseWriter, r *http.Request, kind, name string) {
	missing := func() { http.NotFound(w, r) }
	if r.Method != "GET" || name == "" || strings.ContainsAny(name, "/\\\x00") {
		missing()
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/octet-stream")
	switch kind {
	case "backup":
		path, ok := backup.Path(name)
		if !ok {
			missing()
			return
		}
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() {
			missing()
			return
		}
		f, e := os.OpenInRoot(backup.Dir(), name)
		if e != nil {
			missing()
			return
		}
		defer f.Close()
		fi, e := f.Stat()
		if e != nil || !os.SameFile(info, fi) {
			missing()
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
		_, _ = io.Copy(w, f)
	case "sample":
		var body []byte
		id, err := strconv.ParseInt(name, 10, 64)
		if err != nil || id < 1 || a.Pool.QueryRow(r.Context(), "SELECT body FROM raw_samples WHERE id=$1", id).Scan(&body) != nil {
			missing()
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="sample-%d.txt"`, id))
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
	default:
		missing()
	}
}

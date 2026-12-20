package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/shop"
)

// Only these publishers can be queried from the download chooser. Requests
// never carry the paired-server token and are made only on explicit selection.
var publishers = map[string]string{
	"keepassxc": "keepassxreboot/keepassxc", "rustdesk": "rustdesk/rustdesk", "notepad": "notepad-plus-plus/notepad-plus-plus",
	"sharex": "ShareX/ShareX", "joplin": "laurent22/joplin", "syncthing": "syncthing/syncthing", "vscodium": "VSCodium/vscodium",
	"neovim": "neovim/neovim", "godot": "godotengine/godot", "freecad": "FreeCAD/FreeCAD",
}

func (s *Service) SoftwareRelease(ctx context.Context, key string) (wire.Page, error) {
	repo, ok := publishers[key]
	if !ok {
		return wire.Page{}, errors.New("未知项目")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return wire.Page{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "LinkRadar-Desktop/"+wire.Version)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return offlineRelease(repo, "github_unavailable"), nil
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests || (res.StatusCode == http.StatusForbidden && res.Header.Get("X-RateLimit-Remaining") == "0") {
		// Let the user visit the official release page without retrying against the limit.
		return offlineRelease(repo, "github_rate_limit"), nil
	}
	if res.StatusCode >= 500 {
		return offlineRelease(repo, "github_unavailable"), nil
	}
	if res.StatusCode != 200 {
		return wire.Page{}, fmt.Errorf("GitHub HTTP %d", res.StatusCode)
	}
	return parseRelease(repo, io.LimitReader(res.Body, 4<<20))
}

// Use only validated assets in the bundled snapshot. Never present these
// as a successful online check or replace a withdrawn release (404).
func offlineRelease(repo, reason string) wire.Page {
	out := wire.Page{Reason: reason, Message: "https://github.com/" + repo + "/releases/latest"}
	for _, a := range shop.Bundled {
		if a.Repo != repo {
			continue
		}
		for _, p := range a.Packages {
			if a.ValidAsset(p) {
				out.Generated = a.Version
				out.Items = append(out.Items, wire.Item{Title: p.File, Size: fmt.Sprint(p.Size), URL: p.URL, Info: p.Digest})
			}
		}
		break
	}
	return out
}

func parseRelease(repo string, r io.Reader) (wire.Page, error) {
	var data struct {
		Tag        string `json:"tag_name"`
		Draft      bool
		Prerelease bool
		Assets     []struct {
			Name, State string
			Size        int64
			URL         string `json:"browser_download_url"`
			Digest      string
		}
	}
	if json.NewDecoder(r).Decode(&data) != nil || data.Draft || data.Prerelease || data.Tag == "" || strings.ContainsAny(data.Tag, "/\\") || data.Tag == ".." || data.Tag == "." {
		return wire.Page{}, errors.New("版本不可用")
	}
	out := wire.Page{Generated: data.Tag}
	for _, a := range data.Assets {
		u, e := url.Parse(a.URL)
		if e != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/"+repo+"/releases/download/"+data.Tag+"/"+a.Name || strings.ContainsAny(a.Name, "/\\") || a.State != "uploaded" || a.Size <= 0 {
			continue
		}
		name := strings.ToLower(a.Name)
		for _, ext := range []string{".exe", ".msi", ".msix", ".zip", ".7z", ".dmg", ".pkg", ".deb", ".appimage", ".rpm", ".tar.gz", ".tar.xz", ".tar.bz2", ".apk", ".flatpak", ".tar.zst"} {
			if strings.HasSuffix(name, ext) {
				out.Items = append(out.Items, wire.Item{Title: a.Name, Size: fmt.Sprint(a.Size), URL: a.URL, Info: a.Digest})
				break
			}
		}
	}
	return out, nil
}

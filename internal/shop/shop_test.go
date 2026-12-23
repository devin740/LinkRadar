package shop

import (
	"strings"
	"testing"
)

func TestCatalog(t *testing.T) {
	if len(Bundled) < 50 {
		t.Fatal("empty or truncated catalog")
	}
	seen := map[string]bool{}
	for _, a := range Bundled {
		if seen[a.Repo] || a.Name == "" || a.Cat == "" || !license.MatchString(a.License) || len(a.Packages) == 0 {
			t.Fatal(a.Repo)
		}
		seen[a.Repo] = true
		for _, p := range a.Packages {
			os, arch := installer(p.File)
			if !a.ValidAsset(p) || os == "" || os != p.OS || arch != p.Arch || p.Digest != "" && !digest.MatchString(p.Digest) {
				t.Fatalf("%s %s", a.Repo, p.File)
			}
		}
	}
}
func TestAssetValidation(t *testing.T) {
	for _, file := range []string{"src.zip", "client-mac.dmg.sha256", "help.noarch.rpm", "debug.exe", "client-Windows-PDBs.zip", "alpine3.21.apk", "addon-linux-x64.zip", "client-cli.msi", "dbgsym-3.deb", "client-unsigned.dmg", "client.src.rpm"} {
		if os, _ := installer(file); os != "" {
			t.Errorf("accepted %s", file)
		}
	}
	a := App{Repo: "org/app", Name: "Editor", License: "MIT", Topics: []string{"desktop-app", "photo"}}
	file := "App-macOS-arm64.dmg"
	asset := Asset{URL: "https://github.com/org/app/releases/download/v1/" + file, Name: file, State: "uploaded", Size: 100}
	r := Release{Tag: "v1", Published: "2026-01-01T00:00:00Z", Assets: []Asset{asset, asset}}
	got, ok := Build(a, r)
	if !ok || len(got.Packages) != 1 || got.Cat != "design" || got.Packages[0].Arch != "ARM64" {
		t.Fatal(got)
	}
	for _, bad := range []string{"https://evil.test/", "https://github.com/other/app/", "https://github.com/org/app/../"} {
		p := got.Packages[0]
		p.URL = strings.Replace(p.URL, "https://github.com/org/app/", bad, 1)
		if got.ValidAsset(p) {
			t.Fatal(p.URL)
		}
	}
	r.Prerelease = true
	if _, ok = Build(a, r); ok {
		t.Fatal("prerelease")
	}
	r.Prerelease = false
	a.License = "NOASSERTION"
	if _, ok = Build(a, r); !ok {
		t.Fatal("missing SPDX must not hide a public release")
	}
}
func TestMultilingualClass(t *testing.T) {
	for title, want := range map[string]string{"多平台音乐播放器": "music", "動画エディター": "video", "gestor de archivos": "files", "Gestion de fichiers": "files", "Блокнот для заметок": "notes", "Desktop app SDK": "", "File sharing client": "files", "Developer library for games": ""} {
		if got := classify(App{Name: title}); got != want {
			t.Errorf("%s got %q want %q", title, got, want)
		}
	}
}

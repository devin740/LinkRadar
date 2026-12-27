package classify

import (
	"path"
	"regexp"
	"strings"
)

var (
	osMedia       = regexp.MustCompile(`(?i)^(?:gnu[ /-])?(?:[a-z]*linux(?:[ ._-]*mint)?|[a-z]*ubuntu|debian|alpine|almalinux|rocky|fedora|opensuse|kali|manjaro|centos|tails|void|lunar|freebsd|netbsd|openbsd|windows[ ._-]*(?:7|8|10|11|server)|raspios|proxmox|archlinux|redhat|rhel|mx-linux|kde-neon|elementaryos|truenas)(?:[ ._-]|$)`)
	linuxPkg      = regexp.MustCompile(`\.(?:deb|rpm|appimage|flatpak|flatpakref|snap|pkg\.tar\.(?:xz|zst))$`)
	tarball       = regexp.MustCompile(`\.(?:tgz|tbz2|txz|tar\.(?:gz|bz2|xz|zst))$`)
	linuxBuild    = regexp.MustCompile(`(?:^|[._-])linux[._-](?:amd64|x64|arm|aarch|386|x86|ppc|riscv|s390|mips|loong)|(?:^|[._-])(?:amd64|arm64|x86_64|aarch64)[._-]linux`)
	compressedDoc = regexp.MustCompile(`\.(?:ps|pdf|djvu|dvi|txt|documents|errata)\.(?:gz|xz|bz2|zst)$`)
	sourcePackage = regexp.MustCompile(`^(?:jpegsrc\.v\d+[a-z]?\.tar\.gz|jpegsr\d+[a-z]?\.zip|lua-all\.tar\.gz|lzma\d{3,5}\.7z)$`)
	macPackage    = regexp.MustCompile(`[-_.](?:mac|macos|darwin)(?:[-_.](?:x64|arm64|universal))?\.tar\.(?:xz|gz|bz2)$`)
	winPackage    = regexp.MustCompile(`^(?:7z\d{3,5}-extra\.7z|[a-z0-9_-]+dll\.zip)$`)
	sourcePreview = regexp.MustCompile(`^[a-z][a-z0-9+_.-]*[-_]v?\d+(?:\.\d+){1,4}(?:[-_.](?:rc|alpha|beta|test[s]?|pre|work|w|preview|dev)\d*)+\.(?:tgz|tar\.)`)
	srcBuild      = regexp.MustCompile(`(?:^|[-_.])(?:src|source|sources)(?:[-_.]|$)|^[a-z][a-z0-9+_.-]*[-_]v?[0-9]+(?:\.[0-9]+){1,4}(?:[a-z]|(?:rc|beta|alpha|p)[0-9]*)?\.(?:tgz|tar\.)`)
)

func distributionKind(in Input) string {
	typ := in.UpstreamType
	if typ == "release:software" && strings.HasPrefix(in.Description, "Flathub · ") {
		return "linux"
	}
	if typ == "release:video" && strings.HasPrefix(in.Title, "TED · ") && strings.Contains(in.Description, "ted_mul_") {
		return "talk"
	}
	if strings.HasPrefix(typ, "release:") && typ != "release:software" && typ != "release:sourcecode" {
		return ""
	}
	if typ == "" && len(in.Files) > 0 {
		allDoc, allWin, hasDLL := true, true, false
		for _, f := range in.Files {
			base := strings.ToLower(path.Base(f.Path))
			allDoc = allDoc && compressedDoc.MatchString(base)
			dll := winPackage.MatchString(base)
			hasDLL = hasDLL || dll
			allWin = allWin && (dll || strings.HasSuffix(base, "tool.zip"))
		}
		if hasDLL && allWin {
			return "windows"
		}
		if allDoc {
			return "document"
		}
	}
	if len(in.Files) > 1 {
		if (typ == "" || typ == "release:sourcecode") && sourceBundle(in.Files) {
			return "source-archive"
		}
		return ""
	}
	title := strings.ToLower(strings.TrimSpace(in.Title))
	name := title
	if len(in.Files) == 1 {
		name = strings.ToLower(path.Base(in.Files[0].Path))
	}
	name = strings.TrimSuffix(name, ".torrent")
	official := typ == "release:software" || typ == "release:sourcecode"
	if distributionImage.MatchString(name) && strings.HasSuffix(name, " iso") {
		return "os-image"
	}
	if strings.HasSuffix(name, ".iso") || strings.HasSuffix(name, ".img") || strings.HasSuffix(name, ".img.xz") {
		if official || osMedia.MatchString(name) || osMedia.MatchString(title) || strings.Contains(title, "系统镜像") {
			return "os-image"
		}
		return ""
	}
	if typ == "release:software" && strings.HasSuffix(name, ".zip") && (strings.HasPrefix(in.Title, "PuTTY ·") || strings.HasPrefix(in.Title, "SumatraPDF ·")) {
		return "windows"
	}
	if typ == "release:sourcecode" {
		return "source-archive"
	}
	if linuxPkg.MatchString(name) {
		if strings.HasSuffix(name, ".src.rpm") {
			return "source-archive"
		}
		return "linux"
	}
	// DOS assembler object bundles are precompiled binaries.
	if strings.HasSuffix(name, "dosaobj.zip") {
		return "binary-archive"
	}
	if sourcePackage.MatchString(name) {
		return "source-archive"
	}
	if macPackage.MatchString(name) {
		return "macos"
	}
	if winPackage.MatchString(name) {
		return "windows"
	}
	if !tarball.MatchString(name) && !strings.HasSuffix(name, ".zip") {
		return ""
	}
	if linuxBuild.MatchString(name) {
		return "linux"
	}
	if strings.HasPrefix(name, "sqlite-autoconf-") || strings.HasPrefix(name, "sqlite-src-") || strings.HasPrefix(name, "sqlite-amalgamation-") {
		return "source-archive"
	}
	if !tarball.MatchString(name) {
		return ""
	}
	if strings.Contains(name, "dataset") || strings.Contains(name, "backup") {
		return ""
	}
	if strings.Contains(name, "platformfs-") || strings.Contains(name, "-uboot-") {
		return "os-image"
	}
	if strings.HasPrefix(title, "code to ") || strings.Contains(title, "source code") || strings.Contains(title, "源代码") || strings.HasSuffix(title, "git repository") {
		return "source-archive"
	}
	if srcBuild.MatchString(name) || sourcePreview.MatchString(name) || official && (strings.HasPrefix(name, "python-") || strings.HasPrefix(name, "curl-")) {
		return "source-archive"
	}
	if official {
		return "binary-archive"
	}
	return ""
}

// Source directories often list one release in several compression formats
// next to its manuals. Require a versioned source archive and matching stems
// for every other file. A mixed collection is not a software release.
func sourceBundle(files []File) bool {
	var stem string
	for _, file := range files {
		name := strings.ToLower(path.Base(file.Path))
		if !tarball.MatchString(name) {
			continue
		}
		if distributionKind(Input{Title: name}) != "source-archive" {
			return false
		}
		base := tarball.ReplaceAllString(name, "")
		if stem != "" && stem != base {
			return false
		}
		stem = base
	}
	if stem == "" {
		return false
	}
	for _, file := range files {
		name := strings.ToLower(path.Base(file.Path))
		if tarball.MatchString(name) || name == stem+".zip" || name == stem+".7z" {
			continue
		}
		if !compressedDoc.MatchString(name) && !strings.HasSuffix(name, ".pdf") {
			return false
		}
		base, _, _ := strings.Cut(name, ".")
		if len(base) < 2 || (!strings.HasPrefix(stem, base+"-") && !strings.HasPrefix(stem, base+"_")) {
			return false
		}
	}
	return true
}

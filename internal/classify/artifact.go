package classify

import (
	"path"
	"regexp"
	"strings"
)

var (
	osMedia    = regexp.MustCompile(`(?i)^(?:gnu[ /-])?(?:[a-z]*linux(?:[ ._-]*mint)?|[a-z]*ubuntu|debian|alpine|almalinux|rocky|fedora|opensuse|kali|manjaro|centos|tails|void|lunar|freebsd|netbsd|openbsd|windows[ ._-]*(?:7|8|10|11|server)|raspios|proxmox|archlinux|redhat|rhel|mx-linux|kde-neon|elementaryos|truenas)(?:[ ._-]|$)`)
	linuxPkg   = regexp.MustCompile(`\.(?:deb|rpm|appimage|flatpak|flatpakref|snap|pkg\.tar\.(?:xz|zst))$`)
	tarball    = regexp.MustCompile(`\.(?:tgz|tbz2|txz|tar\.(?:gz|bz2|xz|zst))$`)
	linuxBuild = regexp.MustCompile(`(?:^|[._-])linux[._-](?:amd64|x64|arm|aarch|386|x86|ppc|riscv|s390|mips|loong)|(?:^|[._-])(?:amd64|arm64|x86_64|aarch64)[._-]linux`)
	srcBuild   = regexp.MustCompile(`(?:^|[-_.])(?:src|source|sources)(?:[-_.]|$)|^[a-z][a-z0-9+_.-]*[-_]v?[0-9]+(?:\.[0-9]+){1,4}(?:[a-z]|(?:rc|beta|alpha|p)[0-9]*)?\.(?:tgz|tar\.)`)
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
	if len(in.Files) > 1 {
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
	if srcBuild.MatchString(name) || official && (strings.HasPrefix(name, "python-") || strings.HasPrefix(name, "curl-")) {
		return "source-archive"
	}
	if official {
		return "binary-archive"
	}
	return ""
}

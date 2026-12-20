package crawler

import "strings"

const FOSSTorrentPage = "https://fosstorrents.com/"
const FOSSTorrentURL = FOSSTorrentPage + "feed/torrents.xml"

// These are publisher indexes, not search endpoints. Even on a cold start the
// worker can fetch a fixed URL and match its current links locally.
var releasePages = []struct{ terms, page string }{
	{"windows linux debian ubuntu archlinux fedora mint freebsd manjaro blender libreoffice krita gimp inkscape godot opensuse elementaryos popos tails zorin mxlinux 0ad mixxx", FOSSTorrentPage},
	{"windows python", "https://www.python.org/downloads/windows/"},
	{"windows 7zip", "https://www.7-zip.org/download.html"},
	{"windows sysinternals", "https://learn.microsoft.com/en-us/sysinternals/downloads/sysinternals-suite"},
	{"windows winrar rarlab", "https://www.rarlab.com/download.htm"},
	{"windows golang", "https://go.dev/dl/"},
	{"windows wireshark", "https://www.wireshark.org/download.html"},
	{"ubuntu", "https://releases.ubuntu.com/24.04/"},
	{"ubuntu", "https://mirrors.tuna.tsinghua.edu.cn/ubuntu-releases/24.04/"},
	{"ubuntu", "https://mirrors.ustc.edu.cn/ubuntu-releases/24.04/"},
	{"ubuntu", "https://mirrors.aliyun.com/ubuntu-releases/24.04/"},
	{"debian", "https://cdimage.debian.org/debian-cd/current/amd64/bt-cd/"},
	{"debian", "https://mirrors.tuna.tsinghua.edu.cn/debian-cd/current/amd64/bt-cd/"},
	{"archlinux", "https://archlinux.org/download/"},
	{"linuxmint", "https://www.linuxmint.com/torrents.php"},
	{"fedora", "https://torrent.fedoraproject.org/"},
	{"bigbuckbunny", "https://mirror.clarkson.edu/blender/demo/movies/BBB/"},
	{"sintel", "https://mirror.clarkson.edu/blender/demo/movies/"},
	{"tearsofsteel", "https://mirror.clarkson.edu/blender/demo/movies/ToS/"},
	{"bigbuckbunny", "https://download.blender.org/peach/bigbuckbunny_movies/"},
	{"sintel", "https://download.blender.org/durian/movies/"},
	{"tearsofsteel", "https://download.blender.org/demo/movies/ToS/"},
	{"blender", "https://download.blender.org/release/Blender4.5/"},
	{"dataset academic", "https://academictorrents.com/browse.php"},

	{"linux", "https://linuxtracker.org/"},
	{"concert", "https://bt.etree.org/"},
}

// ReleasePages returns at most one fixed page per host for a given topic.
// No part of the submitted text becomes a URL, parameter, or request header.
func ReleasePages(kw string) []string {
	key := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(kw))
	var pages []string
	for _, r := range releasePages {
		for _, term := range strings.Fields(r.terms) {
			if strings.Contains(key, term) {
				pages = append(pages, r.page)
				break
			}
		}
	}
	return pages
}

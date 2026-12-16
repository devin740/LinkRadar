package classify

import (
	"path"
	"regexp"
	"strings"
)

// Ignore sidecars and padding. A lone sample, subtitle or poster says little
// about a collection. Unknown payloads (including zip) still dilute the vote.
var sidecar = regexp.MustCompile("(?i)(^|/)(?:_+padding_file|\\.pad/|samples?/|sample[. _-]|thumbs\\.db|(?:cover|folder|poster|封面)\\.(?:jpe?g|png)|(?:readme|说明|必读)\\.)|\\.(?:srt|ass|ssa|vtt|nfo|md5|sfv|url|lnk|cue)$")
var buildLog = regexp.MustCompile(`(?i)\.log\.(?:gz|bz2|xz|zst)$`)
var episodeFile = regexp.MustCompile("(?i)(?:^|[^a-z0-9])s[0-9]{1,2}e[0-9]{1,3}\\b|第[0-9]{1,3}集")
var releaseFile = regexp.MustCompile("(?i)\\b(720p|1080p|2160p|web-?dl|bluray|remux|bdrip)\\b")
var lessonFile = regexp.MustCompile(`(?i)第\s*[0-9零一二三四五六七八九十百]{1,5}\s*[课讲]|\b(lesson|lecture|chapter)[- ._]*[0-9]+`)
var seasonEpisode = regexp.MustCompile(`(?i)(^|/)season[- .]*[0-9]{1,2}/(episode|ep|e)[- .]*[0-9]{1,3}\b`)

// A download link can have a generic label. Look through the container
// extension for a recognizable payload, without treating ZIP itself as a type.
var dataArchive = regexp.MustCompile(`(?i)(?:\.(?:sql|jsonl|ndjson|geojson|shp|gpkg|parquet|fasta|fastq|fits|hdf5|osm\.pbf)\.(?:gz|bz2|xz|zst|zip)|^ne_(?:10|50|110)m_[a-z0-9_-]+\.zip)$`)
var imageArchive = regexp.MustCompile(`(?i)(?:^|[-_. ])(?:amd64|x86[_-]64|i[3-6]86|aarch64|arm64|riscv64|ppc64le)(?:[-_. ][a-z0-9_-]+)*\.(?:iso|img|qcow2|vhdx?|vmdk)(?:\.(?:gz|xz|zip|zst))?$`)
var windowsArchive = regexp.MustCompile(`(?i)(?:^|[-_. ])(?:mingw(?:32|64|-w64\w*)|win(?:32|64|dows)[-_. ](?:amd64|x86[_-]64|x64|arm64|x86))(?:[-_. ][a-z0-9_.-]*)?\.(?:zip|7z|rar)$`)

var wikiDump = regexp.MustCompile(`(?i)^[a-z-]{2,18}wiki[a-z]*-(?:latest|\d{8})-.*\.(?:xml|json|txt)\.(?:gz|bz2|xz|zst)$`)
var distroArchive = regexp.MustCompile(`(?i)^(?:(?:[a-z0-9]*linux|kali|ubuntu|[a-z]*bsd|debian|fedora|alpine|linuxmint|opensuse|neon|void|manjaro|arch|gentoo)[-_.].*\.(?:iso|img|qcow2)(?:\.(?:xz|gz|zip))?|(?:alpine|void|archlinux|gentoo|debian|ubuntu)[-_.].*(?:rootfs|uboot|platformfs|minirootfs|armv\d|riscv64|aarch64|x86_64|amd64).*\.tar\.(?:xz|gz|zst)|(?:7z|lzma)\d{3,5}[-_a-z0-9.]*\.(?:7z|tar\.(?:xz|bz2)))$`)
var sourceArchive = regexp.MustCompile(`(?i)(?:[-_.](?:src|sources?)|^[a-z][\w+.-]{1,64}[-_](?:release[-_])?v?\d+(?:\.\d+){1,4}[a-z]?\.tar)\.(?:7z|zip|tar\.(?:gz|xz|bz2|zst)|gz|xz|bz2|zst)$`)
var nonSourceArchive = regexp.MustCompile(`(?i)(?:amd64|arm64|x86|linux|windows|macos|dataset|rootfs|binaries)`)
var audioBookArchive = regexp.MustCompile(`(?i)(?:^|[-_. ])(?:librivox|audiobook|m4b|vol\d+[-_].*?\d+kb[-_]mp3)(?:[-_. ].*)?\.(?:zip|7z|rar)$`)
var videoArchive = regexp.MustCompile(`(?i)\.(?:mp4|mkv|avi|webm|mov)\.(?:zip|7z|rar)$`)

type fileSummary struct {
	shares         map[string]float64
	representative string
	evidence       []Evidence
}

func analyzeFiles(files []File) fileSummary {
	var r fileSummary
	if len(files) == 0 {
		return r
	}
	r.shares = make(map[string]float64)
	var payload []File
	bySize := true
	var largest int64
	for _, f := range files {
		f.Path = strings.ReplaceAll(f.Path, "\\", "/")
		if f.Path == "" || sidecar.MatchString(f.Path) || buildLog.MatchString(f.Path) {
			continue
		}
		if f.Size <= 0 {
			bySize = false
		}
		if f.Size > largest || r.representative == "" {
			largest, r.representative = f.Size, path.Base(f.Path)
		}
		payload = append(payload, f)
	}
	// F-Droid and similar indexes publish matching binaries, source archives
	// and build logs. Require the same package + version, not just any APK.
	apks := map[string]bool{}
	for _, f := range payload {
		if ext(f.Path) == "apk" {
			apks[strings.TrimSuffix(f.Path, path.Ext(f.Path))] = true
		}
	}
	var paired float64
	var total, episodes, lessons, releases, videos float64
	var datasets, images, windows, sources, audiobooks float64
	for _, f := range payload {
		w := 1.0
		if bySize {
			w = float64(f.Size)
		}
		total += w
		if ext(f.Path) == "torrent" {
			f.Path = strings.TrimSuffix(f.Path, path.Ext(f.Path))
		}
		e := ext(f.Path)
		r.shares[e] += w
		switch e {
		case "zip", "gz", "bz2", "xz", "zst", "7z", "rar", "iso", "img", "qcow2", "vhd", "vhdx", "vmdk":
			name := path.Base(f.Path)
			switch {
			case dataArchive.MatchString(name) || wikiDump.MatchString(name):
				datasets += w
			case sourceArchive.MatchString(name) && !nonSourceArchive.MatchString(name):
				sources += w
				if base, ok := strings.CutSuffix(f.Path, "_src.tar.gz"); ok && apks[base] {
					paired += w
				}
			case audioBookArchive.MatchString(name):
				audiobooks += w
			case videoArchive.MatchString(name):
				videos += w
			case imageArchive.MatchString(name) || distroArchive.MatchString(name):
				images += w
			case windowsArchive.MatchString(name):
				windows += w
			}
		case "mp4", "mkv", "avi", "m4v", "webm", "mov", "m2ts", "rmvb", "flv", "wmv", "mpg", "mpeg", "m2v", "ogv", "3gp", "ts":
			n := strings.ReplaceAll(f.Path, "_", " ")
			// A .ts source tree can use the same folder naming conventions.
			// Demand a media marker before interpreting it as a transport stream.
			if e == "ts" && !releaseFile.MatchString(n) {
				continue
			}
			if len([]rune(strings.TrimSuffix(path.Base(n), path.Ext(n)))) >= 3 {
				videos += w
			}
			if episodeFile.MatchString(path.Base(n)) || seasonEpisode.MatchString(n) {
				episodes += w
			}
			if lessonFile.MatchString(n) {
				lessons += w
			}
			if releaseFile.MatchString(path.Base(n)) {
				releases += w
			}
		}
	}
	if total == 0 {
		return r
	}
	for e, w := range r.shares {
		r.shares[e] = w / total
	}
	add := func(cat, name string, weight float64) {
		r.evidence = append(r.evidence, Evidence{cat, "files", name, round(weight)})
	}
	// A majority must agree across formats. A named video is a weak fallback.
	// Structured episode and lesson numbers take priority.
	for _, g := range []struct{ cat, name, exts string }{
		{"lossless", "无损音频", "flac ape dsf dff alac"},
		{"music", "音频文件", "mp3 wav ogg oga opus m4a aac wma aiff ac3"},
		{"office-doc", "办公文件", "doc docx xls xlsx ods odt rtf pages numbers"},
		{"audiobook", "有声书", "m4b"},
		{"comic", "漫画包", "cbz cbr cb7"},
		{"book", "电子书", "epub mobi azw3 djvu fb2"},
		{"android", "Android 安装包", "apk xapk apks aab"},
		{"windows", "Windows 安装包", "exe msi msix appx"},
		{"macos", "macOS 安装包", "dmg pkg"},
		{"ios", "iOS 安装包", "ipa"},
		{"software", "Linux 安装包", "deb rpm appimage flatpak snap"},
		{"consolegame", "主机游戏", "nsp xci cia"},
		{"dataset", "数据文件", "parquet arrow hdf5 h5 jsonl ndjson geojson gpkg zim osm pbf nc fits"},
		{"font", "字体文件", "ttf otf woff woff2"},
		{"ppt", "演示文稿", "ppt pptx keynote"},
	} {
		var share float64
		for _, e := range strings.Fields(g.exts) {
			share += r.shares[e]
		}
		if share >= 0.65 {
			add(g.cat, g.name, share)
		}
	}
	switch {
	case paired > 0 && paired/total+r.shares["apk"] >= 0.65 && r.shares["apk"] < 0.65:
		add("android", "同版本安装包和源码", 1.3)
	case sources/total >= 0.65:
		add("sourcecode", "源码归档", 1.35)
	case audiobooks/total >= 0.65:
		add("audiobook", "有声书压缩包", 1.3)
	case datasets/total >= 0.65:
		add("dataset", "压缩数据文件", 1.25)
	case images/total >= 0.65:
		add("software", "系统架构与镜像格式", 1.25)
	case windows/total >= 0.65:
		add("windows", "Windows 发行包", 1.25)
	case lessons/total >= 0.6:
		add("course", "课程文件编号", 1.2)
	case episodes/total >= 0.6:
		add("tv", "季集文件编号", 0.95)
	case releases/total >= 0.6:
		add("video", "视频发布规格", 0.8)
	case videos/total >= 0.65:
		add("video", "视频文件", 0.75)
	}
	return r
}

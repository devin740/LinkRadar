package classify

import (
	"path"
	"regexp"
	"strings"
)

// Ignore sidecars and padding. A lone sample, subtitle or poster says little
// about a collection. Unknown payloads (including zip) still dilute the vote.
var sidecar = regexp.MustCompile("(?i)(^|/)(?:_+padding_file|\\.pad/|samples?/|thumbs\\.db|(?:cover|folder|poster|封面)\\.(?:jpe?g|png)|(?:readme|说明|必读)\\.)|\\.(?:srt|ass|ssa|vtt|nfo|md5|sfv|url|lnk|cue)$")
var mediaSample = regexp.MustCompile(`(?i)(?:^|/)sample[. _-].*\.(?:mkv|avi|mp4|mov|webm|wmv|mp3|flac)$|(?:^|/)sample\.(?:mkv|avi|mp4|mov|webm|wmv|mp3|flac)$`)
var buildLog = regexp.MustCompile(`(?i)\.log\.(?:gz|bz2|xz|zst)$`)
var episodeFile = regexp.MustCompile("(?i)(?:^|[^a-z0-9])s[0-9]{1,2}e[0-9]{1,3}\\b|第[0-9]{1,3}集")
var releaseFile = regexp.MustCompile("(?i)\\b(720p|1080p|2160p|web-?dl|bluray|remux|bdrip)\\b")
var lessonFile = regexp.MustCompile(`(?i)第\s*[0-9零一二三四五六七八九十百]{1,5}\s*[课讲]|\b(lesson|lecture|chapter)[- ._]*[0-9]+`)
var seasonEpisode = regexp.MustCompile(`(?i)(^|/)season[- .]*[0-9]{1,2}/(episode|ep|e)[- .]*[0-9]{1,3}\b`)

// A download link can have a generic label. Look through the container
// extension for a recognizable payload, without treating ZIP itself as a type.
var dataArchive = regexp.MustCompile(`(?i)(?:\.(?:sql|sqlite3?|jsonl|ndjson|csv|tsv|geojson|shp|gpkg|parquet|arrow|fasta|fastq|fits|hdf5|osm\.pbf)\.(?:gz|bz2|xz|zst|zip|7z)|^ne_(?:10|50|110)m_[a-z0-9_-]+\.zip)$`)
var imageArchive = regexp.MustCompile(`(?i)(?:^|[-_. ])(?:amd64|x86[_-]64|i[3-6]86|aarch64|arm64|riscv64|ppc64le)(?:[-_. ][a-z0-9_-]+)*\.(?:iso|img|qcow2|vhdx?|vmdk)(?:\.(?:gz|xz|zip|zst))?$`)
var windowsArchive = regexp.MustCompile(`(?i)(?:^|[-_. ])(?:mingw(?:32|64|-w64\w*)|win(?:32|64|dows)[-_. ](?:amd64|x86[_-]64|x64|arm64|x86))(?:[-_. ][a-z0-9_.-]*)?\.(?:zip|7z|rar)$`)

// Parse the project and payload independently. Only full text exports
// carry evidence for a work language. SQL tables and index shards do not.
var wikiDump = regexp.MustCompile(`(?i)^([a-z_-]{2,24})(?:wiki[a-z]*|wiktionary)-(?:latest|[0-9]{8})-([a-z0-9_.-]+)\.(?:gz|bz2|xz|zst|7z)$`)
var articleDump = regexp.MustCompile(`(?i)^pages-(?:articles(?:-multistream)?|meta-(?:current|history))[0-9]*\.xml(?:-p[0-9]+p[0-9]+)?$`)
var linuxPackage = regexp.MustCompile(`(?i)(?:\.pkg\.tar\.(?:xz|gz|zst)|[-_.]linux[-_.](?:x86_64|amd64|aarch64|arm64|x64)\.(?:tar\.(?:gz|xz)|zip))$`)

// WikiExport distinguishes an unknown filename from a recognized non-text dump.
func WikiExport(name string) (language string, ok bool) {
	if !strings.Contains(strings.ToLower(name), "wik") {
		return "", false
	}
	m := wikiDump.FindStringSubmatch(path.Base(name))
	if m == nil {
		return "", false
	}
	if len(m[1]) == 2 && articleDump.MatchString(m[2]) {
		return strings.ToLower(m[1]), true
	}
	return "", true
}

var distroArchive = regexp.MustCompile(`(?i)^(?:(?:[a-z0-9]*linux|kali|ubuntu|[a-z]*bsd|debian|fedora|alpine|linuxmint|opensuse|neon|void|manjaro|arch|gentoo)[-_.].*\.(?:iso|img|qcow2)(?:\.(?:xz|gz|zip))?|(?:alpine|void|archlinux|gentoo|debian|ubuntu)[-_.].*(?:rootfs|uboot|platformfs|minirootfs|armv\d|riscv64|aarch64|x86_64|amd64).*\.tar\.(?:xz|gz|zst)|(?:7z|lzma)\d{3,5}[-_a-z0-9.]*\.(?:7z|tar\.(?:xz|bz2)))$`)
var sourceArchive = regexp.MustCompile(`(?i)(?:[-_.](?:src|sources?)|^[a-z][\w+.-]{1,64}[-_](?:release[-_])?v?\d+(?:\.\d+){1,4}[a-z]?\.tar)\.(?:7z|zip|tar\.(?:gz|xz|bz2|zst)|gz|xz|bz2|zst)$`)
var nonSourceArchive = regexp.MustCompile(`(?i)(?:amd64|arm64|x86|linux|windows|macos|dataset|rootfs|binaries)`)
var audioBookArchive = regexp.MustCompile(`(?i)(?:^|[-_. ])(?:librivox|audiobook|m4b|vol\d+[-_].*?\d+kb[-_]mp3)(?:[-_. ].*)?\.(?:zip|7z|rar)$`)
var videoArchive = regexp.MustCompile(`(?i)\.(?:mp4|mkv|avi|webm|mov)\.(?:zip|7z|rar)$`)

// FileProfile stores measurements, never predicted categories or rule weights.
// The preview can be truncated while reclassification still sees the payload.
type FileProfile struct {
	PayloadCount   int                `json:"payload_count,omitempty"`
	Shares         map[string]float64 `json:"shares"`
	Representative string             `json:"representative,omitempty"`
	Total          float64            `json:"total"`
	Paired         float64            `json:"paired,omitempty"`
	Episodes       float64            `json:"episodes,omitempty"`
	Lessons        float64            `json:"lessons,omitempty"`
	Releases       float64            `json:"releases,omitempty"`
	Videos         float64            `json:"videos,omitempty"`
	Datasets       float64            `json:"datasets,omitempty"`
	Packages       float64            `json:"packages,omitempty"`
	Images         float64            `json:"images,omitempty"`
	Windows        float64            `json:"windows,omitempty"`
	Sources        float64            `json:"sources,omitempty"`
	Audiobooks     float64            `json:"audiobooks,omitempty"`
}

// VerifiedFiles receives sizes from a verified info dictionary. Zero-length
// placeholders are known empty, unlike absent sizes in other sources.
func VerifiedFiles(files []File) *FileProfile {
	p := analyzeFiles(files, true)
	// Keep the JSON bounded even with thousands of arbitrary suffixes.
	// Preserve all suffixes in ordinary releases. For pathological listings,
	// keep the original denominator, so rare types cannot inflate a majority.
	if len(p.Shares) <= 100 {
		return &p
	}
	for k, v := range p.Shares {
		if v < 0.01 {
			delete(p.Shares, k)
		}
	}
	return &p
}

func analyzeFiles(files []File, verified bool) FileProfile {
	var r FileProfile
	if len(files) == 0 {
		return r
	}
	r.Shares = make(map[string]float64)
	var payload []File
	bySize := true
	var largest int64
	for _, f := range files {
		f.Path = strings.ReplaceAll(f.Path, "\\", "/")
		if f.Path == "" || (verified && f.Size == 0) || sidecar.MatchString(f.Path) || mediaSample.MatchString(f.Path) || buildLog.MatchString(f.Path) {
			continue
		}
		if f.Size <= 0 {
			bySize = false
		}
		if f.Size > largest || r.Representative == "" {
			largest, r.Representative = f.Size, path.Base(f.Path)
		}
		payload = append(payload, f)
	}
	r.PayloadCount = len(payload)
	// F-Droid and similar indexes publish matching binaries, source archives
	// and build logs. Require the same package + version, not just any APK.
	apks := map[string]bool{}
	for _, f := range payload {
		if ext(f.Path) == "apk" {
			apks[strings.TrimSuffix(f.Path, path.Ext(f.Path))] = true
		}
	}
	for _, f := range payload {
		w := 1.0
		if bySize {
			w = float64(f.Size)
		}
		r.Total += w
		if ext(f.Path) == "torrent" {
			f.Path = strings.TrimSuffix(f.Path, path.Ext(f.Path))
		}
		e := ext(f.Path)
		r.Shares[e] += w
		switch e {
		case "zip", "gz", "bz2", "xz", "zst", "7z", "rar", "iso", "img", "qcow2", "vhd", "vhdx", "vmdk":
			name := path.Base(f.Path)
			switch {
			case dataArchive.MatchString(name) || wikiDump.MatchString(name):
				r.Datasets += w
			case linuxPackage.MatchString(name):
				r.Packages += w
			case sourceArchive.MatchString(name) && !nonSourceArchive.MatchString(name):
				r.Sources += w
				if base, ok := strings.CutSuffix(f.Path, "_src.tar.gz"); ok && apks[base] {
					r.Paired += w
				}
			case audioBookArchive.MatchString(name):
				r.Audiobooks += w
			case videoArchive.MatchString(name):
				r.Videos += w
			case imageArchive.MatchString(name) || distroArchive.MatchString(name):
				r.Images += w
			case windowsArchive.MatchString(name):
				r.Windows += w
			}
		case "mp4", "mkv", "avi", "m4v", "webm", "mov", "m2ts", "rmvb", "flv", "wmv", "mpg", "mpeg", "m2v", "asf", "mts", "vob", "divx", "ogv", "3gp", "ts":
			n := strings.ReplaceAll(f.Path, "_", " ")
			// A .ts source tree can use the same folder naming conventions.
			// Demand a media marker before interpreting it as a transport stream.
			if e == "ts" && !releaseFile.MatchString(n) {
				continue
			}
			if len([]rune(strings.TrimSuffix(path.Base(n), path.Ext(n)))) >= 3 {
				r.Videos += w
			}
			if episodeFile.MatchString(path.Base(n)) || seasonEpisode.MatchString(n) {
				r.Episodes += w
			}
			if lessonFile.MatchString(n) {
				r.Lessons += w
			}
			if releaseFile.MatchString(path.Base(n)) {
				r.Releases += w
			}
		}
	}
	if r.Total == 0 {
		return r
	}
	for e, w := range r.Shares {
		r.Shares[e] = w / r.Total
	}
	return r
}

func (r FileProfile) evidence() []Evidence {
	if r.Total <= 0 {
		return nil
	}
	var evidence []Evidence
	add := func(cat, name string, weight float64) {
		evidence = append(evidence, Evidence{cat, "files", name, round(weight)})
	}
	// A majority must agree across formats. A named video is a weak fallback.
	// Structured episode and lesson numbers take priority.
	for _, g := range []struct{ cat, name, exts string }{
		{"lossless", "无损音频", "flac ape dsf dff alac wv tak tta"},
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
		{"dataset", "数据文件", "parquet arrow hdf5 h5 jsonl ndjson geojson gpkg zim osm pbf nc fits sqlite sqlite3 duckdb orc avro tsv"},
		{"font", "字体文件", "ttf otf woff woff2 ttc cff"},
		{"material", "设计源文件", "psd psb sketch indd aep prproj blend glb gltf fbx stl"},
		{"ppt", "演示文稿", "ppt pptx keynote"},
	} {
		var share float64
		for _, e := range strings.Fields(g.exts) {
			share += r.Shares[e]
		}
		if share >= 0.65 {
			add(g.cat, g.name, share)
		}
	}
	switch {
	case r.Shares["ress"]+r.Shares["assets"] >= 0.65 && r.Shares["assets"] > 0 && r.Shares["exe"] > 0 && r.Shares["dll"] > 0:
		add("pcgame", "游戏数据与运行组件", 1.3)
	case r.Paired > 0 && r.Paired/r.Total+r.Shares["apk"] >= 0.65 && r.Shares["apk"] < 0.65:
		add("android", "同版本安装包和源码", 1.3)
	case r.Packages/r.Total >= 0.65:
		add("software", "Linux 软件包", 1.35)
	case r.Sources/r.Total >= 0.65:
		add("sourcecode", "源码归档", 1.35)
	case r.Audiobooks/r.Total >= 0.65:
		add("audiobook", "有声书压缩包", 1.3)
	case r.Datasets/r.Total >= 0.65:
		add("dataset", "压缩数据文件", 1.25)
	case r.Images/r.Total >= 0.65:
		add("software", "系统架构与镜像格式", 1.25)
	case r.Windows/r.Total >= 0.65:
		add("windows", "Windows 发行包", 1.25)
	case r.Lessons/r.Total >= 0.6:
		add("course", "课程文件编号", 1.2)
	case r.Episodes/r.Total >= 0.6:
		add("tv", "季集文件编号", 0.95)
	case r.Releases/r.Total >= 0.6:
		add("video", "视频发布规格", 0.8)
	case r.Videos/r.Total >= 0.65:
		add("video", "视频文件", 0.75)
	}
	return evidence
}

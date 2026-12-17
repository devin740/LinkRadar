package textsearch

import (
	"golang.org/x/text/unicode/norm"
	"regexp"
	"strings"
	"unicode"
)

// LocalDictionaryVersion is independent of the network planner. These rewrites
// never get sent to a remote service and never replace a literal or ID.
const LocalDictionaryVersion = 1

var regional = strings.NewReplacer(
	"开源", "開源", "笔记", "筆記", "软件", "軟體", "硬件", "硬體", "视频", "影片", "数据", "資料", "网络", "網路", "下载", "下載", "安装", "安裝",
	"人工智慧", "人工智能", "算法", "演算法", "信息", "資訊", "开发", "開發", "电子书", "電子書", "原始碼", "源代码",
)
var technical = strings.NewReplacer(
	"桌面版", " desktop ", "服务器版", " server ", "苹果芯片", " arm64 ", "苹果硅", " arm64 ", "简体中文", " simplified chinese ", "開放資料", " オープンデータ ",
	"машинное обучение", "machine learning", "набор данных", "dataset", "линукс", "linux", "питон", "python", "убунту", "ubuntu", "우분투", "ubuntu", "파이썬", "python",
	"机器学习", " machine learning ", "数据集", " dataset ", "機器學習", " machine learning ", "資料集", " dataset ", "aprendizaje automático", "machine learning", "conjunto de datos", "dataset",
	"머신러닝", "머신 러닝", "わがはいはねこである", "吾輩は猫である", "なつめそうせき", "夏目漱石",
)
var localWords = map[string]string{
	"x86_64": "amd64", "amd64": "x86_64", "x64": "amd64", "arm64": "aarch64", "aarch64": "arm64", "darwin": "macos", "macos": "darwin", "osx": "darwin",
	"москвы": "москва", "москве": "москва", "ученого": "учёного", "ученый": "учёный", "словаря": "словарь",
}
var dotted = regexp.MustCompile(`\bv?([0-9]{1,4}(?:\.[0-9]+){1,3})\b`)
var techWord = regexp.MustCompile(`[a-z0-9_а-яё]+`)

func alternative(s string) string {
	return techWord.ReplaceAllStringFunc(s, func(word string) string {
		if w := localWords[word]; w != "" {
			return w
		}
		return word
	})
}

// LocalForms expands components, never the negative side of an expression.
func LocalForms(s string) []string {
	s = Normalize(s)
	if len(s) > 384 || strings.ContainsAny(s, `":/@`) {
		return nil
	}
	t := strings.TrimSpace(technical.Replace(s))
	out := []string{regional.Replace(s), t, alternative(t), strings.ReplaceAll(t, "macos", "darwin"), alternative(s), foldLetters(s)}
	if dotted.MatchString(s) {
		out = append(out, dotted.ReplaceAllString(s, "v$1"))
	}
	return out
}
func foldLetters(s string) string {
	for _, r := range s {
		if r > 127 && (unicode.In(r, unicode.Latin) || r == 'ё') {
			var b strings.Builder
			latin := false
			for _, c := range norm.NFD.String(strings.ReplaceAll(s, "ё", "е")) {
				if unicode.IsMark(c) {
					if latin {
						continue
					}
				} else {
					latin = unicode.In(c, unicode.Latin)
				}
				b.WriteRune(c)
			}
			return norm.NFC.String(b.String())
		}
	}
	return s
}

// Only one adjacent transposition of an alphabetic tool name, and only on
// local zero-hit fallback. Version numbers, filters and unknown words survive.
func ToolCorrection(s string) string {
	if len(s) > 100 || strings.ContainsAny(s, `":/@-`) {
		return ""
	}
	words := strings.Fields(Normalize(s))
	for i, w := range words {
		if len(w) < 6 || strings.Trim(w, "abcdefghijklmnopqrstuvwxyz") != "" {
			continue
		}
		for _, tool := range []string{"libreoffice", "obsidian", "inkscape", "firefox", "blender", "chromium", "python", "postgresql", "ffmpeg", "audacity", "calibre", "krita", "ripgrep"} {
			if len(tool) != len(w) || w == tool {
				continue
			}
			for j := 1; j < len(w); j++ {
				if tool[:j-1] == w[:j-1] && tool[j-1] == w[j] && tool[j] == w[j-1] && tool[j+1:] == w[j+1:] {
					words[i] = tool
					return strings.Join(words, " ")
				}
			}
		}
	}
	return ""
}
func Versions(s string) []string {
	var v []string
	// A filename separator is a word character to the regexp. Without
	// this normalization "tool_v1.2.34" yields the spurious version 2.34.
	s = strings.ReplaceAll(Normalize(s), "_", " ")
	for _, m := range dotted.FindAllStringSubmatch(s, 3) {
		v = append(v, strings.ReplaceAll(m[1], ".", "[.]"))
	}
	return v
}

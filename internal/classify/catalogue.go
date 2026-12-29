package classify

import (
	"regexp"
	"strings"
)

// MIT OCW slugs start with a department number. Use them only for this
// publisher, not for arbitrary numeric filenames or to guess a degree level.
var mitSubjects = map[string]string{
	"1": "工程技术", "2": "工程技术", "3": "工程技术", "4": "设计", "5": "自然科学", "6": "工程技术",
	"7": "自然科学", "8": "自然科学", "9": "自然科学", "10": "工程技术", "11": "人文社科", "12": "自然科学",
	"14": "经管理财", "15": "经管理财", "16": "工程技术", "17": "人文社科", "18": "数学", "20": "工程技术",
	"21a": "人文社科", "21f": "外语", "21g": "外语", "21h": "人文社科", "21l": "人文社科", "21m": "人文社科",
	"21w": "人文社科", "22": "工程技术", "24": "人文社科", "hst": "医学健康", "wgs": "人文社科", "sts": "人文社科",
	"esd": "工程技术", "cms": "人文社科", "mas": "设计",
}

var subjects = map[string]string{
	"经管理财": "course-business", "数学": "course-math", "工程技术": "course-engineering", "人文社科": "course-humanities",
	"自然科学": "course-science", "编程开发": "programming", "人工智能": "programming", "医学健康": "course-health",
	"外语": "language", "设计": "course-design",
}

var goKit = regexp.MustCompile(`(?i)^go[0-9]+(?:[.][0-9]+){1,2}[.](?:[a-z0-9]+-[a-z0-9_]+|src)[.](?:tar[.]gz|pkg|msi|zip)$`)

func campus(in Input) (string, bool) {
	if in.UpstreamType != "release:course" {
		return "", false
	}
	if in.Description == "臺大開放式課程" || in.Description == "清華開放式課程" {
		return "", true
	}
	if strings.HasPrefix(in.Title, "MIT OpenCourseWare · ") {
		if slug, ok := strings.CutPrefix(in.Description, "MIT OpenCourseWare · "); ok {
			dept, _, _ := strings.Cut(slug, "-")
			return mitSubjects[dept], true
		}
	}
	return "", strings.HasPrefix(in.Title, "Open Yale Courses · ")
}

func publisherSubject(in Input) string {
	switch in.UpstreamType {
	case "release:course":
		dept, university := campus(in)
		tags := TagsFor(in, "course")
		if strings.HasPrefix(in.Description, "MIT OpenCourseWare · 6-") {
			for _, tag := range tags {
				if subjects[tag] == "programming" {
					return "programming"
				}
			}
		}
		for _, tag := range tags {
			if cat := subjects[tag]; cat != "" {
				return cat
			}
		}
		if strings.HasPrefix(in.Description, "Kiwix · wikiversity_") {
			return "course-self"
		}
		if university {
			if cat := subjects[dept]; cat != "" {
				return cat
			}
			return "course-university"
		}
	case "release:book":
		for _, tag := range TagsFor(in, "book") {
			switch tag {
			case "小说", "科幻", "悬疑推理", "言情", "武侠":
				return "novel"
			case "文学", "历史", "传记", "诗歌", "哲学", "宗教":
				return "literature"
			case "计算机":
				return "techbook"
			}
		}
	case "release:document":
		if strings.HasPrefix(in.Description, "World Bank · ") {
			return "report"
		}
	case "release:video":
		if strings.HasPrefix(in.Description, "Prelinger Archives · ") && documentaryTitle.MatchString(in.Title) {
			return "documentary"
		}
	}
	return ""
}

var documentaryTitle = regexp.MustCompile(`(?i)\b(?:documentary|newsreel|educational film|training film|travelogue)\b|纪录片|紀錄片|ドキュメンタリー|다큐멘터리|documentaire|documental\b|documentário|documentario|dokumentarfilm|документальный фильм|สารคดี`)

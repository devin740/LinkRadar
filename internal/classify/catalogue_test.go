package classify

import (
	"slices"
	"testing"
)

func TestPublisherSubjects(t *testing.T) {
	e := NewEngineWithTree(nil, BuiltinParents)
	for _, tc := range []struct{ title, desc, kind, category, tag string }{
		{"MIT OpenCourseWare · Econometrics", "MIT OpenCourseWare · 14-382-econometrics-spring-2017", "course", "course-business", "高等教育"},
		{"MIT OpenCourseWare · Introduction to Algorithms", "MIT OpenCourseWare · 6-006-introduction-to-algorithms · Undergraduate", "course", "programming", "大学本科"},
		{"MIT OpenCourseWare · Linear Algebra", "MIT OpenCourseWare · 18-06-linear-algebra · Graduate", "course", "course-math", "研究生"},
		{"Open Yale Courses · Fundamentals of Physics", "Open Yale Courses · physics", "course", "course-science", "自然科学"},
		{"演算法與資料結構", "", "course", "programming", "编程开发"},
		{"Introduction à la physique", "", "course", "course-science", "自然科学"},
		{"Historia de la filosofía", "", "course", "course-humanities", "人文社科"},
		{"Алгоритмы", "", "course", "programming", "编程开发"},
		{"Krita", "Flathub · Graphics · MIT", "software", "linux", "图像"},
		{"go1.9.1.linux-amd64.tar.gz", "Go SDK", "software", "linux", "开发"},
		{"go1.9.1.windows-amd64.msi", "Go SDK", "software", "windows", "开发"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			r := e.Classify(Input{Title: tc.title, Description: tc.desc, UpstreamType: "release:" + tc.kind})
			if r.Category != tc.category || !slices.Contains(r.Tags, tc.tag) {
				t.Fatalf("got %s %v, scores %v", r.Category, r.Tags, r.Scores)
			}
		})
	}
}

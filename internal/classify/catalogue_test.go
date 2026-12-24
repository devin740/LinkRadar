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
		{"阿Q正傳", "Project Gutenberg", "book", "novel", "小说"},
		{"故事新讀本", "", "book", "book", "儿童"},
		{"Kamoso · Kamoso 摄像头", "Flathub · AudioVideo", "software", "linux", "视频"},
		{"Hana · Hana 视频缩略图生成器", "Flathub · AudioVideo", "software", "linux", "视频"},
		{"城市規劃委員會年度統計資料", "", "dataset", "dataset", "城市规划"},
		{"渡輪航班時間表", "", "dataset", "dataset", "交通"},
		{"收入及工時統計數字", "", "dataset", "dataset", "经济"},
		{"市區停車場統計", "政府資料開放平臺 · Formats: CSV XLSX", "dataset", "dataset", "交通"},
		{"氣象觀測站", "", "dataset", "dataset", "环境"},
		{"公共図書館と教育", "", "dataset", "dataset", "教育"},
		{"Population census", "", "dataset", "dataset", "人口"},
		{"Blender 中文手册", "", "document", "document", "参考手册"},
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

func TestDatasetFacets(t *testing.T) {
	in := Input{UpstreamType: "release:dataset", Title: "醫院服務", Description: "政府資料開放平臺 · Formats: CSV XLSX EXE GEOJSON"}
	tags := TagsFor(in, "dataset")
	for _, tag := range []string{"医学健康", "CSV", "XLSX", "GeoJSON"} {
		if !slices.Contains(tags, tag) || DimensionOf("files", tag) == "" {
			t.Fatal(tag, tags)
		}
	}
	if slices.Contains(tags, "EXE") || slices.Contains(tags, "JSON") {
		t.Fatal(tags)
	}
	in.UpstreamType = ""
	if slices.Contains(TagsFor(in, "dataset"), "CSV") || slices.Contains(TagsFor(in, "material"), "医学健康") {
		t.Fatal("untrusted format or unrelated material")
	}
}

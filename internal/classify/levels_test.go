package classify

import (
	"slices"
	"testing"
)

func TestEducationAndTopicFacets(t *testing.T) {
	for _, tc := range [][3]string{
		{"幼儿园早教", "course", "学前教育"}, {"小学数学", "course", "小学"}, {"初中历史", "course", "初中"},
		{"高三物理", "course", "高中"}, {"大学微积分", "course", "大学本科"}, {"考研数学", "course", "研究生"},
		{"职业培训 电工", "course", "职业教育"}, {"Cooking classes", "course", "手工烹饪"},
		{"Primary school algebra", "course", "数学"}, {"中学校", "course", "初中"}, {"Poetry anthology", "book", "诗歌"},
	} {
		if got := TagsFor(Input{Title: tc[0]}, tc[1]); !slices.Contains(got, tc[2]) {
			t.Errorf("%s: want %s, got %v", tc[0], tc[2], got)
		}
	}
}

func TestCourseClassifier(t *testing.T) {
	e := testEngine()
	for _, title := range []string{"小学数学同步课程", "高三物理", "大学线性代数公开课", "硕士专业课", "木工培训", "Cooking lessons", "High school math"} {
		r := e.Classify(Input{Title: title})
		if r.Category != "course" && BuiltinParents[r.Category] != "course" {
			t.Errorf("%s -> %s", title, r.Category)
		}
	}
}

package classify

import "testing"

func TestPayloadClassification(t *testing.T) {
	e := testEngine()
	for _, tc := range []struct {
		want  string
		files []File
	}{
		{"lossless", []File{{"folder/one.flac", 800}, {"two.ape", 180}, {"poster.jpg", 10}, {"sample.mp4", 9999}, {"other.zip", 1}}},
		{"course", []File{{"Lesson 1.mp4", 200}, {"Lesson 2.mkv", 300}, {"手册.pdf", 50}}},
		{"tv", []File{{"folder/Show.S04E10.mkv", 0}, {"Show.S04E11.mkv", 0}, {"sub.srt", 0}}},
		{"dataset", []File{{"part-1.parquet", 70}, {"part-2.arrow", 20}, {"README.md", 300}}},
		{"android", []File{{"app.apk", 10}, {"other.xapk", 0}}},
		{Uncategorized, []File{{"source.zip", 0}, {"large.flac", 5000}}},
		{Uncategorized, []File{{"sample.1080p.mkv", 500}, {"movie.ass", 600}}},
	} {
		r := e.Classify(Input{Title: "Example", Files: tc.files})
		if r.Category != tc.want {
			t.Errorf("%v -> %s, want %s (%+v)", tc.files, r.Category, tc.want, r.Evidence)
		}
	}
	r := e.Classify(Input{Title: "Example S02E01", UpstreamType: "xxx", Files: []File{{"song.flac", 9}}})
	if !r.Adult || r.Category != "adult" {
		t.Errorf("explicit category lost: %+v", r)
	}
}
func TestSiteRulesNeverUseResourceVocabulary(t *testing.T) {
	e := NewSiteEngine([]Rule{{Category: "res-bt", Kind: "keyword", Pattern: "torrent", Weight: 1}}, nil)
	r := e.Classify(Input{Title: "Torrent S02E01 Ubuntu 24.04 4K BluRay", Files: []File{{"app.apk", 20}}})
	if r.Category != "res-bt" || len(r.Scores) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestPayloadFallback(t *testing.T) {
	e := testEngine()
	for _, tc := range []struct {
		in   Input
		want string
	}{
		{Input{Title: "Audit 2019.pdf"}, "document"},
		{Input{Title: "ABC.wv"}, "lossless"},
		{Input{Title: "archive.7z"}, Uncategorized},
		{Input{Title: "Export", Files: []File{{"build.exe", 100}, {"player.dll", 100}, {"a.assets", 100}, {"b.resS", 1000}}}, "pcgame"},
		{Input{Title: "Photos", Profile: VerifiedFiles([]File{{"1.jpg", 4}, {"2.png", 5}, {"3.webp", 6}, {"4.jpg", 7}, {"5.jpeg", 8}})}, "material"},
		{Input{Title: "Test", Profile: VerifiedFiles([]File{{"01.mp4", 333}, {"pic.gif", 7}})}, "video"},
		{Input{Title: "adult education.pdf"}, "course"},
		{Input{Title: "Archive sex-tape.mp4"}, "adult"},
	} {
		if r := e.Classify(tc.in); r.Category != tc.want {
			t.Errorf("%s: got %v want %s", tc.in.Title, r, tc.want)
		}
	}
}

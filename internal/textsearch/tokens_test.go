package textsearch

import (
	"slices"
	"testing"
)

func TestDocTokens(t *testing.T) {
	toks := DocTokens("流浪地球2 4K HDR 国语中字 S01E02")
	for _, want := range []string{"流", "流浪", "浪地", "地球", "球", "2", "4k", "hdr", "国语", "中字", "s01e02", "01", "02"} {
		if !slices.Contains(toks, want) {
			t.Errorf("missing %q in %v", want, toks)
		}
	}
}

func TestQuery(t *testing.T) {
	q := ParseQuery("流浪地球 Wander")
	if q.TSQuery() != `'流浪' & '浪地' & '地球' & 'wander':*` {
		t.Error(q.TSQuery())
	}
	if ParseQuery("剧").TSQuery() != `'剧'` {
		t.Error(ParseQuery("剧").TSQuery())
	}
	if ParseQuery("Ｐｙｔｈｏｎ教程").TSQuery() != `'python' & '教程'` {
		t.Error(ParseQuery("Ｐｙｔｈｏｎ教程").TSQuery())
	}
	if q := ParseQuery("'; drop table x; --"); q.TSQuery() != `'drop' & 'table' & 'x':*` {
		t.Error(q.TSQuery())
	}
	if !ParseQuery("  ***  ").Empty() {
		t.Error("expected empty")
	}
}

func TestReleaseTitleClosingPunctuationIsNotAnExclusion(t *testing.T) {
	for _, title := range []string{"4th ONE-MAN LIVE「UNITY - Our Resonance -」「thinkr」", "演奏会 -】特典", "Concert -- live"} {
		f := ParseFilters(title)
		if f.Advanced() || f.Keywords != title {
			t.Errorf("parsed title as filter: %+v", f)
		}
	}
	f := ParseFilters(`title -予告 -trailer -1080p -"short clip"`)
	if f.Keywords != "title" || !slices.Equal(f.Exclude, []string{"予告", "trailer", "1080p", "short clip"}) {
		t.Fatal(f)
	}
}

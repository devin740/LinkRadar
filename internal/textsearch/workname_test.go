package textsearch

import "testing"

func TestNameKeyKeepsWordsAcrossReleases(t *testing.T) {
	for _, pair := range [][2]string{{"There you all are！你们都在啊.m4a", "There Will Be Blood (2007)"}, {"The Office S02E03", "The Thing (1982)"}, {"There you are", "There"}} {
		if NameKey(pair[0]) == NameKey(pair[1]) {
			t.Fatalf("unrelated titles merged: %v", pair)
		}
	}
	for _, pair := range [][2]string{{"There.Will.Be.Blood.2007.1080p.mkv", "There Will Be Blood (2007)"}, {"[Release] The_Office_S02E03.mkv", "The Office S01E01"}, {"长安的荔枝[全集]", "长安的荔枝"}} {
		if k := NameKey(pair[0]); k == "" || k != NameKey(pair[1]) {
			t.Errorf("release mismatch for %v: %q / %q", pair, k, NameKey(pair[1]))
		}
	}
}

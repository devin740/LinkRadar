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

func TestHarvestTopic(t *testing.T) {
	for title, want := range map[string]string{
		"Pride and Prejudice (2005)": "Pride and Prejudice", "[HD] Big.Buck.Bunny.2008.1080p.mkv": "Big Buck Bunny",
		"Le_Petit_Prince.epub": "Le Petit Prince", "進撃の巨人 S02E03": "進撃の巨人", "한국어 강좌.mp4": "한국어 강좌",
		"Открытые данные": "Открытые данные", "ข้อมูลเปิด": "ข้อมูลเปิด", "某某第二季[更新至10集]": "某某",
		"The Hobbit — https://example.org/item": "", "The Hobbit password 1212": "", "abc@domain.org": "", "123456": "", "[高清] 1080p": "",
	} {
		if got := HarvestTopic(title); got != want {
			t.Errorf("%q: got %q want %q", title, got, want)
		}
	}
}

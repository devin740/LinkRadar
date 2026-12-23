package web

import "testing"

func TestLiveCategoryListingCount(t *testing.T) {
	group := &CategoryCount{Slug: "game", Count: 644, Children: []CategoryCount{{Slug: "pcgame", Count: 10}}}
	if got := categoryListingCount(group, "game", 1574); got.Count != 1574 {
		t.Fatal(got)
	}
	if got := categoryListingCount(group, "pcgame", 940); got.Count != 1574 || got.Children[0].Count != 940 {
		t.Fatal(got)
	}
	if group.Count != 644 || group.Children[0].Count != 10 {
		t.Fatal("mutated shared category counts")
	}
}

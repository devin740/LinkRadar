package crawler

import (
	"slices"
	"testing"
	"time"
)

func TestPreferredSchedulingPreservesInventory(t *testing.T) {
	now := time.Now()
	c := Config{PreferredLanguage: "en"}
	if !c.preferred("archive.org", "") || c.preferred("archive.org", "de") || !c.preferred("anything.test", "en-GB") || c.preferred("anything.com", "") {
		t.Fatal("wrong classification")
	}
	got, want := c.seedsAt(now), (Config{}).seedsAt(now)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatal("dropped languages")
	}
}

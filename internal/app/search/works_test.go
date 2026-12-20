package search

import (
	"strings"
	"testing"
)

func TestEditionBoundaries(t *testing.T) {
	a := workItem{title: "Treasure Island (version 5) · treasureisland 31 stevenson 64kb", source: "audio", lang: "en"}
	k, n, ch := a.identity()
	if k == "" || !ch || n != 31 {
		t.Fatal(k, n)
	}
	b := a
	b.title = strings.Replace(a.title, "31", "02", 1)
	if other, seq, _ := b.identity(); other != k || seq != 2 {
		t.Fatal(other)
	}
	for _, change := range []func(*workItem){
		func(w *workItem) { w.lang = "ja" }, func(w *workItem) { w.locked = true }, func(w *workItem) { w.source = "other" },
		func(w *workItem) { w.title = strings.Replace(w.title, "version 5", "version 2", 1) },
		func(w *workItem) { w.title = strings.Replace(w.title, "stevenson", "jones", 1) },
	} {
		c := b
		change(&c)
		if other, _, _ := c.identity(); other == k {
			t.Fatal(c)
		}
	}
	for _, title := range []string{"Island Chapter 3", "Island Chapter 4", "島 第5章"} {
		if k, _, _ := (workItem{title: title, source: "audio", lang: "en"}).identity(); k != "" {
			t.Fatal(k)
		}
	}
}

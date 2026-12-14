package worker

import "testing"

func TestSplitQuery(t *testing.T) {
	p := splitQuery("stars:100..199")
	if len(p) != 2 || p[0] != "stars:150..199" || p[1] != "stars:100..149" {
		t.Fatalf("%v", p)
	}
	p = splitQuery("stars:150..150")
	if len(p) != 1 || p[0][:len("stars:150..150 created:2008-01-01..")] != "stars:150..150 created:2008-01-01.." {
		t.Fatalf("%v", p)
	}
	p = splitQuery("stars:150..150 created:2020-01-01..2020-01-11")
	if len(p) != 2 || p[0] != "stars:150..150 created:2020-01-01..2020-01-06" || p[1] != "stars:150..150 created:2020-01-07..2020-01-11" {
		t.Fatalf("%v", p)
	}
	if splitQuery("stars:150..150 created:2020-01-01..2020-01-01") != nil {
		t.Fatal("single day cannot split")
	}
}

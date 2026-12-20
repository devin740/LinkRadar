package crawler

import "testing"

func TestDesktopLimits(t *testing.T) {
	for _, tc := range []struct{ in, want DesktopLimits }{
		{DesktopLimits{}, DesktopLimits{120, 4}},
		{DesktopLimits{500, 12}, DesktopLimits{500, 12}},
		{DesktopLimits{30000, 99}, DesktopLimits{3000, 32}},
	} {
		if got := tc.in.Effective(3000, 32); got != tc.want {
			t.Fatal(got)
		}
		if got := tc.in.Effective(40, 2); got != (DesktopLimits{40, 2}) {
			t.Fatal("operator limit ignored", got)
		}
	}
}

package settings

import "testing"

func TestDefaultTaglineUpgrade(t *testing.T) {
	for from, want := range map[string]string{"全网资源雷达，一搜即达": "资源雷达，一搜即达", "自用的资源雷达": "自用的资源雷达", "Custom": "Custom"} {
		v := Settings{Tagline: from}
		v.Normalize(Settings{})
		if v.Tagline != want {
			t.Fatal(from, v.Tagline)
		}
	}
}

package config

import "testing"

func TestPrivateByDefault(t *testing.T) {
	t.Setenv("DATABASE_URL", "unused")
	for _, tc := range []struct {
		demo, override string
		private        bool
	}{{"", "", true}, {"", "invalid", true}, {"true", "", false}, {"", "false", false}, {"", "true", true}} {
		t.Setenv("LR_DEMO_MODE", tc.demo)
		t.Setenv("LR_PRIVATE_MODE", tc.override)
		cfg, err := Load()
		if err != nil || cfg.PrivateMode != tc.private {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

package macos

import "testing"

func TestAllowsEachApp(t *testing.T) {
	for version, want := range map[string]bool{
		"13.0":    false,
		"26.6.1":  false,
		"27":      false,
		"27.2.1":  false,
		"27.3":    true,
		"27.3.1":  true,
		"27.10.2": true,
		"28.0":    true,
		"":        false,
		"unknown": false,
	} {
		if got := AllowsEachApp(version); got != want {
			t.Errorf("AllowsEachApp(%q) = %v, want %v", version, got, want)
		}
	}
}

package main

import "testing"

func TestOnWayland(t *testing.T) {
	for _, tt := range []struct {
		session, display string
		want             bool
	}{
		{"wayland", "", true},
		{"x11", "wayland-0", false},
		{"", "wayland-0", true},
		{"", "", false},
	} {
		env := map[string]string{"XDG_SESSION_TYPE": tt.session, "WAYLAND_DISPLAY": tt.display}
		if got := onWayland(func(key string) string { return env[key] }); got != tt.want {
			t.Errorf("session %q, display %q: %v", tt.session, tt.display, got)
		}
	}
}

package main

import (
	"sync/atomic"
	"testing"
)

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

// takenShortcut is the last shortcut the library took.
type takenShortcut struct{ globalShortcut }

func (k *takenShortcut) Register(shortcut globalShortcut) error {
	k.globalShortcut = shortcut
	return nil
}

func (*takenShortcut) Unregister(string) error { return nil }

func TestPressedOnce_CountsHeldKeysAsOnePress(t *testing.T) {
	taken := &takenShortcut{}
	up := make(chan struct{})
	var waitedFor atomic.Value
	held := &atomic.Int32{}
	once := pressedOnce{taken, func(keys string) { waitedFor.Store(keys); <-up }, held}
	presses := 0
	if err := once.Register(globalShortcut{keys: "Ctrl+Alt+Space", pressed: func() { presses++ }}); err != nil {
		t.Fatal(err)
	}

	for range 3 {
		taken.pressed()
	}

	if presses != 1 {
		t.Errorf("held keys counted as %d presses, want 1", presses)
	}
	if held.Load() != 1 {
		t.Errorf("%d shortcuts read as held, want 1", held.Load())
	}
	up <- struct{}{}
	waitFor(t, "the shortcut to read as released", func() bool { return held.Load() == 0 })
	waitFor(t, "a press after the release to count", func() bool {
		taken.pressed()
		return presses == 2
	})
	if waitedFor.Load() != "Ctrl+Alt+Space" {
		t.Errorf("waited for the release of %v", waitedFor.Load())
	}
	close(up)
}

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type fakeLoginEntry struct {
	fakeAutostart
	path string
}

func (f *fakeLoginEntry) Status() (application.AutostartStatus, error) {
	return application.AutostartStatus{Enabled: f.enabled, Path: f.path}, nil
}

func TestSystemAutostart_FollowsTheSwitchInTheLoginEntry(t *testing.T) {
	entry := &fakeLoginEntry{path: filepath.Join(t.TempDir(), "agnostic-companion.desktop")}
	login := systemAutostart(entry)
	if on, err := login.IsEnabled(); err != nil || on {
		t.Errorf("without an entry: on %v, %v; want off", on, err)
	}
	entry.enabled = true
	for text, want := range map[string]bool{
		"[Desktop Entry]\nExec=companion\n":                                                true,
		"[Desktop Entry]\nExec=companion\nX-GNOME-Autostart-enabled=true\nHidden=false\n":  true,
		"[Desktop Entry]\nExec=companion\nX-GNOME-Autostart-enabled=false\nHidden=false\n": false,
		"[Desktop Entry]\nExec=companion\nX-GNOME-Autostart-enabled=true\nHidden = true":   false,
	} {
		if err := os.WriteFile(entry.path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}

		if on, err := login.IsEnabled(); err != nil || on != want {
			t.Errorf("%q: on %v, %v; want %v", text, on, err, want)
		}
	}
	if err := os.Remove(entry.path); err != nil {
		t.Fatal(err)
	}
	if _, err := login.IsEnabled(); err == nil {
		t.Error("an entry that cannot be read gives no reason")
	}
}

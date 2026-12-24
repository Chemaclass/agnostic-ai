package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// loginEntry is the file that starts the companion at login.
type loginEntry interface {
	autostart
	Status() (application.AutostartStatus, error)
}

// switchedAutostart adds the switch inside the entry. Ubuntu's Startup
// Applications and Xfce turn an entry off there and leave the file.
type switchedAutostart struct{ loginEntry }

func systemAutostart(entry loginEntry) autostart { return switchedAutostart{entry} }

func (a switchedAutostart) IsEnabled() (bool, error) {
	status, err := a.Status()
	if err != nil || !status.Enabled {
		return false, err
	}
	entry, err := os.ReadFile(status.Path)
	if err != nil {
		return false, fmt.Errorf("read the login entry: %w", err)
	}
	for line := range strings.Lines(string(entry)) {
		key, value, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(key) + "=" + strings.TrimSpace(value) {
		case "X-GNOME-Autostart-enabled=false", "Hidden=true":
			return false, nil
		}
	}
	return true, nil
}

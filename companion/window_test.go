package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestFloating_LetsTabReachTheButtonsOnMacOS(t *testing.T) {
	options := floating(application.WebviewWindowOptions{})

	if options.Mac.WebviewPreferences.TabFocusesLinks != application.Enabled {
		t.Error("without the option, Tab skips every button while Keyboard navigation is off in System Settings, as it is by default")
	}
}

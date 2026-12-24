package main

import (
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// plasma is KDE's own shortcut service. It tells what KDE's portal
// leaves out or gets wrong.
type plasma struct{ bus sessionBus }

// call does not start the service: another desktop may have it installed.
func (p plasma) call(path dbus.ObjectPath, method string, args ...any) *dbus.Call {
	return p.bus.Object("org.kde.kglobalaccel", path).Call("org.kde."+method, dbus.FlagNoAutoStart, args...)
}

func (p plasma) ask(method string, args ...any) *dbus.Call {
	return p.call("/kglobalaccel", "KGlobalAccel."+method, args...)
}

// active reports whether the shortcuts stored for the companion work
// without a new question, as they do up to Plasma 6.5 once a session is
// open. On Plasma 6.3 every question opens System Settings.
func (p plasma) active() bool {
	var component dbus.ObjectPath
	var active bool
	return p.ask("getComponent", linuxAppID).Store(&component) == nil &&
		p.call(component, "kglobalaccel.Component.isActive").Store(&active) == nil && active
}

// correct returns which of wanted hold keys. The portal's answer names
// the wanted keys also when another app has them. Shortcuts under another
// name than the companion's are not in this service's list, so there the
// answer stands.
func (p plasma) correct(given givenShortcuts, wanted []globalShortcut) givenShortcuts {
	var component dbus.ObjectPath
	if p.ask("getComponent", linuxAppID).Store(&component) != nil {
		return given
	}
	corrected := givenShortcuts{}
	for _, one := range wanted {
		var keys []struct{ Codes []int32 }
		if p.ask("shortcutKeys", []string{linuxAppID, one.name(), "", ""}).Store(&keys) != nil {
			return given
		}
		corrected[one.name()] = errDesktopNoKeys
		// A shortcut without keys has one entry of zeros.
		for _, key := range keys {
			if len(key.Codes) > 0 && key.Codes[0] != 0 {
				corrected[one.name()] = nil
			}
		}
	}
	return corrected
}

// forgetNumbered frees the keys the companion held up to 0.106.0. It
// asked under the name of the terminal it was started from, with a number
// for a name and the keys as the text, such as "0" and "Alt+Ctrl+SPACE".
// Plasma keeps keys for a name until they are removed.
func (p plasma) forgetNumbered(wanted []globalShortcut) {
	var components [][]string
	if p.ask("allMainComponents").Store(&components) != nil {
		return
	}
	for _, component := range components {
		var actions [][]string
		if p.ask("allActionsForComponent", component).Store(&actions) != nil {
			continue
		}
		left := len(actions)
		for _, action := range actions {
			if len(action) != 4 || !numbered(action[1], action[3], wanted) {
				continue
			}
			var removed bool
			if p.ask("unregister", action[0], action[1]).Store(&removed) == nil && removed {
				left--
			}
		}
		if len(actions) > 0 && left == 0 {
			p.waitUntilDropped(component[0])
		}
	}
}

// waitUntilDropped waits until Plasma drops a component that lost its last
// shortcut. System Settings, which the next question opens, shows an error
// when one goes while it reads the list.
func (p plasma) waitUntilDropped(component string) {
	for range desktopTries {
		if p.ask("getComponent", component).Err != nil {
			return
		}
		time.Sleep(desktopPause)
	}
}

// numbered reports whether name is a number and text the keys of one of wanted.
func numbered(name, text string, wanted []globalShortcut) bool {
	sorted := func(keys string) []string {
		parts := strings.Split(strings.ToLower(keys), "+")
		slices.Sort(parts)
		return parts
	}
	return name != "" && strings.Trim(name, "0123456789") == "" && slices.ContainsFunc(wanted, func(one globalShortcut) bool {
		return slices.Equal(sorted(text), sorted(one.keys))
	})
}

package terminal

import "testing"

var (
	tabApps        = appTestValues(func(a app) (bool, bool) { ok := a.supportsTabs(); return ok, ok })
	tabScripts     = appTestValues(func(a app) (tabFocusScript, bool) { return a.focus, a.focus.open != nil })
	titleTabLines  = appTestValues(func(a app) ([]string, bool) { return a.title, a.title != nil })
	newTabLines    = appTestValues(func(a app) ([]string, bool) { return a.newTab, a.newTab != nil })
	typeInTabLines = appTestValues(func(a app) ([]string, bool) {
		return a.typeIn, a.typeIn != nil
	})
	tabNameReads  = appTestValues(func(a app) ([]string, bool) { return a.readNames, a.readNames != nil })
	noTabNameRead = appTestValues(func(a app) (string, bool) { return a.noTabNameRead, a.noTabNameRead != "" })
)

func appTestValues[T any](field func(app) (T, bool)) map[string]T {
	values := map[string]T{}
	for _, entry := range apps {
		if value, ok := field(entry); ok {
			values[entry.name] = value
		}
	}
	return values
}

func TestApps_HaveTheirDeclaredTabCapabilities(t *testing.T) {
	seen := map[string]bool{}
	for _, entry := range apps {
		if entry.name == "" || seen[entry.name] {
			t.Errorf("app name %q is empty or duplicated", entry.name)
		}
		seen[entry.name] = true
		if entry.focus.open != nil || entry.focus.match != nil || entry.focus.close != nil ||
			entry.title != nil || entry.newTab != nil || entry.typeIn != nil || entry.readNames != nil {
			if len(entry.focus.open) == 0 || len(entry.focus.match) == 0 || len(entry.focus.close) == 0 ||
				len(entry.title) == 0 || len(entry.newTab) == 0 || len(entry.typeIn) == 0 {
				t.Errorf("%s declares AppleScript tab control without every operation", entry.name)
			}
			if entry.readNames != nil && len(entry.readNames) == 0 {
				t.Errorf("%s declares a tab name read without a script", entry.name)
			}
		}
		if entry.supportsTabs() {
			read := CanReadTabNames(entry.name, "darwin") || CanReadTabNames(entry.name, "linux")
			if read == (entry.noTabNameRead != "") {
				t.Errorf("%s needs either a tab name reader or a reason it cannot read names", entry.name)
			}
		}
	}
}

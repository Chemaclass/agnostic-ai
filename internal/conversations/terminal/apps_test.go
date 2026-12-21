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

func TestBundleApp_NamesEachJetBrainsIDEByItsFullBundleName(t *testing.T) {
	for command, want := range map[string]string{
		"/Applications/PhpStorm.app/Contents/MacOS/phpstorm":                 "PhpStorm",
		"/Users/me/Applications/GoLand.app/Contents/MacOS/goland":            "GoLand",
		"/Applications/IntelliJ IDEA.app/Contents/MacOS/idea":                "IntelliJ IDEA",
		"/Applications/IntelliJ IDEA CE.app/Contents/MacOS/idea":             "IntelliJ IDEA CE",
		"/Applications/IntelliJ IDEA Ultimate.app/Contents/MacOS/idea":       "IntelliJ IDEA Ultimate",
		"/Applications/PyCharm CE.app/Contents/MacOS/pycharm":                "PyCharm CE",
		"/Applications/Android Studio.app/Contents/MacOS/studio":             "Android Studio",
		"/Users/me/Applications/RustRover.app/Contents/MacOS/rustrover":      "RustRover",
		"/Applications/WebStorm.app/Contents/MacOS/webstorm":                 "WebStorm",
		"/Applications/PyCharm.app/Contents/MacOS/pycharm":                   "PyCharm",
		"/Applications/RubyMine.app/Contents/MacOS/rubymine":                 "RubyMine",
		"/Applications/CLion.app/Contents/MacOS/clion":                       "CLion",
		"/Applications/Rider.app/Contents/MacOS/rider":                       "Rider",
		"/Applications/DataGrip.app/Contents/MacOS/datagrip":                 "DataGrip",
		"/Applications/PhpStorm 2026.3 EAP.app/Contents/MacOS/phpstorm":      "",
		"/Applications/Visual Studio Code.app/Contents/MacOS/Electron":       "VS Code",
		"/Applications/IntelliJ IDEA CE Helper.app/Contents/MacOS/something": "",
	} {
		name, ok := BundleApp(command)
		if name != want || ok != (want != "") {
			t.Errorf("BundleApp(%q) = %q, %v, want %q", command, name, ok, want)
			continue
		}
		if want == "" || want == "VS Code" {
			continue
		}
		editor, isEditor := EditorName(name)
		if !isEditor || editor != name || !JetBrainsIDE(editor) || lookupApp(name).supportsTabs() {
			t.Errorf("%s: editor %q (%v), JetBrains %v, tabs %v", name, editor, isEditor, JetBrainsIDE(editor), lookupApp(name).supportsTabs())
		}
	}
	if JetBrainsIDE("Visual Studio Code") {
		t.Error("VS Code is not a JetBrains IDE")
	}
}

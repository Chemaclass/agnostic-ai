package terminal

import "strings"

type tabFocusScript struct{ open, match, close []string }

type app struct {
	name                             string
	bundles, programs                []string
	editor                           string
	focus                            tabFocusScript
	title, newTab, typeIn, readNames []string
	noTabNameRead                    string
	darwin, linux                    commandTab
	// jetBrains marks a JetBrains IDE, which opens any folder that is not
	// one of its open projects as a new project window.
	jetBrains bool
}

var apps = [...]app{
	{
		name:    "Terminal",
		bundles: []string{"/Terminal.app/"},
		focus: tabFocusScript{
			open:  []string{`tell application "Terminal"`, "repeat with w in windows", "repeat with t in tabs of w", "if tty of t is (item 1 of argv) then"},
			match: []string{"set selected of t to true", "set index of w to 1"},
			close: []string{"end if", "end repeat", "end repeat", "end tell"},
		},
		title: []string{
			`tell application "Terminal"`,
			"repeat with w in windows",
			"repeat with t in tabs of w",
			"if tty of t is (item 1 of argv) then",
			"set custom title of t to (item 2 of argv)",
			`return "ok"`,
			"end if",
			"end repeat",
			"end repeat",
			"end tell",
			`return "missing"`,
		},
		newTab: []string{
			`tell application "Terminal"`,
			"do script in new tab (item 1 of argv)",
			"activate",
			"end tell",
		},
		typeIn: []string{
			// macOS holds the first event to System Events until the person allows it, and delivers it even when this
			// script has ended. A late Cmd+V would paste into the app then in front, so a harmless event goes first.
			"try",
			`tell application "System Events" to count processes`,
			// macOS translates the app's name in its error, so the script says which app was refused.
			"on error number -1743",
			`return "refused"`,
			"end try",
			`tell application "Terminal"`,
			"repeat with w in windows",
			"repeat with t in tabs of w",
			"if tty of t is (item 1 of argv) then",
			"set selected of t to true",
			"set index of w to 1",
			"activate",
			"delay 0.3",
			"repeat 20 times",
			"if frontmost then exit repeat",
			"delay 0.05",
			"end repeat",
			`if not frontmost then return "behind"`,
			`if tty of selected tab of front window is not (item 1 of argv) then return "behind"`,
			`if (item 3 of argv) is "set" then`,
			"tell current application to set the clipboard to (item 2 of argv)",
			"else",
			"try",
			"tell current application to set copied to (the clipboard as text)",
			"on error",
			`return "changed"`,
			"end try",
			"considering case",
			`if copied is not (item 2 of argv) then return "changed"`,
			"end considering",
			"end if",
			`tell application "System Events"`,
			`keystroke "v" using command down`,
			// Since macOS 27.3 a person picks the apps that another app may control. macOS drops the keys for any other
			// app without an error, and only a refused read of its windows tells.
			"try",
			`count windows of (first process whose bundle identifier is "com.apple.Terminal")`,
			"on error number refusal",
			`if refusal is -25211 then return "unread"`,
			"end try",
			"end tell",
			`return "ok"`,
			"end if",
			"end repeat",
			"end repeat",
			"end tell",
			`return "missing"`,
		},
		noTabNameRead: "a manual rename and a title the shell sets are not yet told apart on a real host",
	},
	{
		name:    "iTerm",
		bundles: []string{"/iTerm.app/", "/iTerm2/iTermServer-"},
		focus: tabFocusScript{
			open:  []string{`tell application "iTerm"`, "repeat with w in windows", "repeat with k in tabs of w", "repeat with t in sessions of k", "if tty of t is (item 1 of argv) then"},
			match: []string{"select t", "select k", "select w"},
			close: []string{"end if", "end repeat", "end repeat", "end repeat", "end tell"},
		},
		title: []string{
			`tell application "iTerm"`,
			"repeat with w in windows",
			"repeat with k in tabs of w",
			"repeat with t in sessions of k",
			"if tty of t is (item 1 of argv) then",
			"set name of t to (item 2 of argv)",
			`return "ok"`,
			"end if",
			"end repeat",
			"end repeat",
			"end repeat",
			"end tell",
			`return "missing"`,
		},
		newTab: []string{
			`tell application "iTerm"`,
			"if (count of windows) is 0 then",
			"set w to (create window with default profile)",
			"else",
			"set w to current window",
			"tell w to create tab with default profile",
			"end if",
			"tell current session of w to write text (item 1 of argv)",
			"activate",
			"end tell",
		},
		typeIn: []string{
			`tell application "iTerm"`,
			"repeat with w in windows",
			"repeat with k in tabs of w",
			"repeat with t in sessions of k",
			"if tty of t is (item 1 of argv) then",
			`tell t to write text ((character id 27) & "[200~" & (item 2 of argv) & (character id 27) & "[201~") without newline`,
			"select t",
			"select k",
			"select w",
			"activate",
			`return "ok"`,
			"end if",
			"end repeat",
			"end repeat",
			"end repeat",
			"end tell",
			`return "missing"`,
		},
		noTabNameRead: "which of the tab title and the session name a manual rename changes is not yet checked on a real host",
	},
	{
		name:    "Ghostty",
		bundles: []string{"/Ghostty.app/"},
		focus: tabFocusScript{
			open:  []string{`tell application "Ghostty"`, "repeat with t in terminals", "if tty of t is (item 1 of argv) then"},
			match: []string{"focus t"},
			close: []string{"end if", "end repeat", "end tell"},
		},
		title: []string{
			`tell application "Ghostty"`,
			"repeat with w in windows",
			"repeat with k in tabs of w",
			"repeat with t in terminals of k",
			"if tty of t is (item 1 of argv) then",
			"set name override of k to (item 2 of argv)",
			`return "ok"`,
			"end if",
			"end repeat",
			"end repeat",
			"end repeat",
			"end tell",
			`return "missing"`,
		},
		newTab: []string{
			`tell application "Ghostty"`,
			"if (count of windows) is 0 then",
			"set k to selected tab of (new window)",
			"else",
			"set k to new tab in front window",
			"end if",
			"set t to focused terminal of k",
			"input text (item 1 of argv) to t",
			`send key "enter" to t`,
			"focus t",
			"activate",
			"end tell",
		},
		typeIn: []string{
			`tell application "Ghostty"`,
			"repeat with t in terminals",
			"if tty of t is (item 1 of argv) then",
			"input text (item 2 of argv) to t",
			"focus t",
			"activate",
			`return "ok"`,
			"end if",
			"end repeat",
			"end tell",
			`return "missing"`,
		},
		readNames: []string{
			`if not (application "Ghostty" is running) then return ""`,
			"set rows to {}",
			`tell application "Ghostty"`,
			"repeat with w in windows",
			"repeat with k in tabs of w",
			"set ts to terminals of k",
			"set row to (count of ts) as text",
			"repeat with t in ts",
			"set y to tty of t",
			"if y is missing value then set y to \"\"",
			"set row to row & (character id 31) & y",
			"end repeat",
			"set o to name override of k",
			"if o is missing value then set o to \"\"",
			`if (o contains (character id 30)) or (o contains (character id 31)) then set o to ""`,
			"set row to row & (character id 31) & o",
			"set end of rows to row",
			"end repeat",
			"end repeat",
			"end tell",
			"set AppleScript's text item delimiters to (character id 30)",
			"if (count of rows) is 0 then return \"\"",
			"return (rows as text) & (character id 30)",
		},
	},
	{
		name:     "WezTerm",
		bundles:  []string{"/WezTerm.app/"},
		programs: []string{"wezterm-gui"},
		darwin:   weztermTab{run: run, runInput: runInput, path: func() (string, error) { return bundledCommand("WezTerm.app", "wezterm") }},
		linux:    weztermTab{run: run, runInput: runInput, path: func() (string, error) { return commandOnPath("wezterm") }, noRaising: true},
	},
	{
		name:     "kitty",
		bundles:  []string{"/kitty.app/"},
		programs: []string{"kitty"},
		darwin:   kittyTab{run: run, path: func() (string, error) { return bundledCommand("kitty.app", "kitty") }, socket: ownSocket, unwrapLogin: true},
		linux:    kittyTab{run: run, path: func() (string, error) { return commandOnPath("kitty") }, socket: ownSocket, noRaising: true},
	},
	{
		name:    "Warp",
		bundles: []string{"/Warp.app/"},
	},
	{
		name:    "Cursor",
		bundles: []string{"/Cursor.app/"},
		editor:  "Cursor",
	},
	{
		name:    "VS Code",
		bundles: []string{"/Visual Studio Code.app/"},
		editor:  "Visual Studio Code",
	},
	{
		name:    "Zed",
		bundles: []string{"/Zed.app/"},
		editor:  "Zed",
	},
	jetBrains("PhpStorm"),
	jetBrains("IntelliJ IDEA"),
	jetBrains("IntelliJ IDEA CE"),
	jetBrains("IntelliJ IDEA Ultimate"),
	jetBrains("WebStorm"),
	jetBrains("PyCharm"),
	jetBrains("PyCharm CE"),
	jetBrains("GoLand"),
	jetBrains("RubyMine"),
	jetBrains("CLion"),
	jetBrains("Rider"),
	jetBrains("DataGrip"),
	jetBrains("RustRover"),
	jetBrains("Android Studio"),
	{
		name:          "Konsole",
		programs:      []string{"konsole"},
		noTabNameRead: "a manual rename cannot yet be told apart from the tab title format",
		linux:         konsoleTab{run: run},
	},
	{
		name:     "GNOME Terminal",
		programs: []string{"gnome-terminal-server"},
	},
	{
		name:     "Ptyxis",
		programs: []string{"ptyxis-agent"},
	},
	{
		name:     "Alacritty",
		programs: []string{"alacritty"},
	},
	{
		name:     "foot",
		programs: []string{"foot"},
	},
	{
		name:     "xterm",
		programs: []string{"xterm"},
	},
	{
		name:     "Tilix",
		programs: []string{"tilix"},
	},
	{
		name:     "Xfce Terminal",
		programs: []string{"xfce4-terminal"},
	},
}

// jetBrains is a JetBrains IDE, found by its full bundle name so one
// name does not match another's bundle. Its terminal has no outside
// control.
func jetBrains(name string) app {
	return app{name: name, bundles: []string{"/" + name + ".app/"}, editor: name, jetBrains: true}
}

var appsByName, programApps = indexApps()

func indexApps() (map[string]*app, map[string]string) {
	names := make(map[string]*app, len(apps))
	programs := map[string]string{}
	for i := range apps {
		entry := &apps[i]
		names[entry.name] = entry
		for _, program := range entry.programs {
			programs[program] = entry.name
		}
	}
	return names, programs
}

var unknownApp app

func lookupApp(name string) *app {
	if entry := appsByName[name]; entry != nil {
		return entry
	}
	return &unknownApp
}

func BundleApp(command string) (string, bool) {
	entry, _, ok := bundleMatch(command)
	return entry.name, ok
}

// BundlePath is the path of the app bundle command runs from, such as
// /Applications/PhpStorm.app. It finds none when the app is known by a
// helper's path rather than its bundle.
func BundlePath(command string) (string, bool) {
	_, end, ok := bundleMatch(command)
	if !ok || !strings.HasSuffix(command[:end], ".app") {
		return "", false
	}
	return command[:end], true
}

// bundleMatch finds the app whose bundle command runs from, and where
// the bundle's path ends in command.
func bundleMatch(command string) (app, int, bool) {
	for _, entry := range apps {
		for _, fragment := range entry.bundles {
			if at := strings.Index(command, fragment); at >= 0 {
				return entry, at + len(fragment) - len("/"), true
			}
		}
	}
	return app{}, 0, false
}

func EditorName(name string) (string, bool) {
	editor := lookupApp(name).editor
	return editor, editor != ""
}

// JetBrainsIDE reports whether app is a JetBrains IDE: its name, as
// EditorName gives it, or the absolute path of its bundle, as
// BundlePath gives it.
func JetBrainsIDE(app string) bool {
	if strings.HasSuffix(app, ".app") {
		name, ok := BundleApp(app + "/")
		if !ok || !strings.HasPrefix(app, "/") {
			return false
		}
		app = name
	}
	for _, entry := range apps {
		if entry.editor == app {
			return entry.jetBrains
		}
	}
	return false
}

func (a *app) supportsTabs() bool {
	return a.focus.open != nil || a.darwin != nil || a.linux != nil
}

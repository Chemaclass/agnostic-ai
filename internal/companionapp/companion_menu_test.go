package companionapp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemCompanionMenuEntry_IsWhereALinuxDesktopLooks(t *testing.T) {
	for _, tt := range []struct{ goos, home, data, want string }{
		{"linux", "/home/ada", "", "/home/ada/.local/share/applications/org.wails.agnostic-ai_companion.desktop"},
		{"linux", "/home/ada", "/data", "/data/applications/org.wails.agnostic-ai_companion.desktop"},
		// The specification says to ignore a relative path.
		{"linux", "/home/ada", "data", "/home/ada/.local/share/applications/org.wails.agnostic-ai_companion.desktop"},
		{"linux", "", "", ""},
		{"darwin", "/Users/ada", "", ""},
		{"windows", `C:\Users\ada`, "", ""},
	} {
		env := map[string]string{"HOME": tt.home, "XDG_DATA_HOME": tt.data}
		if got := systemCompanionMenuEntry(tt.goos, func(key string) string { return env[key] }); got != tt.want {
			t.Errorf("%s, home %q, data %q: %q, want %q", tt.goos, tt.home, tt.data, got, tt.want)
		}
	}
}

func TestInstallCompanion_AddsItToTheAppMenuBeforeARunningOneStartsAgain(t *testing.T) {
	for name, tt := range map[string]struct {
		installed bool
		want      string
	}{
		"first install": {want: "✓ Installed %s\n✓ Added the companion to your app menu\nStart it with: agnostic-ai companion\n"},
		"over a running one": {
			installed: true,
			want:      "✓ Stopped the running companion\n✓ Installed %s\n✓ Added the companion to your app menu\n✓ Started it again\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			program := companionFile(dir, "linux")
			tools := builtTools(t)
			tools.menuEntry = filepath.Join(t.TempDir(), "share", "applications", "companion.desktop")
			if tt.installed {
				installedCompanion(t, dir, "linux")
				var asked int
				tools.quit = runsUntilAsked(&asked)
			}
			tools.start = func(string, []string) error {
				if _, err := os.Stat(tools.menuEntry); err != nil {
					t.Errorf("the companion started before the desktop knew it: %v", err)
				}
				return nil
			}
			var out bytes.Buffer

			if err := installCompanion(context.Background(), &out, false, tools, dir, companionBuild{goos: "linux", version: "1.2.3", revision: "abc123"}, nil); err != nil {
				t.Fatal(err)
			}

			if want := strings.ReplaceAll(tt.want, "%s", program); !strings.HasSuffix(out.String(), want) {
				t.Errorf("output:\n%s\nwant at its end:\n%s", out.String(), want)
			}
			icon := filepath.Join(filepath.Dir(program), "companion.png")
			want := `[Desktop Entry]
Type=Application
Name=Agnostic Companion
Comment=Shows the AI conversations that need you
Exec="` + strings.ReplaceAll(program, `\`, `\\\\`) + `"
Icon=` + strings.ReplaceAll(icon, `\`, `\\`) + `
Categories=Development;
`
			if got, err := os.ReadFile(tools.menuEntry); err != nil || string(got) != want {
				t.Errorf("entry: %v\n%s\nwant:\n%s", err, got, want)
			}
			if got, err := os.ReadFile(icon); err != nil || !bytes.Equal(got, companionIconPNG) {
				t.Errorf("the icon is not beside the program: %v", err)
			}
		})
	}
}

func TestInstallCompanion_AddsARenamedOneToTheAppMenu(t *testing.T) {
	dir := t.TempDir()
	writeCompanionFixture(t, legacyBareCompanionFile(dir, "linux"), "old companion")
	tools := builtTools(t)
	tools.menuEntry = filepath.Join(t.TempDir(), "companion.desktop")

	if err := installCompanion(context.Background(), io.Discard, false, tools, dir, companionBuild{goos: "linux", version: "1.2.3", revision: "abc123"}, nil); err != nil {
		t.Fatal(err)
	}

	want := `Exec="` + menuExecEscapes.Replace(companionFile(dir, "linux")) + `"`
	if got, err := os.ReadFile(tools.menuEntry); err != nil || !strings.Contains(string(got), want) {
		t.Errorf("entry: %v\n%s\nwant in it: %s", err, got, want)
	}
}

// The specification unescapes a value first, then the text in its quotes.
func TestMenuExecEscapes_KeepAPathWhole(t *testing.T) {
	got := menuExecEscapes.Replace("/a b/50% \"$x\" `y` \\z")

	if want := "/a b/50%% \\\\\"\\\\$x\\\\\" \\\\`y\\\\` \\\\\\\\z"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A Wayland desktop refuses shortcuts to a companion that asks under a
// name without an app entry.
func TestCompanionAppID_IsTheNameTheCompanionAsksWith(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "companion", "shortcuts_desktop.go"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `linuxAppID = "` + companionAppID + `"`; !strings.Contains(string(source), want) {
		t.Errorf("companion/shortcuts_desktop.go has no %s", want)
	}
}

func TestAddToAppMenu_KeepsAnEntryThePersonChanged(t *testing.T) {
	folder := t.TempDir()
	entry := filepath.Join(t.TempDir(), "companion.desktop")
	program := filepath.Join(folder, "companion")
	addToAppMenu(io.Discard, entry, program)
	text, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	hidden := string(text) + "NoDisplay=true\n"
	if err := os.WriteFile(entry, []byte(hidden), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer

	addToAppMenu(&out, entry, program)

	if got, err := os.ReadFile(entry); err != nil || string(got) != hidden || out.Len() != 0 {
		t.Errorf("%v, output %q, entry:\n%s", err, out.String(), got)
	}

	addToAppMenu(&out, entry, filepath.Join(folder, "moved", "..", "other"))
	if got, err := os.ReadFile(entry); err != nil || string(got) == hidden {
		t.Errorf("an entry that starts another program stayed (%v)", err)
	}
}

func TestAddToAppMenu_OnlyWarnsWhenItCannotWrite(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer

	addToAppMenu(&out, filepath.Join(file, "applications", "companion.desktop"), filepath.Join(t.TempDir(), "companion"))

	if !strings.HasPrefix(out.String(), "! Could not add the companion to your app menu: ") {
		t.Errorf("output %q", out.String())
	}
}

func TestUninstallCompanion_TakesItOutOfTheAppMenu(t *testing.T) {
	for _, installed := range []bool{true, false} {
		dir := t.TempDir()
		if installed {
			installedCompanion(t, dir, "linux")
		}
		tools := builtTools(t)
		tools.menuEntry = filepath.Join(t.TempDir(), "companion.desktop")
		if err := os.WriteFile(tools.menuEntry, []byte("[Desktop Entry]"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := uninstallCompanion(context.Background(), io.Discard, tools, dir, "linux", nil); err != nil {
			t.Fatal(err)
		}

		if _, err := os.Stat(tools.menuEntry); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("installed %v: the entry is still there (%v)", installed, err)
		}
	}
}

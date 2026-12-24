package companionapp

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
)

// companionAppID names the companion to a Linux desktop. The companion
// gives its windows the same ID and asks for its shortcuts with it.
const companionAppID = "org.wails.agnostic-ai_companion"

const companionMenuIcon = "companion.png"

// systemCompanionMenuEntry is where the desktop looks for the app entry
// of the companion; empty on systems that have none.
func systemCompanionMenuEntry(goos string, getenv func(string) string) string {
	if goos != "linux" {
		return ""
	}
	data := getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(getenv("HOME"), ".local", "share")
	}
	if !filepath.IsAbs(data) {
		return ""
	}
	return filepath.Join(data, "applications", companionAppID+".desktop")
}

// menuExecEscapes keeps a path whole inside the quotes of an app entry's
// command, which are read after the escapes every value has.
var menuExecEscapes = strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)

// addToAppMenu gives the desktop an app entry for the installed
// companion. A Wayland desktop gives shortcuts only to an app that has
// one. An entry that already starts this program stays as it is, since
// the person may have changed it. The companion works without one, so a
// failure is a warning.
func addToAppMenu(out io.Writer, entry, program string) {
	if entry == "" {
		return
	}
	icon := filepath.Join(filepath.Dir(program), companionMenuIcon)
	start := `Exec="` + menuExecEscapes.Replace(program) + `"`
	err := atomicfile.Replace(icon, companionIconPNG, 0o600)
	old, readErr := os.ReadFile(entry)
	if err == nil && readErr == nil && strings.Contains(string(old), start+"\n") {
		return
	}
	if err == nil {
		err = os.MkdirAll(filepath.Dir(entry), 0o700)
	}
	if err == nil {
		err = atomicfile.Replace(entry, fmt.Appendf(nil, `[Desktop Entry]
Type=Application
Name=%s
Comment=Shows the AI conversations that need you
%s
Icon=%s
Categories=Development;
`, companionAppName, start, strings.ReplaceAll(icon, `\`, `\\`)), 0o600)
	}
	if err != nil {
		_, _ = fmt.Fprintf(out, "! Could not add the companion to your app menu: %v\n", err)
		return
	}
	_, _ = fmt.Fprintln(out, "✓ Added the companion to your app menu")
}

func removeFromAppMenu(entry string) error {
	if entry == "" {
		return nil
	}
	if err := os.Remove(entry); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the companion from your app menu: %w", err)
	}
	return nil
}

package terminal

import (
	"path/filepath"
	"strings"
)

// terminalPrograms names the terminals outside a macOS app bundle, as
// on Linux, by the program that holds the shell.
var terminalPrograms = map[string]string{
	"wezterm-gui":           "WezTerm",
	"kitty":                 "kitty",
	"konsole":               "Konsole",
	"gnome-terminal-server": "GNOME Terminal",
	"ptyxis-agent":          "Ptyxis",
	"alacritty":             "Alacritty",
	"foot":                  "foot",
	"xterm":                 "xterm",
	"tilix":                 "Tilix",
	"xfce4-terminal":        "Xfce Terminal",
}

// Program is the name of the program ps names, or "" for one inside a
// macOS app bundle, whose path may hold spaces. Linux keeps the first 15
// characters of a name, so a longer one comes back whole; tmux renames
// its server "tmux: server".
func Program(command string) string {
	if strings.Contains(command, ".app/") {
		return ""
	}
	if filepath.Base(command) == "tmux" {
		return "tmux"
	}
	first, _, _ := strings.Cut(command, " ")
	program := strings.TrimSuffix(filepath.Base(first), ":")
	if len(program) == linuxNameLength {
		for name := range terminalPrograms {
			if strings.HasPrefix(name, program) {
				return name
			}
		}
	}
	return program
}

const linuxNameLength = 15

func ProgramApp(command string) (string, bool) {
	app, ok := terminalPrograms[Program(command)]
	return app, ok
}

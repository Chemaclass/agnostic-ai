package terminal

import (
	"path/filepath"
	"strings"
)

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
		for name := range programApps {
			if strings.HasPrefix(name, program) {
				return name
			}
		}
	}
	return program
}

const linuxNameLength = 15

func ProgramApp(command string) (string, bool) {
	app, ok := programApps[Program(command)]
	return app, ok
}

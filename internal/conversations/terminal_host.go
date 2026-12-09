package conversations

import (
	"errors"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

func LauncherHost() terminal.Host {
	return terminal.Host{
		Processes:    launcherProcesses,
		Environments: readEnvironments,
		EditorFolder: editorFolder,
		WebLink:      isSessionWebLink,
	}
}

func launcherProcesses() ([]terminal.Process, error) {
	table, err := (SystemProcesses{}).Table()
	if err != nil {
		return nil, err
	}
	processes := make([]terminal.Process, len(table))
	for i, process := range table {
		processes[i] = terminal.Process{PID: process.PID, PPID: process.PPID, TTY: process.TTY, Command: process.Command}
	}
	return processes, nil
}

func editorFolder(app, folder, home string) (string, bool) {
	userDir, ok := editorUserDirs[app]
	if !ok {
		return "", false
	}
	return enclosingWindowFolder(filepath.Join(home, "Library", "Application Support", userDir, "User", "globalStorage", "storage.json"), folder, home)
}

// readEnvironments reads the kept entries of each pid's environment, on
// a system with a reader.
func readEnvironments(pids []int) (map[int][]string, error) {
	if environmentReader == nil {
		return nil, errors.New(string(environmentUnsupported))
	}
	return environmentReader(pids)
}

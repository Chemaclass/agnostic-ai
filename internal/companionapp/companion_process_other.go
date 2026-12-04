//go:build !windows

package companionapp

import "github.com/chemaclass/agnostic-ai/internal/ownedprocess"

func ProcessRuns(pid int) bool {
	return ownedprocess.PIDAlive(pid)
}

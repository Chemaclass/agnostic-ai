//go:build !darwin && !linux

package main

import (
	"errors"
	"math"
)

func highestShellPID() int { return math.MaxInt }

// readProcessStarts cannot tell here, so every UntilEnd record stays
// until the shell leaves a live chat or the person asks again.
func readProcessStarts([]int) (map[int]string, error) {
	return nil, errors.New("process start times are not read on this system")
}

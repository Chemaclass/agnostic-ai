package conversations

import (
	"os"
	"path/filepath"
	"strconv"
)

// startedAtTick reports whether process pid started at tick, in clock
// ticks since boot. Its ps date moves when the clock is corrected.
func startedAtTick(pid int, tick string) bool {
	stat, err := os.ReadFile(filepath.Join(linuxProcRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	_, fields := splitLinuxStat(string(stat))
	return len(fields) > linuxStatStartTime && fields[linuxStatStartTime] == tick
}

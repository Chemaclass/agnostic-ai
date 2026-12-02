//go:build !darwin && !linux && !windows

package conversations

import "errors"

func readSystemProcessUsage(_ ProcessUsageSample) (ProcessUsageSample, error) {
	return ProcessUsageSample{}, errors.New("process CPU usage is unavailable on this system")
}

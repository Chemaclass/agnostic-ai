//go:build !darwin

package companionapp

import "runtime"

func machineArch() string { return runtime.GOARCH }

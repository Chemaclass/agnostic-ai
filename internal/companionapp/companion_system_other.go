//go:build !darwin

package companionapp

import "runtime"

func macOSVersion() string { return "" }

func machineArch() string { return runtime.GOARCH }

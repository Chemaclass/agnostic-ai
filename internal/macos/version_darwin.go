// Package macos tells which macOS this Mac runs.
package macos

import "golang.org/x/sys/unix"

// Version is this Mac's system version, such as "14.5"; empty elsewhere
// or when unknown.
func Version() string {
	version, err := unix.Sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	return version
}

//go:build !darwin

// Package macos tells which macOS this Mac runs.
package macos

// Version is this Mac's system version, such as "14.5"; empty elsewhere
// or when unknown.
func Version() string { return "" }

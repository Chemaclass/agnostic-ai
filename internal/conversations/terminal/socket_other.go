//go:build !darwin && !linux

package terminal

func ownSocket(string) bool { return false }

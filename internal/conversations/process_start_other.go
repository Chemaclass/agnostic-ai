//go:build !linux

package conversations

func startedAtTick(int, string) bool { return false }

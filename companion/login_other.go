//go:build !windows && !linux

package main

func systemAutostart(entry autostart) autostart { return entry }

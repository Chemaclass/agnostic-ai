//go:build !windows

package main

func systemAutostart(entry autostart) autostart { return entry }

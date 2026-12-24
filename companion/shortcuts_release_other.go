//go:build linux && (!cgo || android || server || purego)

package main

func waitForRelease(string) {}

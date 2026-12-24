//go:build !windows && (!darwin || !cgo) && (!linux || !cgo || gtk3 || android || server || purego)

package main

const bubbleStartsHidden = false

func (*shell) prepareStartupBubble(*point) {}

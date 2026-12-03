//go:build !unix

package emit

import "io/fs"

func sharedOutput(fs.FileInfo) string { return "" }

func sharedOutputHint(string) string { return "" }

func keepOwner(string, fs.FileInfo) error { return nil }

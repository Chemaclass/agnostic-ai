//go:build !unix

package emit

import (
	"io/fs"
	"os"
)

func sharedOutput(fs.FileInfo) string { return "" }

func sharedOutputHint(string) string { return "" }

func preserveOutputOwner(fs.FileInfo) func(*os.File) error { return nil }

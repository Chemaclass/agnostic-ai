//go:build !windows

package cli

import (
	"io/fs"
)

func resolveImportSourceExisting(path string) string {
	return resolveExisting(path)
}

func importSourceDirectoryLink(info fs.FileInfo) bool {
	return false
}

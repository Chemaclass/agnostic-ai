//go:build !windows

package config

import (
	"io/fs"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

func ResolveSourceExisting(path string) string {
	return filealias.ResolveSymlinks(path)
}

func SourceDirectoryLink(info fs.FileInfo) bool {
	return false
}

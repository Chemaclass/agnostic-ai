//go:build !unix

package filetxn

import "os"

func SameFileMetadata(os.FileInfo, os.FileInfo) bool { return true }

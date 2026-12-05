//go:build !unix

package cli

import "os"

func openWithoutWaiting(path string) (*os.File, error) {
	return os.Open(path)
}

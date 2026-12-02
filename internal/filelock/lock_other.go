//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris && !windows

package filelock

import "os"

// Lock reports that blocking locks are unavailable. The caller closes the file.
func Lock(*os.File) (release func(), err error) {
	return nil, ErrBlockingUnsupported
}

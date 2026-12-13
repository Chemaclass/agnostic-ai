//go:build !unix

package approvals

import "os"

func singleLink(os.FileInfo) bool { return false }

//go:build !unix

package cli

import "os"

// previewReadFlags opens a file for the preview copy. Without unix pipes
// and devices there is nothing an open waits on that a stat first does
// not turn away.
const previewReadFlags = os.O_RDONLY

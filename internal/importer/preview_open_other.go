//go:build !unix

package importer

import "os"

// previewReadFlags opens a file for the preview copy. Without unix pipes
// and devices there is nothing an open waits on that a stat first does
// not turn away.
const previewReadFlags = os.O_RDONLY

// makePreviewPipe leaves the entry out: without unix pipes there is no
// such entry to stand in for.
func makePreviewPipe(string) error { return nil }

//go:build !unix && !windows

package cli

import "os"

const projectProbeReadFlags = os.O_RDONLY

func projectProbeIdentity(*os.File, os.FileInfo) ([2]uint64, bool) { return [2]uint64{}, false }

func projectProbePrivate(*os.File, os.FileInfo) bool { return false }

func projectProbeCanExecute(string) bool { return false }

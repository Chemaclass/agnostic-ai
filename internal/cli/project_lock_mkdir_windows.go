package cli

import "syscall"

// CreateDirectoryW reports a name already in use with this code, which
// os.Mkdir returns unchanged.
var errMkdirNameTaken error = syscall.ERROR_ALREADY_EXISTS

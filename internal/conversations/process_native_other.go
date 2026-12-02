//go:build !windows

package conversations

// nativeProcesses is nil here: ps reads the process table.
var nativeProcesses nativeReader

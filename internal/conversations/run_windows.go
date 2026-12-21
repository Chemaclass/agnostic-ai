package conversations

import "os"

// ownedByMe has no owner to compare here; the briefs folder sits in the
// user's own config folder.
func ownedByMe(os.FileInfo) bool { return true }

// readableByOthers is false: Go reports every writable file as 0666
// here, and the config folder's access list keeps other users out.
func readableByOthers(os.FileInfo) bool { return false }

// ExecTool runs path as a child, since no process can be replaced here.
func ExecTool(path string, argv, env []string) error {
	return runChild(path, argv, env)
}

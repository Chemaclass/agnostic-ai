package testutil

import "os"

// IsolateUserSource points AGNOSTIC_AI_HOME at a new empty folder for the
// whole test process, so no test reads the user-level config of the
// machine running it. Call it once from TestMain; the returned function
// removes the folder.
func IsolateUserSource() (func(), error) {
	dir, err := os.MkdirTemp("", "agnostic-user-source-")
	if err != nil {
		return nil, err
	}
	if err := os.Setenv("AGNOSTIC_AI_HOME", dir); err != nil {
		return nil, err
	}
	return func() { _ = os.RemoveAll(dir) }, nil
}

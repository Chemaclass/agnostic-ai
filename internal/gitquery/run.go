package gitquery

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"
)

// RunWithin runs a read-only Git command with a time limit and without
// optional index locks. A repository supplied through the environment
// bypasses checks that only see the repository at root.
func RunWithin(root string, timeout time.Duration, queries *Query, skipOutsideRepository bool, args ...string) (string, bool) {
	if skipOutsideRepository && !gitEnvNamesRepository() {
		var exit *exec.ExitError
		if _, err := queries.LayoutAt(root); errors.As(err, &exit) {
			return "", false
		}
	}
	// Git reads the ignore files itself and waits on a pipe there. Only the
	// commands that read ignore rules ask, and not where the environment
	// names the repository, which the check does not see.
	if len(args) > 0 && (args[0] == "ls-files" || args[0] == "status") && !gitEnvNamesRepository() && queries.ExcludeFileProblem(root) != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", Args(append([]string{"--no-optional-locks", "--literal-pathspecs"}, args...)...)...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}

// gitEnvNamesRepository reports whether the environment points Git at a
// repository. gitquery drops these variables, so its layout would not
// describe the repository this Git process reads.
func gitEnvNamesRepository() bool {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR"} {
		if _, set := os.LookupEnv(name); set {
			return true
		}
	}
	return false
}

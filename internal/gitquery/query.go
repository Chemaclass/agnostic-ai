package gitquery

import (
	"path/filepath"
	"slices"
)

// Query holds a run's Git lookup paths. A nil query reads the real repository.
type Query struct {
	copies          []string
	project         string
	plannedProjects []string
	plannedFrom     string
	answerRoots     []string
	answer          ProjectGit
}

// ProjectGit is what Git answers for a project whose copy has no .git:
// the shared Git dir that names the repo store, and the memory.personal
// a linked worktree inherits from the main checkout's local config.
type ProjectGit struct {
	CommonDir string
	// Personal and PersonalFrom are empty when nothing is inherited.
	Personal, PersonalFrom string
}

// WithProjectGit makes the copy at copyRoot answer as git.
func (queries *Query) WithProjectGit(copyRoot string, git ProjectGit) *Query {
	if abs, err := filepath.Abs(copyRoot); err == nil {
		copyRoot = abs
	}
	next := queries.clone()
	next.answerRoots = pathSpellings(copyRoot)
	next.answer = git
	return next
}

// ProjectGitFor returns the answer set for the copy at root, matched by
// absolute path or through links. A query without one asks nothing.
func (queries *Query) ProjectGitFor(root string) (ProjectGit, bool) {
	if queries == nil || queries.answerRoots == nil {
		return ProjectGit{}, false
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return ProjectGit{}, false
	}
	if slices.Contains(queries.answerRoots, abs) {
		return queries.answer, true
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil && slices.Contains(queries.answerRoots, real) {
		return queries.answer, true
	}
	return ProjectGit{}, false
}

// WithCopy maps questions about a repository-free copy to its original files.
func (queries *Query) WithCopy(copyRoot, project string) *Query {
	next := queries.clone()
	next.copies = pathSpellings(copyRoot)
	next.project = filepath.Clean(project)
	return next
}

// WithPlannedIgnore reads the planned root .gitignore for questions about project.
func (queries *Query) WithPlannedIgnore(copyRoot, project string) *Query {
	next := queries.clone()
	next.plannedProjects = pathSpellings(project)
	next.plannedFrom = filepath.Join(copyRoot, ".gitignore")
	return next
}

func (queries *Query) clone() *Query {
	if queries == nil {
		return &Query{}
	}
	next := *queries
	return &next
}

func pathSpellings(path string) []string {
	paths := []string{filepath.Clean(path)}
	if real, err := filepath.EvalSymlinks(path); err == nil && real != paths[0] {
		return append(paths, real)
	}
	return paths
}

package gitquery

import "path/filepath"

// Query holds a run's Git lookup paths. A nil query reads the real repository.
type Query struct {
	copies          []string
	project         string
	plannedProjects []string
	plannedFrom     string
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

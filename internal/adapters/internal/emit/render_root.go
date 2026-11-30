package emit

import (
	"path/filepath"
	"strings"
	"sync"
)

var renderRoot struct {
	mu              sync.Mutex
	shadow, project string
}

// RenderInProject makes ProjectAbs name paths under shadow, a copy of
// project a preview runs in, by their place in project, until the
// returned func runs. File operations stay in the copy; only the
// absolute paths a render writes into a file change, so they match what
// the real run writes.
func RenderInProject(shadow, project string) (restore func()) {
	renderRoot.mu.Lock()
	renderRoot.shadow, renderRoot.project = shadow, project
	renderRoot.mu.Unlock()
	return func() {
		renderRoot.mu.Lock()
		renderRoot.shadow, renderRoot.project = "", ""
		renderRoot.mu.Unlock()
	}
}

// ProjectAbs is filepath.Abs for a path a render writes into a file, or
// compares with a path Git or a project setting names: during a preview
// it names a path in the project copy by its place in the project.
func ProjectAbs(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	renderRoot.mu.Lock()
	shadow, project := renderRoot.shadow, renderRoot.project
	renderRoot.mu.Unlock()
	if shadow == "" {
		return abs, nil
	}
	for _, base := range []string{shadow, realPath(shadow)} {
		if rel, ok := below(base, abs); ok {
			return filepath.Join(project, rel), nil
		}
		if rel, ok := below(base, realPath(abs)); ok {
			return filepath.Join(project, rel), nil
		}
	}
	return abs, nil
}

func below(base, path string) (string, bool) {
	rel, err := filepath.Rel(base, path)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

package emit

import (
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

// ProjectAbs is filepath.Abs for a path a render writes into a file, or
// compares with a path Git or a project setting names: during a preview
// it names a path in the project copy by its place in the project.
func (s *Session) ProjectAbs(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	shadow, project := s.ProjectFileAccess().RenderRoot()
	if shadow == "" {
		return abs, nil
	}
	for _, base := range []string{shadow, realPath(shadow)} {
		if rel, ok := filealias.PathBelow(base, abs); ok {
			return filepath.Join(project, rel), nil
		}
		if rel, ok := filealias.PathBelow(base, realPath(abs)); ok {
			return filepath.Join(project, rel), nil
		}
	}
	return abs, nil
}

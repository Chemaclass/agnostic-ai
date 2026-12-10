package emit

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// ProjectLocalEntryPointPath is the project-relative path of the
// git-ignored instructions file in the local layer
// (`.agnostic-ai/local/`). Its text extends the shared
// AgnosticEntryPointPath body in every entry-point file sync writes,
// the same way `~/.agnostic-ai/local/AGNOSTIC_AI.md` extends the user
// instructions.
const ProjectLocalEntryPointPath = ".agnostic-ai/local/AGNOSTIC_AI.md"

// Sentinel markers delimiting the project-local instructions inside an
// entry-point file. Import strips the block (StripGeneratedAppendices)
// so private local text never flows back into the committed sources.
const (
	LocalStartMarker = "<!-- agnostic-ai:local:start -->"
	LocalEndMarker   = "<!-- agnostic-ai:local:end -->"
)

// ReadInstructionsFile reads rel, which is AgnosticEntryPointPath or
// ProjectLocalEntryPointPath, in the project at root. A cloned
// repository can commit either file as a link to the user's own files,
// so the read follows the rule the loader applies to a spec file: the
// path must resolve inside the project, the file's own folder or the
// spec folder, where a folder that is itself a link counts at its
// target, inside the Git repository or a folder the user allows (see
// projectfs.CheckInsideRepository). A missing file is fs.ErrNotExist.
func ReadInstructionsFile(root, rel string) ([]byte, error) {
	return (*Session)(nil).ReadInstructionsFile(root, rel)
}

func (s *Session) ReadInstructionsFile(root, rel string) ([]byte, error) {
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := s.ProjectFileAccess().CheckInsideRepository(root, path); err != nil {
		return nil, err
	}
	return s.ProjectFileAccess().ReadLinkedFile(path, root, filepath.Dir(path), filepath.Join(root, config.SourceBaseDir))
}

// ReadLocalInstructions returns the trimmed text of
// ProjectLocalEntryPointPath, or "" when the file is absent or blank.
// Any generated block pasted into it is dropped so the markers never
// nest.
func ReadLocalInstructions() (string, error) {
	return (*Session)(nil).ReadLocalInstructions()
}

func (s *Session) ReadLocalInstructions() (string, error) {
	data, err := s.ReadInstructionsFile(".", ProjectLocalEntryPointPath)
	if IsAbsent(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(StripAuthoredAppendices(StripHeader(string(data)))), nil
}

// AppendLocalInstructions returns body with local wrapped in the local
// sentinel markers and appended after one blank line, replacing any
// earlier block. Returns body unchanged when local is blank.
func AppendLocalInstructions(body, local string) string {
	local = strings.TrimSpace(local)
	if local == "" {
		return body
	}
	block := LocalStartMarker + "\n\n" + local + "\n\n" + LocalEndMarker + "\n"
	body = strings.TrimRight(stripAuthoredBlock(body, LocalStartMarker, LocalEndMarker), "\n")
	if body == "" {
		return block
	}
	return body + "\n\n" + block
}

// StripLocalInstructions removes the sentinel-marked local block
// (markers included) from body. Returns body unchanged when no block is
// present.
func StripLocalInstructions(body string) string {
	return stripMarkedBlock(body, LocalStartMarker, LocalEndMarker)
}

// EntryPointView returns text as readers see it in one entry-point file:
// ::target fences resolved for readers, and `@path` lines rewritten per
// sync.resolve-imports unless every reader follows them. source names
// the file text came from, so an unresolvable import points at it.
func (s *Session) EntryPointView(cfg *config.Config, readers []string, source, text string) (string, error) {
	view := spec.FilterFences(text, readers)
	if allSupportFileImports(readers) {
		return view, nil
	}
	mode := ""
	if cfg != nil {
		mode = cfg.Sync.ResolveImports
	}
	resolved, err := s.applyImportMode(view, mode)
	if err != nil {
		return "", fmt.Errorf("resolve imports in %s: %w", source, err)
	}
	return resolved, nil
}

// LocalInstructionsView returns ProjectLocalEntryPointPath as readers see
// it (see EntryPointView), or "" when the file is absent or blank, or
// when gitignore.commit keeps the instructions of a reader in Git.
func (s *Session) LocalInstructionsView(cfg *config.Config, readers []string) (string, error) {
	if CommitsKind(cfg, config.GitignoreInstructions, readers...) {
		return "", nil
	}
	local, err := s.ReadLocalInstructions()
	if err != nil || local == "" {
		return "", err
	}
	return s.EntryPointView(cfg, readers, ProjectLocalEntryPointPath, local)
}

// AppendLegacyEntryPointLocal appends the model tiers and the
// project-local block to content, the legacy concatenated rules document
// of target, when that document is target's own entry point. The central
// writer skips such a file (see LegacyRulesFileOwnsEntryPoint), so the
// adapter write is the only one that can carry the blocks. Returns
// content unchanged in any other layout.
func (s *Session) AppendLegacyEntryPointLocal(cfg *config.Config, target, content string) (string, error) {
	if !LegacyRulesFileOwnsEntryPoint(cfg, target) {
		return content, nil
	}
	local, err := s.legacyEntryPointLocal(cfg, target)
	if err != nil {
		return "", err
	}
	return AppendLocalInstructions(AppendModelTiers(content, RenderModelTiers(cfg.Models)), local), nil
}

// legacyEntryPointLocal returns the project-local text as the readers of
// target's legacy entry-point document see it, or "" when target is on
// another layout. The readers are every configured target sharing that
// document, as the central writer filters a shared file, so two
// identical merged documents stay identical.
func (s *Session) legacyEntryPointLocal(cfg *config.Config, target string) (string, error) {
	if !LegacyRulesFileOwnsEntryPoint(cfg, target) {
		return "", nil
	}
	return s.LocalInstructionsView(cfg, legacyEntryPointReaders(cfg, target))
}

// legacyEntryPointReaders returns target plus every other configured
// target whose legacy rules document is the same entry-point file.
func legacyEntryPointReaders(cfg *config.Config, target string) []string {
	readers := []string{target}
	path := EntryPointPath(cfg, target)
	for _, t := range cfg.Targets {
		if t != target && LegacyRulesFileOwnsEntryPoint(cfg, t) && samePath(EntryPointPath(cfg, t), path) {
			readers = append(readers, t)
		}
	}
	return readers
}

// allSupportFileImports reports whether every reader resolves `@path`
// file-import lines natively.
func allSupportFileImports(readers []string) bool {
	for _, t := range readers {
		if !SupportsFileImports(t) {
			return false
		}
	}
	return len(readers) > 0
}

// CommitsKind reports whether gitignore.commit keeps the outputs of the
// commit kind in Git for any of targets.
func CommitsKind(cfg *config.Config, kind string, targets ...string) bool {
	if cfg == nil {
		return false
	}
	return slices.ContainsFunc(targets, func(t string) bool {
		return slices.Contains(cfg.Gitignore.CommitKinds(t), kind)
	})
}

package emit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// HandoffStoreSuffix identifies generated handoff stores in native grants.
const HandoffStoreSuffix = "/.agnostic-ai/local/handoffs"

// HandoffGrantFormat describes how an adapter recognizes and displays its grants.
// The zero value uses a plain list of directories.
type HandoffGrantFormat struct {
	UnsafeCharacters string
	// SharedConfig leaves the file available for unrelated native settings.
	SharedConfig bool
	NativeEntry  func(dir string) string
	// HasEntry finds an existing native entry that makes a manual-grant note unnecessary.
	HasEntry   func(data []byte, dir string) bool
	UserGrants func(sess *Session, path string, data []byte, except string) []string
	// OwnsGrant recognizes a prior grant in a file managed as a whole.
	OwnsGrant  func(sess *Session, path string, data []byte, unreadable bool, sum string) bool
	OwnsConfig func(sess *Session, path string, data []byte) bool
}

// HandoffConfigFile reports whether the file at path, which only the
// given gitignore.commit kinds write (nil for any kind), may name the
// shared handoff store.
func HandoffConfigFile(cfg *config.Config, path string, kinds []string, target string) bool {
	return cfg != nil && (slices.Contains(cfg.Builtins, "handoff") || slices.Contains(cfg.Builtins, "handoff-hook")) &&
		mayNameRepoStore(cfg, path, kinds, []string{target})
}

func SharedHandoffWriteRoot(cfg *config.Config) string {
	return (*Session)(nil).sharedHandoffWriteRoot(cfg)
}

func (s *Session) sharedHandoffWriteRoot(cfg *config.Config) string {
	root, dir := s.sharedHandoffCandidate(cfg)
	if dir == "" || !s.safeIgnoredHandoffDirectory(root, dir) {
		return ""
	}
	return realPath(dir)
}

// HandoffStoreOf returns the shared handoff store of the project at root,
// in the main checkout, whether or not the handoff built-in is on.
func HandoffStoreOf(root string) string {
	return (*Session)(nil).HandoffStoreOf(root)
}

func (s *Session) HandoffStoreOf(root string) string {
	_, project, ok := s.MainCheckoutAt(root)
	if !ok {
		return ""
	}
	return filepath.Join(project, ".agnostic-ai", "local", "handoffs")
}

func (s *Session) sharedHandoffCandidate(cfg *config.Config) (string, string) {
	if cfg == nil || !slices.Contains(cfg.Builtins, "handoff") && !slices.Contains(cfg.Builtins, "handoff-hook") {
		return "", ""
	}
	root, project, ok := s.MainCheckoutAt(".")
	current, err := ProjectAbs(".")
	if !ok || err != nil || SamePath(current, project) {
		return "", ""
	}
	return root, filepath.Join(project, ".agnostic-ai", "local", "handoffs")
}

func (s *Session) safeIgnoredHandoffDirectory(root, path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	canonicalRoot, canonical := realPath(root), realPath(abs)
	rel, err := filepath.Rel(canonicalRoot, canonical)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	for p := abs; !SamePath(p, root); p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) || err == nil && !info.IsDir() {
			return false
		}
		if err == nil {
			dir, err := os.Open(p)
			if err != nil {
				return false
			}
			if err := dir.Close(); err != nil {
				return false
			}
		}
		if filepath.Dir(p) == p {
			return false
		}
	}
	if tracked, err := s.ProjectFileAccess().Git.Tracked(root, filepath.ToSlash(rel)); err != nil || tracked {
		return false
	}
	canonical += string(filepath.Separator)
	return s.ProjectFileAccess().Git.Ignored(root, canonical)
}

func (s *Session) HandoffConfigWritable(cfg *config.Config, path string, kinds []string, target string, format HandoffGrantFormat) bool {
	if !HandoffConfigFile(cfg, path, kinds, target) || s.IsUnmanaged(path) {
		return false
	}
	return s.handoffConfigPathWritable(path, format)
}

func (s *Session) handoffConfigPathWritable(path string, format HandoffGrantFormat) bool {
	if !handoffConfigAncestorsWritable(path) {
		return false
	}
	if tracked, known := s.handoffConfigTracked(path); tracked || !known {
		return false
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	if bytes.Contains(data, []byte(ProvenanceMarker)) {
		return true
	}
	if format.SharedConfig {
		// In a shared file, an unrelated merged key does not prove ownership.
		return s.prior().MergedCreated(path) || format.OwnsConfig != nil && format.OwnsConfig(s, path, data)
	}
	return len(s.prior().MergedKeys(path)) > 0 ||
		s.prior().OutputSum(path) != ""
}

// handoffConfigTracked reports whether Git tracks the file at path, and
// whether that could be told.
func (s *Session) handoffConfigTracked(path string) (tracked, known bool) {
	top, err := s.ProjectFileAccess().Git.Toplevel(".")
	if err != nil {
		return false, false
	}
	root := strings.TrimSpace(top)
	abs, err := ProjectAbs(path)
	if err != nil {
		return false, false
	}
	rel, err := filepath.Rel(realPath(root), realPath(abs))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, false
	}
	isTracked, err := s.ProjectFileAccess().Git.Tracked(root, filepath.ToSlash(rel))
	return err == nil && isTracked, err == nil
}

func handoffConfigAncestorsWritable(path string) bool {
	if CheckScopePath(path) != nil {
		return false
	}
	root, err := os.Getwd()
	if err != nil {
		return false
	}
	root = filepath.Clean(root)
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		root = realPath(root)
		rel, err = filepath.Rel(root, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return false
		}
	}
	for p := filepath.Join(root, rel); p != root; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) || err == nil && info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

// PreserveHandoffConfig holds back a whole config file that carries only
// the handoff grant. OpenCode and Devin are not held: their file also
// carries MCP servers and permission specs, and HandoffAccessRoot skips
// just the grant.
func (s *Session) PreserveHandoffConfig(cfg *config.Config, path string, kinds []string, target string, format HandoffGrantFormat) (bool, error) {
	if format.SharedConfig {
		return false, nil
	}
	claims := s.prior().MergedKeys(path)
	sum := s.prior().OutputSum(path)
	if !HandoffConfigFile(cfg, path, kinds, target) && len(claims) == 0 && sum == "" {
		return false, nil
	}
	var data []byte
	var err error
	info, statErr := os.Lstat(path)
	missing := os.IsNotExist(statErr)
	if missing && handoffConfigAncestorsWritable(path) {
		return false, nil
	}
	link := missing || statErr == nil && info.Mode()&os.ModeSymlink != 0
	if link {
		if destination, statErr := os.Stat(path); statErr != nil {
			err = statErr
		} else if !destination.Mode().IsRegular() {
			err = fs.ErrInvalid
		}
	}
	if err == nil {
		data, err = os.ReadFile(path)
	}
	priorHandoff := s.priorOwnedHandoffRoot(path, target, data, err != nil, sum, format)
	if !HandoffConfigFile(cfg, path, kinds, target) && !priorHandoff {
		return false, nil
	}
	if s.IsUnmanaged(path) {
		return true, nil
	}
	if s.handoffConfigPathWritable(path, format) {
		return false, nil
	}
	s.Notes().Project(fmt.Sprintf("%s: %s stays as configured; its handoff permissions are not writable", target, filepath.ToSlash(path)))
	if len(claims) == 0 && sum == "" {
		return true, nil
	}
	if err != nil && !link {
		return true, fmt.Errorf("read %s: %w", path, err)
	}
	// Keep the output and its claims in the ledger without following a refused write.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.capturing && err == nil {
		s.captured = append(s.captured, CapturedFile{Path: path, Content: string(data), Merged: len(claims) > 0, Keys: claims})
	}
	if s.recording {
		s.recorded = append(s.recorded, path)
	}
	if s.detailing {
		s.detailed = append(s.detailed, WrittenFile{Path: path, Bytes: len(data), Action: "skip", Sum: sum, Merged: len(claims) > 0, Keys: claims})
	}
	return true, nil
}

func (s *Session) priorOwnedHandoffRoot(path, target string, data []byte, unreadable bool, sum string, format HandoffGrantFormat) bool {
	if format.OwnsGrant != nil {
		return format.OwnsGrant(s, path, data, unreadable, sum)
	}
	listPath := []string{"permissions", "additionalDirectories"}
	if target == "factory" {
		listPath = []string{"sandbox", "filesystem", "allowWrite"}
	}
	items := s.PriorClaimedItems(path, listPath)
	if len(items) == 0 {
		return false
	}
	if unreadable {
		return true
	}
	data, _ = StripJSONC(data)
	var doc map[string]any
	if json.Unmarshal(data, &doc) != nil {
		return false
	}
	for _, key := range listPath[:len(listPath)-1] {
		if doc, _ = doc[key].(map[string]any); doc == nil {
			return false
		}
	}
	for _, dir := range StringSlice(doc[listPath[len(listPath)-1]]) {
		if strings.HasSuffix(filepath.ToSlash(dir), HandoffStoreSuffix) && slices.Contains(items, ClaimedItemSum(dir)) {
			return true
		}
	}
	return false
}

func (s *Session) CreateHandoffStore(dir string, dryRun bool) error {
	if dir == "" || dryRun || s.IsCapturing() {
		return nil
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return nil
	}
	if SkipsWriteOutside(dir) {
		if err := atomicfile.CheckMkdirAll(dir); err != nil {
			return fmt.Errorf("%s: %w", dir, err)
		}
		NoteSkippedWrite(SkippedWrite{Path: dir})
		return nil
	}
	if err := projectfs.CheckProjectLinks(".", dir, "write", false); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	return nil
}

func (s *Session) HandoffAccessRoot(cfg *config.Config, path string, kinds []string, target, key string, format HandoffGrantFormat, dryRun bool) (string, error) {
	grant, _, err := s.HandoffAccess(cfg, path, kinds, target, key, format, dryRun)
	return grant, err
}

// HandoffAccess returns the store sync grants, and the stores the config
// already grants that sync did not write. Those belong to the user: a
// target that rewrites the whole permission value carries them over
// without claiming them, and no note asks for what is already there. A
// store sync did write stays in the second list only while a refused
// config holds it.
func (s *Session) HandoffAccess(cfg *config.Config, path string, kinds []string, target, key string, format HandoffGrantFormat, dryRun bool) (grant string, kept []string, err error) {
	dir := s.sharedHandoffWriteRoot(cfg)
	if dir == "" {
		if _, candidate := s.sharedHandoffCandidate(cfg); candidate != "" {
			s.Notes().Project(fmt.Sprintf("%s: shared handoff store %s is unavailable or not private; use an ignored checkout store", target, filepath.ToSlash(candidate)))
		}
		return "", s.handoffGrantsOfTheUser(path, "", format), nil
	}
	slash := filepath.ToSlash(dir)
	if unsafe := format.UnsafeCharacters; unsafe != "" && strings.ContainsAny(dir, unsafe) {
		s.Notes().Project(fmt.Sprintf("%s: shared handoff store %s contains pattern characters (%s) and cannot be granted safely; use an ignored checkout store", target, slash, unsafe))
		return "", s.handoffGrantsOfTheUser(path, "", format), nil
	}
	if !s.HandoffConfigWritable(cfg, path, kinds, target, format) {
		kept = s.handoffGrantsOfTheUser(path, "", format)
		if handoffEntryOnDisk(path, slash, format) {
			if !slices.Contains(kept, slash) {
				kept = append(kept, slash)
			}
			return "", kept, nil
		}
		if tracked, _ := s.handoffConfigTracked(path); tracked {
			s.Notes().Project(fmt.Sprintf("%s: %s is tracked by Git, so sync leaves its handoff permission alone; run `git rm --cached %s` so sync can manage it, since the store path is local to this machine", target, filepath.ToSlash(path), filepath.ToSlash(path)))
			return "", kept, nil
		}
		s.Notes().Project(fmt.Sprintf("%s: %s stays as configured; to save shared handoffs, add %s to %s, keeping its other entries", target, filepath.ToSlash(path), format.nativeEntry(slash), key))
		return "", kept, nil
	}
	if err := s.CreateHandoffStore(dir, dryRun); err != nil {
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.EROFS) {
			s.Notes().Project(fmt.Sprintf("%s: shared handoff store is unavailable (%v); use an ignored checkout store", target, err))
			return "", s.handoffGrantsOfTheUser(path, "", format), nil
		}
		return "", nil, err
	}
	return slash, s.handoffGrantsOfTheUser(path, slash, format), nil
}

// handoffGrantsOfTheUser returns the stores a config grants that sync
// did not write, or wrote and the user then changed, other than except.
func (s *Session) handoffGrantsOfTheUser(path, except string, format HandoffGrantFormat) []string {
	if format.UserGrants == nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return format.UserGrants(s, path, data, except)
}

func (format HandoffGrantFormat) nativeEntry(dir string) string {
	if format.NativeEntry != nil {
		return format.NativeEntry(dir)
	}
	return fmt.Sprintf("%q", dir)
}

func handoffEntryOnDisk(path, dir string, format HandoffGrantFormat) bool {
	if format.HasEntry == nil {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && format.HasEntry(data, dir)
}

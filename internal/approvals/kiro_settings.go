package approvals

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// KiroAskRuleFiles lists the Kiro files that may hold permission rules
// for a session in cwd: the user permissions file, every workspace
// permissions file in the Kiro config root, since the folder name is a hash of the
// workspace that the hook cannot compute, and the agent profiles at any
// depth in the user folder and in .kiro/agents of cwd and every folder
// above it (kiro.dev/docs/permissions.md, kiro.dev/docs/custom-agents.md).
func KiroAskRuleFiles(root, cwd string) ([]string, error) {
	files := []string{filepath.Join(root, "settings", "permissions.yaml")}
	workspaces := filepath.Join(root, "workspace-roots")
	entries, err := readKiroRuleDir(workspaces)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 {
			files = append(files, filepath.Join(workspaces, entry.Name(), "permissions.yaml"))
		}
	}
	dirs := []string{filepath.Join(root, "agents")}
	if filepath.IsAbs(cwd) {
		for dir := filepath.Clean(cwd); ; dir = filepath.Dir(dir) {
			dirs = append(dirs, filepath.Join(dir, ".kiro", "agents"))
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	agents := kiroAgentWalk{read: map[string]bool{}, files: files}
	for _, dir := range dirs {
		resolved, err := filepath.EvalSymlinks(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		if err := agents.add(dir, resolved); err != nil {
			return nil, err
		}
	}
	return agents.files, nil
}

// maxKiroAgentEntries bounds the walk of the agents folders, since a
// link there can lead to any tree. Going past it is an error, so no
// profile is skipped in silence.
const maxKiroAgentEntries = 10_000

// kiroAgentWalk lists the profiles under the agents folders, subfolders
// and linked folders included.
type kiroAgentWalk struct {
	read    map[string]bool // by resolved path, which ends link loops
	entries int
	files   []string
}

func (w *kiroAgentWalk) add(dir, resolved string) error {
	if w.read[resolved] {
		return nil
	}
	w.read[resolved] = true
	entries, err := readKiroRuleDir(dir)
	if err != nil {
		return err
	}
	if w.entries += len(entries); w.entries > maxKiroAgentEntries {
		return fmt.Errorf("%s: more than %d files and folders under the Kiro agents folders", dir, maxKiroAgentEntries)
	}
	for _, entry := range entries {
		path, below := filepath.Join(dir, entry.Name()), filepath.Join(resolved, entry.Name())
		folder := entry.IsDir()
		// Go reports a Windows junction as irregular, not as a link.
		if entry.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			info, err := os.Stat(path)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("%s: %w", path, err)
			}
			if folder = err == nil && info.IsDir(); folder {
				if below, err = filepath.EvalSymlinks(path); err != nil {
					return fmt.Errorf("%s: %w", path, err)
				}
			}
		}
		if folder {
			if err := w.add(path, below); err != nil {
				return err
			}
		} else if slices.Contains([]string{".json", ".yaml", ".yml", ".md"}, strings.ToLower(filepath.Ext(path))) {
			w.files = append(w.files, path)
		}
	}
	return nil
}

func readKiroRuleDir(path string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return entries, nil
}

// KiroHasAskRule reports whether any of files holds a rule with effect
// ask or evaluate, or lists the approve-for-me preset. A hook allow may
// answer the prompt such a rule shows, or the one Kiro's reviewer shows
// when it is unsure, and the hook cannot match Kiro's rules, so any of
// them turns the hook off. A file that exists but does not read or
// parse is an error.
func KiroHasAskRule(files []string) (bool, error) {
	for _, path := range files {
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("read %s: %w", path, err)
		}
		docs, err := kiroDocuments(path, data)
		if err != nil {
			return false, fmt.Errorf("parse %s: %w", path, err)
		}
		if slices.ContainsFunc(docs, hasAskEffect) {
			return true, nil
		}
	}
	return false, nil
}

// frontMatter is the YAML block a Markdown agent profile opens with, or
// nothing when it has none.
func frontMatter(data []byte) []byte {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil
	}
	head, _, _ := strings.Cut(rest, "\n---")
	return []byte(head)
}

// kiroDocuments decodes every document in a rules file or agent profile.
func kiroDocuments(path string, data []byte) ([]any, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".json" {
		var doc any
		err := json.Unmarshal(data, &doc)
		return []any{doc}, err
	}
	if ext == ".md" {
		data = frontMatter(data)
	}
	var docs []any
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var doc any
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
}

// hasAskEffect finds, at any depth, an effect of ask or evaluate or a
// policies list that holds approve-for-me, so a rule list under rules,
// permissions or a profile's own key counts alike.
func hasAskEffect(node any) bool {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			if askEntry(key, child) || hasAskEffect(child) {
				return true
			}
		}
	case map[any]any:
		for key, child := range value {
			if text, ok := key.(string); ok && askEntry(text, child) || hasAskEffect(child) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(value, hasAskEffect)
	}
	return false
}

func askEntry(key string, value any) bool {
	switch strings.ToLower(key) {
	case "effect":
		text, _ := value.(string)
		effect := strings.ToLower(strings.TrimSpace(text))
		return effect == "ask" || effect == "evaluate"
	case "policies", "policypreset":
		presets, _ := value.([]any)
		return slices.ContainsFunc(presets, func(p any) bool {
			text, _ := p.(string)
			return strings.EqualFold(strings.TrimSpace(text), "approve-for-me")
		})
	}
	return false
}

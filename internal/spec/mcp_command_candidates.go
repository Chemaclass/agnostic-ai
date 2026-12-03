package spec

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const MCPCommandCandidatesField = "command-candidates"

type MCPCommandCandidateIssue struct {
	Path    string
	Message string
}

type mcpCommandCandidate struct {
	command string
	args    []any
	file    string
}

func mcpCommandIssues(entries []Entry, out []MCPCommandCandidateIssue, extends bool) []MCPCommandCandidateIssue {
	for _, entry := range entries {
		if extends && entry.Meta[MCPCommandCandidatesField] == nil {
			continue
		}
		if _, problem := parseMCPCommandCandidates(entry); problem != "" {
			out = append(out, MCPCommandCandidateIssue{Path: entry.Path, Message: problem})
		}
	}
	return out
}

func parseMCPCommandCandidates(entry Entry) ([]mcpCommandCandidate, string) {
	raw, present := entry.Meta[MCPCommandCandidatesField]
	if !present {
		return nil, ""
	}
	if entry.Meta["command"] != nil {
		return nil, "set either `command` or `command-candidates`"
	}
	if transport, _ := entry.Meta["type"].(string); transport != "" && transport != "stdio" && transport != "local" {
		return nil, "`command-candidates` requires a stdio MCP server"
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil, "`command-candidates` must be a non-empty list"
	}
	candidates := make([]mcpCommandCandidate, 0, len(items))
	for i, item := range items {
		candidate, problem := parseMCPCommandCandidate(item)
		if problem == "" && candidate.file == "" && i != len(items)-1 {
			problem = "a fallback without a file check must be the last entry"
		}
		if problem != "" {
			return nil, fmt.Sprintf("`command-candidates` entry %d: %s", i+1, problem)
		}
		candidates = append(candidates, candidate)
	}
	return candidates, ""
}

func parseMCPCommandCandidate(raw any) (mcpCommandCandidate, string) {
	item, _ := raw.(map[string]any)
	command, _ := item["command"].(string)
	if strings.TrimSpace(command) == "" {
		return mcpCommandCandidate{}, "`command` must be non-empty text"
	}
	if !isMCPProjectPath(command) {
		return mcpCommandCandidate{}, "`command` must be a bare command or a project-relative path without `..`"
	}
	candidate := mcpCommandCandidate{command: command}
	if strings.ContainsAny(command, `/\`) {
		candidate.file = command
	}
	if when, present := item["when-exists"]; present {
		file, _ := when.(string)
		if strings.TrimSpace(file) == "" || !isMCPProjectPath(file) {
			return mcpCommandCandidate{}, "`when-exists` must be a project-relative path without `..`"
		}
		candidate.file = file
	}
	if args, present := item["args"]; present {
		list, ok := args.([]any)
		if !ok {
			return mcpCommandCandidate{}, "`args` must be a list of strings"
		}
		for _, arg := range list {
			if _, text := arg.(string); !text {
				return mcpCommandCandidate{}, "`args` must be a list of strings"
			}
		}
		candidate.args = list
	}
	return candidate, ""
}

func isMCPProjectPath(name string) bool {
	slash := strings.ReplaceAll(name, "\\", "/")
	if path.IsAbs(slash) || len(slash) > 1 && slash[1] == ':' || path.Clean(slash) == "." || strings.ContainsRune(slash, 0) {
		return false
	}
	for part := range strings.SplitSeq(slash, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

// ResolveMCPCommandCandidates picks one launch command per MCP server using
// the consuming project's files and removes servers with no usable candidate.
func (b *Bundle) ResolveMCPCommandCandidates(root string) []MCPCommandCandidateIssue {
	if b.authoredMCPs != nil || !slices.ContainsFunc(b.MCPs, func(e Entry) bool {
		return hasMCPCommandCandidates(e) || e.Layer == LocalLayerName && e.Base != nil && hasMCPCommandCandidates(*e.Base)
	}) {
		return nil
	}
	b.authoredMCPs = b.MCPs
	var project *os.Root
	if root != "" {
		project, _ = os.OpenRoot(root)
		if project != nil {
			defer func() { _ = project.Close() }()
		}
	}
	var issues []MCPCommandCandidateIssue
	b.MCPs = make([]Entry, 0, len(b.authoredMCPs))
	b.sharedMCPs = make([]Entry, 0, len(b.authoredMCPs))
	for _, e := range b.authoredMCPs {
		resolved, problem := resolveMCPCommandCandidates(project, e)
		if problem != "" {
			issues = append(issues, MCPCommandCandidateIssue{Path: e.Path, Message: problem})
		} else {
			b.MCPs = append(b.MCPs, resolved)
		}
		if e.Layer == LocalLayerName {
			if e.Base == nil {
				continue
			}
			resolved, problem = resolveMCPCommandCandidates(project, *e.Base)
		}
		if problem == "" {
			b.sharedMCPs = append(b.sharedMCPs, resolved)
		}
	}
	return issues
}

func hasMCPCommandCandidates(e Entry) bool {
	_, present := e.Meta[MCPCommandCandidatesField]
	return present
}

// AuthoredMCPs returns the merged source specs before launch resolution.
func (b Bundle) AuthoredMCPs() []Entry {
	if b.authoredMCPs != nil {
		return b.authoredMCPs
	}
	return b.MCPs
}

func resolveMCPCommandCandidates(root *os.Root, entry Entry) (Entry, string) {
	if !hasMCPCommandCandidates(entry) {
		return entry, ""
	}
	candidates, problem := parseMCPCommandCandidates(entry)
	if problem != "" {
		if entry.Meta["command"] != nil {
			entry.Meta = maps.Clone(entry.Meta)
			delete(entry.Meta, MCPCommandCandidatesField)
			entry.MetaKeys = slices.DeleteFunc(slices.Clone(entry.MetaKeys), func(key string) bool { return key == MCPCommandCandidatesField })
			return entry, ""
		}
		return Entry{}, fmt.Sprintf("MCP server %q was left out: %s", entry.Name, problem)
	}
	for _, c := range candidates {
		if c.file == "" || mcpProjectFileExists(root, c.file) {
			return entry.withMCPCommand(c), ""
		}
	}
	tried := make([]string, 0, len(candidates))
	for _, c := range candidates {
		label := strconv.Quote(c.command)
		if c.file != c.command {
			label += " (requires " + strconv.Quote(c.file) + ")"
		}
		tried = append(tried, label)
	}
	return Entry{}, fmt.Sprintf("MCP server %q has no usable command candidate; left out after trying %s", entry.Name, strings.Join(tried, ", "))
}

func mcpProjectFileExists(root *os.Root, name string) bool {
	if root == nil {
		return false
	}
	file := filepath.FromSlash(strings.ReplaceAll(name, "\\", "/"))
	info, err := root.Stat(file)
	return err == nil && info.Mode().IsRegular()
}

func (e Entry) withMCPCommand(c mcpCommandCandidate) Entry {
	e.Meta = maps.Clone(e.Meta)
	delete(e.Meta, MCPCommandCandidatesField)
	delete(e.Meta, "args")
	e.Meta["command"] = c.command
	e.MetaKeys = slices.DeleteFunc(slices.Clone(e.MetaKeys), func(key string) bool {
		return key == MCPCommandCandidatesField || key == "args"
	})
	e.MetaKeys = append(e.MetaKeys, "command")
	if c.args != nil {
		e.Meta["args"] = c.args
		e.MetaKeys = append(e.MetaKeys, "args")
	}
	return e
}

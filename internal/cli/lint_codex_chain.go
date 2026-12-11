package cli

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type instructionChainFile struct {
	path    string
	bytes   int
	reviews int
}

type instructionChain struct {
	scope string
	files []instructionChainFile
	total int
}

const qoderInstructionChainBytes = 32 * 1024

func lintProjectInstructionChains(cfg *config.Config, b spec.Bundle, loads []sessionLoad, codexBudget int) ([]lintFinding, error) {
	checkCodex := slices.Contains(cfg.Targets, "codex")
	checkQoder := slices.Contains(cfg.Targets, "qoder")
	if !checkCodex && !checkQoder {
		return nil, nil
	}

	var out []lintFinding
	qoderScopes := map[string]instructionChainFile{}
	for _, target := range cfg.Targets {
		if target != "codex" && (!checkQoder || !slices.Contains(adapters.ScopedDocuments(cfg, target), "AGENTS.md")) {
			continue
		}
		reviews := adapters.ReviewSections(b, cfg, target)
		scoped, err := scopedAgentsDocuments(cfg, b, target, reviews)
		if err != nil {
			return nil, err
		}
		if target == "codex" {
			root := loadInstructionRoot(loads, target, len(reviews[""]))
			if root != nil && root.bytes > codexBudget && root.bytes <= config.DefaultCodexChainBytes {
				out = append(out, codexChainFinding(instructionChain{
					scope: "the project root", files: []instructionChainFile{*root}, total: root.bytes,
				}, codexBudget))
			}
			for _, chain := range overBudgetInstructionChains(root, scoped, codexBudget, 0) {
				out = append(out, codexChainFinding(chain, codexBudget))
			}
		}
		for dir, file := range scoped {
			qoderScopes[dir] = file
		}
	}
	if checkQoder {
		root := loadInstructionRoot(loads, "qoder", 0)
		if root != nil && filepath.ToSlash(root.path) != "AGENTS.md" {
			root = nil
		}
		for _, chain := range overBudgetInstructionChains(root, qoderScopes, qoderInstructionChainBytes, instructionByteCaps["qoder"].bytes) {
			files := make([]string, 0, len(chain.files))
			for _, file := range chain.files {
				files = append(files, fmt.Sprintf("%s %d", file.path, file.bytes))
			}
			out = append(out, lintFinding{
				Code: "LINT011", Severity: lintWarn, Path: chain.files[len(chain.files)-1].path,
				Message: fmt.Sprintf("Qoder CLI reads from an AGENTS.md chain of %d bytes in scope %s, above its combined cap of %d bytes: %s. Split startup guidance or move detail into a skill.",
					chain.total, chain.scope, qoderInstructionChainBytes, strings.Join(files, ", ")),
			})
		}
	}
	return out, nil
}

func loadInstructionRoot(loads []sessionLoad, target string, reviews int) *instructionChainFile {
	for _, load := range loads {
		if load.target == target && load.file != "" {
			return &instructionChainFile{path: load.path, bytes: load.fileBytes, reviews: reviews}
		}
	}
	return nil
}

// overBudgetInstructionChains reports each branch at the first directory above the limit.
func overBudgetInstructionChains(root *instructionChainFile, scoped map[string]instructionChainFile, budget, fileCap int) []instructionChain {
	size := func(file instructionChainFile) int {
		if fileCap != 0 {
			return min(file.bytes, fileCap)
		}
		return file.bytes
	}

	dirs := make([]string, 0, len(scoped))
	for dir := range scoped {
		dirs = append(dirs, dir)
	}
	slices.SortFunc(dirs, func(a, c string) int {
		if d := strings.Count(a, "/") - strings.Count(c, "/"); d != 0 {
			return d
		}
		return strings.Compare(a, c)
	})

	var rootChain []instructionChainFile
	rootBytes := 0
	if root != nil {
		rootChain, rootBytes = []instructionChainFile{*root}, size(*root)
	}
	over := map[string]bool{"": rootBytes > budget}
	var out []instructionChain
	for _, dir := range dirs {
		chain, parent := append([]instructionChainFile(nil), rootChain...), ""
		var ancestors []instructionChainFile
		for up := path.Dir(dir); up != "."; up = path.Dir(up) {
			if f, ok := scoped[up]; ok {
				ancestors = append([]instructionChainFile{f}, ancestors...)
				if parent == "" {
					parent = up
				}
			}
		}
		chain = append(append(chain, ancestors...), scoped[dir])
		total := 0
		for _, f := range chain {
			total += size(f)
		}
		over[dir] = total > budget
		if total > budget && !over[parent] {
			out = append(out, instructionChain{scope: dir, files: chain, total: total})
		}
	}
	return out
}

func codexChainFinding(chain instructionChain, budget int) lintFinding {
	files := make([]string, 0, len(chain.files))
	for _, f := range chain.files {
		entry := fmt.Sprintf("%s %d", f.path, f.bytes)
		if f.reviews > 0 {
			entry += fmt.Sprintf(" (reviews %d)", f.reviews)
		}
		files = append(files, entry)
	}
	scope := chain.scope
	if !strings.HasPrefix(scope, "the ") {
		scope = "scope " + scope
	}
	return lintFinding{
		Code:     "LINT011",
		Severity: lintWarn,
		Path:     chain.files[len(chain.files)-1].path,
		Message: fmt.Sprintf("Codex reads %d bytes in %s, past %d (lint.codex-chain-bytes; Codex project_doc_max_bytes defaults to %d): %s. Codex drops what passes its limit.",
			chain.total, scope, budget, config.DefaultCodexChainBytes, strings.Join(files, ", ")),
	}
}

func scopedAgentsDocuments(cfg *config.Config, b spec.Bundle, target string, reviews map[string]string) (map[string]instructionChainFile, error) {
	adapter, err := adapters.Resolve(target)
	if err != nil {
		return nil, err
	}
	sess := newProjectPredictingSession()
	sess.StartCapture()
	err = emitAdapter(sess, adapter, b, cfg, false)
	files := sess.StopCapture()
	if err != nil {
		return nil, err
	}
	scoped := map[string]instructionChainFile{}
	for _, f := range files {
		p := filepath.ToSlash(f.Path)
		if path.Base(p) != "AGENTS.md" || path.Dir(p) == "." {
			continue
		}
		dir := path.Dir(p)
		scoped[dir] = instructionChainFile{path: p, bytes: len(f.Content), reviews: len(reviews[dir])}
	}
	return scoped, nil
}

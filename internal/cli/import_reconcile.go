package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
)

type reconciliationEntry struct {
	Action      string `json:"action"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
}

type reconciliationPlan struct {
	Base     string                `json:"base"`
	Migrated string                `json:"migrated"`
	Upstream string                `json:"upstream"`
	Current  string                `json:"current"`
	Entries  []reconciliationEntry `json:"entries"`
}

func newImportReconcileCmd() *cobra.Command {
	var base, migrated, upstream string
	var mappings []string
	var asJSON bool
	var plan reconciliationPlan
	cmd := &cobra.Command{
		Use:     "reconcile",
		Short:   "Plan upstream skill changes after moving a native source tree.",
		Long:    "Compare committed skill trees before and after a migration. --base is the original native tree, --migrated is the first canonical tree, --upstream holds later native changes, and HEAD holds current canonical changes. Map native skill directories to the configured skills source. Reports file additions, removals, updates, and conflicts, including assets. Does not apply or stage changes. Dirty mapped trees must be committed first.",
		Example: "  agnostic-ai import reconcile --base before --migrated migration --upstream main --map .cursor/skills=.agnostic-ai/skills",
		Args:    cobra.NoArgs,
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			release := cancelOnSignal(cmd.Context())
			var err error
			plan, err = planSkillReconciliation(cmd.Context(), base, migrated, upstream, mappings)
			if canceled := release(); err == nil {
				err = canceled
			}
			return err
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if asJSON {
				if err := json.NewEncoder(cmd.OutOrStdout()).Encode(plan); err != nil {
					return fmt.Errorf("write reconciliation plan: %w", err)
				}
				return nil
			}
			// The revisions and the empty-plan line are status, which --quiet
			// drops. The entries are the result and always print.
			if outputFor(cmd).Verbosity >= levelDefault {
				cmd.Printf("base %s\nmigrated %s\nupstream %s\ncurrent %s\n", plan.Base, plan.Migrated, plan.Upstream, plan.Current)
				if len(plan.Entries) == 0 {
					cmd.Println("no upstream skill changes to reconcile")
				}
			}
			for _, entry := range plan.Entries {
				cmd.Printf("%s\t%s\t%s\n", entry.Action, entry.Source, entry.Destination)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "Git revision before the source migration.")
	cmd.Flags().StringVar(&migrated, "migrated", "", "Git revision immediately after the canonical source migration.")
	cmd.Flags().StringVar(&upstream, "upstream", "", "Git revision with later native source changes.")
	cmd.Flags().StringArrayVar(&mappings, "map", nil, "Native-to-canonical skill directory mapping, old=new. Repeat for distinct native trees.")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print revisions and plan entries as JSON.")
	for _, name := range []string{"base", "migrated", "upstream", "map"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}

// checkReconcileMappings refuses a --map value that is no pair of
// distinct project-relative directories, or that repeats a native one.
func checkReconcileMappings(mappings []string) error {
	seen := map[string]bool{}
	for _, mapping := range mappings {
		old, canonical, ok := strings.Cut(mapping, "=")
		if !ok || !reconciliationPath(old) || !reconciliationPath(canonical) || old == canonical || strings.HasPrefix(old, canonical+"/") || strings.HasPrefix(canonical, old+"/") {
			return errs.Coded(errs.CodeFlagConflict, "invalid skill mapping %q: use distinct project-relative directories, old=new", mapping)
		}
		if seen[old] {
			return errs.Coded(errs.CodeFlagConflict, "duplicate native source mapping %q", old)
		}
		seen[old] = true
	}
	return nil
}

func planSkillReconciliation(ctx context.Context, base, migrated, upstream string, mappings []string) (reconciliationPlan, error) {
	plan := reconciliationPlan{Entries: []reconciliationEntry{}}
	if err := checkReconcileMappings(mappings); err != nil {
		return plan, err
	}
	cfg, err := config.Load(".")
	if err != nil {
		return plan, fmt.Errorf("load reconciliation config: %w", err)
	}
	for _, mapping := range mappings {
		if _, canonical, _ := strings.Cut(mapping, "="); canonical != cfg.Sources.Skills {
			return plan, errs.Coded(errs.CodeFlagConflict, "mapping %q: destination must be configured sources.skills %q", mapping, cfg.Sources.Skills)
		}
	}
	for _, revision := range []struct {
		input  string
		flag   string
		output *string
	}{
		{base, "--base", &plan.Base}, {migrated, "--migrated", &plan.Migrated}, {upstream, "--upstream", &plan.Upstream}, {"HEAD", "the current commit", &plan.Current},
	} {
		commit, err := resolveReconciliationRevision(ctx, revision.input, revision.flag)
		if err != nil {
			return plan, err
		}
		*revision.output = commit
	}
	for _, pair := range [][2]string{{plan.Base, plan.Migrated}, {plan.Base, plan.Upstream}, {plan.Migrated, plan.Current}} {
		if _, err := reconciliationGit(ctx, "merge-base", "--is-ancestor", pair[0], pair[1]); err != nil {
			return plan, fmt.Errorf("reconciliation requires %s to be an ancestor of %s: %w", pair[0], pair[1], err)
		}
	}
	canonicalFiles := map[string]bool{}
	owners := map[string]int{}
	for _, mapping := range mappings {
		old, canonical, _ := strings.Cut(mapping, "=")
		status, err := reconciliationGit(ctx, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ":(literal)"+old, ":(literal)"+canonical)
		if err != nil {
			return plan, fmt.Errorf("check mapped trees: %w", err)
		}
		if len(status) > 0 {
			return plan, fmt.Errorf("mapped trees %q and %q have uncommitted changes; commit them before planning", old, canonical)
		}
		trees := make([]map[string]string, 4)
		for i, tree := range []struct{ revision, dir string }{{plan.Base, old}, {plan.Upstream, old}, {plan.Migrated, canonical}, {plan.Current, canonical}} {
			trees[i], err = reconciliationTree(ctx, tree.revision, tree.dir, i < 2)
			if err != nil {
				return plan, err
			}
		}
		for file := range trees[3] {
			canonicalFiles[canonical+"/"+file] = true
		}
		files := map[string]bool{}
		for _, tree := range trees {
			for file := range tree {
				files[file] = true
			}
		}
		for file := range files {
			before, after, initial, current := trees[0][file], trees[1][file], trees[2][file], trees[3][file]
			if before != "" || after != "" {
				owners[canonical+"/"+file]++
			}
			if before != "" && initial == "" {
				return plan, fmt.Errorf("migration %s has no canonical counterpart for %s/%s; choose the complete migration revision", plan.Migrated, old, file)
			}
			if before == after || after == current {
				continue
			}
			action := "update"
			if before == "" {
				action = "add"
			} else if after == "" {
				action = "remove"
			}
			if initial != current || (before == "" && current != "") {
				action = "conflict"
			}
			plan.Entries = append(plan.Entries, reconciliationEntry{action, old + "/" + file, canonical + "/" + file})
		}
	}
	destinations := map[string]int{}
	for _, entry := range plan.Entries {
		destinations[entry.Destination]++
	}
	for i := range plan.Entries {
		if destinations[plan.Entries[i].Destination] > 1 || owners[plan.Entries[i].Destination] > 1 {
			plan.Entries[i].Action = "conflict"
		}
	}
	reconciliationHierarchyConflicts(plan.Entries, canonicalFiles)
	sort.Slice(plan.Entries, func(i, j int) bool { return plan.Entries[i].Source < plan.Entries[j].Source })
	return plan, nil
}

func reconciliationHierarchyConflicts(entries []reconciliationEntry, canonicalFiles map[string]bool) {
	for _, entry := range entries {
		if entry.Action == "remove" {
			delete(canonicalFiles, entry.Destination)
		}
	}
	survivors := make(map[string][]int)
	for file := range canonicalFiles {
		survivors[file] = nil
	}
	for i, entry := range entries {
		if entry.Action != "remove" {
			survivors[entry.Destination] = append(survivors[entry.Destination], i)
		}
	}
	for file, descendants := range survivors {
		for parent := path.Dir(file); parent != "."; parent = path.Dir(parent) {
			if ancestors, ok := survivors[parent]; ok {
				for _, i := range descendants {
					entries[i].Action = "conflict"
				}
				for _, i := range ancestors {
					entries[i].Action = "conflict"
				}
			}
		}
	}
}

func reconciliationPath(value string) bool {
	return value != "" && value != "." && path.Clean(value) == value && !strings.HasPrefix(value, "/") && value != ".." && !strings.HasPrefix(value, "../") && !strings.ContainsAny(value, "\\:\x00\n\r\t")
}

// Blob IDs include content; the mode also detects changes to executable assets.
func reconciliationTree(ctx context.Context, revision, dir string, skillsOnly bool) (map[string]string, error) {
	data, err := reconciliationGit(ctx, "ls-tree", "-rz", revision, "--", ":(literal)"+dir)
	if err != nil {
		return nil, fmt.Errorf("read tree %s:%s: %w", revision, dir, err)
	}
	files := map[string]string{}
	skills := map[string]bool{}
	for _, record := range bytes.Split(data, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		meta, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("read tree %s:%s: invalid Git entry", revision, dir)
		}
		if fields[0] != "100644" && fields[0] != "100755" {
			return nil, fmt.Errorf("read tree %s:%s: unsupported linked or special file %q", revision, dir, name)
		}
		rel := strings.TrimPrefix(name, dir+"/")
		if rel == name {
			return nil, fmt.Errorf("read tree %s:%s: file outside mapped directory %q", revision, dir, name)
		}
		if strings.ContainsAny(rel, "\n\r\t") {
			return nil, fmt.Errorf("read tree %s:%s: unsupported control character in path %q", revision, dir, name)
		}
		files[rel] = meta
		parts := strings.Split(rel, "/")
		if len(parts) == 2 && parts[1] == "SKILL.md" {
			skills[parts[0]] = true
		}
	}
	if skillsOnly {
		for file := range files {
			name, _, _ := strings.Cut(file, "/")
			if !skills[name] {
				delete(files, file)
			}
		}
	}
	return files, nil
}

// resolveReconciliationRevision returns the commit rev names, read for
// flag. It goes by how Git ends, not by its words, which follow the
// locale: with --quiet, exit status 1 and no output means Git found no
// such commit. A Git that does not start, a folder Git finds no
// repository in, and any other failure keep their cause, Git's own
// message included. No error wraps the exit status of Git, which must
// not become the exit status of the CLI.
func resolveReconciliationRevision(ctx context.Context, rev, flag string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", gitquery.Args("--no-optional-locks", "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return strings.TrimSpace(stdout.String()), nil
	}
	gitSays := strings.TrimSpace(stderr.String())
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("resolve revision %q (%s): %w", rev, flag, ctx.Err())
	case !errors.As(err, &exit):
		return "", fmt.Errorf("resolve revision %q (%s): cannot run git: %s", rev, flag, err.Error())
	case exit.ExitCode() == 1 && stdout.Len() == 0 && gitSays == "":
		return "", fmt.Errorf("revision %q not found (%s)", rev, flag)
	}
	// Like gitquery, a folder whose layout Git cannot report is one it
	// finds no repository in, whatever the reason Git gives.
	_, layoutErr := gitquery.LayoutAtFresh(ctx, ".")
	if ctx.Err() != nil {
		return "", fmt.Errorf("resolve revision %q (%s): %w", rev, flag, ctx.Err())
	}
	if layoutErr != nil {
		return "", fmt.Errorf("resolve revision %q (%s): git finds no repository here: %s", rev, flag, gitSays)
	}
	return "", fmt.Errorf("resolve revision %q (%s): git rev-parse: %s: %s", rev, flag, exit.Error(), gitSays)
}

// reconciliationGit runs git and returns its output. A failure is
// reported as text, not wrapped: the exit status of git, such as 128 for
// an unknown revision, must not become the exit status of the CLI.
func reconciliationGit(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", gitquery.Args(append([]string{"--no-optional-locks"}, args...)...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil && ctx.Err() != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], ctx.Err())
	}
	if err != nil {
		return nil, fmt.Errorf("git %s: %s: %s", args[0], err.Error(), strings.TrimSpace(stderr.String()))
	}
	return data, nil
}

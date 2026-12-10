package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func reconcileTestPlan(t *testing.T, base, migrated, upstream string, mappings []string) (reconciliationPlan, error) {
	t.Helper()
	args := []string{"import", "reconcile", "--json", "--base", base, "--migrated", migrated, "--upstream", upstream}
	for _, mapping := range mappings {
		args = append(args, "--map", mapping)
	}
	out, _, err := runSplit(t, args...)
	var plan reconciliationPlan
	if err == nil {
		err = json.Unmarshal([]byte(out), &plan)
	}
	return plan, err
}

func TestImportReconcile_MapsConcurrentSkillChangesWithoutWriting(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\nsources:\n  skills: specs/skills\ntargets: [cursor]\n")
	for _, name := range []string{"edit", "delete", "conflict"} {
		writeFile(t, ".cursor/skills/"+name+"/SKILL.md", "---\nname: "+name+"\n---\nOriginal\n")
	}
	writeFile(t, ".cursor/skills/edit/assets/data.txt", "old asset")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll("specs", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(".cursor/skills", "specs/skills"); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "migrate")
	migrated := git(t, dir, "rev-parse", "HEAD")
	writeFile(t, "specs/skills/conflict/SKILL.md", "canonical edit\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "canonical edit")
	current := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", base)
	writeFile(t, ".cursor/skills/edit/SKILL.md", "upstream edit\n")
	writeFile(t, ".cursor/skills/edit/assets/data.txt", "new asset")
	writeFile(t, ".cursor/skills/add/SKILL.md", "new skill\n")
	writeFile(t, ".cursor/skills/conflict/SKILL.md", "upstream conflict\n")
	git(t, dir, "rm", "-qr", ".cursor/skills/delete")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "upstream")
	upstream := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", current)
	before := git(t, dir, "status", "--porcelain=v1")
	indexPath := git(t, dir, "rev-parse", "--git-path", "index")
	indexBefore, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := NewRootCmd("dev")
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"import", "reconcile", "--base", base, "--migrated", migrated, "--upstream", upstream, "--map", ".cursor/skills=specs/skills"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"add\t.cursor/skills/add/SKILL.md\tspecs/skills/add/SKILL.md",
		"remove\t.cursor/skills/delete/SKILL.md\tspecs/skills/delete/SKILL.md",
		"update\t.cursor/skills/edit/SKILL.md\tspecs/skills/edit/SKILL.md",
		"update\t.cursor/skills/edit/assets/data.txt\tspecs/skills/edit/assets/data.txt",
		"conflict\t.cursor/skills/conflict/SKILL.md\tspecs/skills/conflict/SKILL.md",
		base, migrated, upstream, current,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, &out)
		}
	}
	if after := git(t, dir, "status", "--porcelain=v1"); after != before {
		t.Errorf("status changed: %q -> %q", before, after)
	}
	indexAfter, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(indexBefore, indexAfter) {
		t.Error("index bytes changed")
	}
	if got := readFile(t, "specs/skills/edit/assets/data.txt"); got != "old asset" {
		t.Errorf("asset overwritten: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "specs/skills/add")); !os.IsNotExist(err) {
		t.Errorf("added skill written: %v", err)
	}
}

func TestImportReconcile_UpstreamAdditionsConflictWithMigrationFiles(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
	writeFile(t, "native/base/SKILL.md", "base")
	writeFile(t, ".agnostic-ai/skills/new/SKILL.md", "independent canonical skill")
	writeFile(t, ".agnostic-ai/skills/base/assets/data.txt", "independent canonical asset")
	writeFile(t, ".agnostic-ai/skills/same/SKILL.md", "convergent")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	writeFile(t, ".agnostic-ai/skills/base/SKILL.md", "base")
	git(t, dir, "rm", "-qr", "native")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "migration")
	migrated := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", base)
	writeFile(t, "native/new/SKILL.md", "upstream skill")
	writeFile(t, "native/base/assets/data.txt", "upstream asset")
	writeFile(t, "native/same/SKILL.md", "convergent")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "upstream additions")
	upstream := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", migrated)
	plan, err := reconcileTestPlan(t, base, migrated, upstream, []string{"native=.agnostic-ai/skills"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 2 {
		t.Fatalf("expected two conflicts with convergence omitted: %+v", plan.Entries)
	}
	for _, entry := range plan.Entries {
		if entry.Action != "conflict" {
			t.Errorf("existing canonical destination reported as %+v", entry)
		}
	}
}

func TestImportReconcile_DestinationHierarchy(t *testing.T) {
	cases := []struct {
		name, canonical, nativeBase, upstream, second string
		want                                          string
	}{
		{"canonical ancestor", "skill/assets", "", "skill/assets/data", "", "conflict"},
		{"canonical descendant", "skill/assets/data", "", "skill/assets", "", "conflict"},
		{"canonical non-skill file", "new", "", "new/SKILL.md", "", "conflict"},
		{"proposed ancestor", "", "", "skill/assets", "skill/assets/data", "conflict"},
		{"replace file with directory", "skill/assets", "skill/assets", "skill/assets/data", "", "add"},
		{"replace directory with file", "skill/assets/data", "skill/assets/data", "skill/assets", "", "add"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := setupGitRepo(t)
			testutil.Chdir(t, dir)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
			writeFile(t, "native/skill/SKILL.md", "base")
			if c.nativeBase != "" {
				writeFile(t, "native/"+c.nativeBase, "asset")
			}
			if c.second != "" {
				writeFile(t, "other/skill/SKILL.md", "base")
			}
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-qm", "base")
			base := git(t, dir, "rev-parse", "HEAD")
			writeFile(t, ".agnostic-ai/skills/skill/SKILL.md", "base")
			if c.canonical != "" {
				writeFile(t, ".agnostic-ai/skills/"+c.canonical, "asset")
			}
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-qm", "migration")
			migrated := git(t, dir, "rev-parse", "HEAD")
			git(t, dir, "checkout", "-q", base)
			if c.nativeBase != "" {
				git(t, dir, "rm", "-q", "native/"+c.nativeBase)
			}
			writeFile(t, "native/"+c.upstream, "upstream")
			mappings := []string{"native=.agnostic-ai/skills"}
			if c.second != "" {
				writeFile(t, "other/"+c.second, "upstream")
				mappings = append(mappings, "other=.agnostic-ai/skills")
			}
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-qm", "upstream")
			upstream := git(t, dir, "rev-parse", "HEAD")
			git(t, dir, "checkout", "-q", migrated)
			plan, err := reconcileTestPlan(t, base, migrated, upstream, mappings)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, entry := range plan.Entries {
				if entry.Source == "native/"+c.upstream {
					found = true
					if entry.Action != c.want {
						t.Errorf("hierarchy: %+v, want %s", entry, c.want)
					}
				}
				if c.second != "" && entry.Action != "conflict" {
					t.Errorf("competing destinations: %+v", entry)
				}
			}
			if !found {
				t.Fatalf("upstream addition absent: %+v", plan.Entries)
			}
		})
	}
}

func TestImportReconcile_PreservesCanonicalDeletionAndRecognizesConvergence(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
	for _, name := range []string{"deleted", "same"} {
		writeFile(t, "native/"+name+"/SKILL.md", "original")
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll(".agnostic-ai", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename("native", ".agnostic-ai/skills"); err != nil {
		t.Fatal(err)
	}
	// The imported representation can differ from the native base.
	writeFile(t, ".agnostic-ai/skills/same/SKILL.md", "normalized")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "migrate")
	migrated := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "rm", "-qr", ".agnostic-ai/skills/deleted")
	writeFile(t, ".agnostic-ai/skills/same/SKILL.md", "converged")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "canonical changes")
	current := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", base)
	writeFile(t, "native/deleted/SKILL.md", "upstream edit")
	writeFile(t, "native/same/SKILL.md", "converged")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "upstream")
	upstream := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", current)
	writeFile(t, "unrelated.txt", "staged unrelated change")
	git(t, dir, "add", "unrelated.txt")
	before := git(t, dir, "diff", "--cached")
	var out bytes.Buffer
	cmd := NewRootCmd("dev")
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"import", "reconcile", "--base", base, "--migrated", migrated, "--upstream", upstream, "--map", "native=.agnostic-ai/skills", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var plan reconciliationPlan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 1 || plan.Entries[0].Action != "conflict" || plan.Entries[0].Source != "native/deleted/SKILL.md" {
		t.Errorf("plan: %+v", plan)
	}
	if after := git(t, dir, "diff", "--cached"); after != before {
		t.Errorf("index changed")
	}
	if _, err := os.Stat(".agnostic-ai/skills/deleted"); !os.IsNotExist(err) {
		t.Errorf("resurrected deletion: %v", err)
	}
}

func TestImportReconcile_RejectsUnsafeMappingsAndDirtySources(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
	writeFile(t, "native/example/SKILL.md", "original")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "base")
	for _, mapping := range []string{"../native=.agnostic-ai/skills", "native=/tmp/skills", "native=wrong", "native=native", "native\\skills=.agnostic-ai/skills"} {
		if _, err := reconcileTestPlan(t, "HEAD", "HEAD", "HEAD", []string{mapping}); err == nil {
			t.Errorf("accepted %q", mapping)
		}
	}
	if _, err := reconcileTestPlan(t, "--help", "HEAD", "HEAD", []string{"native=.agnostic-ai/skills"}); err == nil {
		t.Error("accepted invalid revision")
	}
	if _, err := reconcileTestPlan(t, "HEAD", "HEAD", "HEAD", []string{"native=.agnostic-ai/skills"}); err == nil || !strings.Contains(err.Error(), "no canonical counterpart") {
		t.Errorf("incomplete migration: %v", err)
	}
	writeFile(t, "native/example/SKILL.md", "dirty")
	if _, err := reconcileTestPlan(t, "HEAD", "HEAD", "HEAD", []string{"native=.agnostic-ai/skills"}); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Errorf("dirty source: %v", err)
	}
}

func TestImportReconcile_TreeIncludesExecutableAssetsAndRejectsLinks(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "native/space name/SKILL.md", "skill")
	writeFile(t, "native/space name/run.sh", "echo example\n")
	writeFile(t, "native/not-a-skill/asset.txt", "unrelated")
	git(t, dir, "add", ".")
	git(t, dir, "update-index", "--chmod=+x", "native/space name/run.sh")
	git(t, dir, "commit", "-qm", "base")
	tree, err := reconciliationTree(t.Context(), "HEAD", "native", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 || !strings.HasPrefix(tree["space name/run.sh"], "100755 ") {
		t.Errorf("tree: %+v", tree)
	}
	// Build a symlink Git entry without requiring OS symlink privileges.
	git(t, dir, "update-index", "--add", "--cacheinfo", "120000,"+strings.Fields(tree["space name/run.sh"])[2]+",native/space name/link")
	git(t, dir, "commit", "-qm", "link")
	if _, err := reconciliationTree(t.Context(), "HEAD", "native", true); err == nil || !strings.Contains(err.Error(), "unsupported linked") {
		t.Errorf("linked tree: %v", err)
	}
}

func TestImportReconcile_ReportsCompetingMappedSourcesAsConflicts(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
	for _, source := range []string{"left", "right"} {
		writeFile(t, source+"/example/SKILL.md", "original")
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	writeFile(t, ".agnostic-ai/skills/example/SKILL.md", "original")
	git(t, dir, "rm", "-qr", "left", "right")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "migrate")
	migrated := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", base)
	for _, source := range []string{"left", "right"} {
		writeFile(t, source+"/example/SKILL.md", source+" update")
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "upstream")
	upstream := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", migrated)
	plan, err := reconcileTestPlan(t, base, migrated, upstream, []string{"left=.agnostic-ai/skills", "right=.agnostic-ai/skills"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 2 {
		t.Fatalf("entries: %+v", plan.Entries)
	}
	for _, entry := range plan.Entries {
		if entry.Action != "conflict" {
			t.Errorf("entry: %+v", entry)
		}
	}
}

func TestImportReconcile_UnchangedSharedOwnersMakeDestructiveChangesConflict(t *testing.T) {
	for _, c := range []struct {
		name, file string
		remove     bool
		wantCount  int
	}{
		{"delete skill", "SKILL.md", true, 2},
		{"update skill", "SKILL.md", false, 1},
		{"delete asset", "assets/guide.md", true, 1},
		{"update asset", "assets/guide.md", false, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := setupGitRepo(t)
			testutil.Chdir(t, dir)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
			for _, source := range []string{"left", "right"} {
				writeFile(t, source+"/example/SKILL.md", "original")
				writeFile(t, source+"/example/assets/guide.md", "original asset")
			}
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-qm", "shared base")
			base := git(t, dir, "rev-parse", "HEAD")
			writeFile(t, ".agnostic-ai/skills/example/SKILL.md", "original")
			writeFile(t, ".agnostic-ai/skills/example/assets/guide.md", "original asset")
			git(t, dir, "rm", "-qr", "left", "right")
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-qm", "shared migration")
			migrated := git(t, dir, "rev-parse", "HEAD")
			git(t, dir, "checkout", "-q", base)
			changed := "left/example/" + c.file
			if c.remove {
				git(t, dir, "rm", "-q", changed)
			} else {
				writeFile(t, changed, "upstream change")
			}
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-qm", "one owner changes")
			upstream := git(t, dir, "rev-parse", "HEAD")
			git(t, dir, "checkout", "-q", migrated)
			before := git(t, dir, "ls-files", "--stage")
			for _, mappings := range [][]string{{"left=.agnostic-ai/skills", "right=.agnostic-ai/skills"}, {"right=.agnostic-ai/skills", "left=.agnostic-ai/skills"}} {
				plan, err := reconcileTestPlan(t, base, migrated, upstream, mappings)
				if err != nil {
					t.Fatal(err)
				}
				if len(plan.Entries) != c.wantCount {
					t.Fatalf("shared owner entries = %+v, want %d", plan.Entries, c.wantCount)
				}
				for _, entry := range plan.Entries {
					if entry.Action != "conflict" || !strings.HasPrefix(entry.Source, "left/") {
						t.Errorf("unchanged right owner must prevent a destructive left plan: %+v", entry)
					}
				}
			}
			if after := git(t, dir, "ls-files", "--stage"); after != before {
				t.Error("shared-owner planning changed the index")
			}
			if status := git(t, dir, "status", "--porcelain"); status != "" {
				t.Errorf("shared-owner planning changed files: %s", status)
			}
		})
	}
}

func TestImportReconcile_NestedProjectUsesItsConfiguredTrees(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	const project = "apps/demo project"
	writeFile(t, project+"/agnostic-ai.yaml", "version: 1\ntargets: [cursor]\nsources:\n  skills: specs/skills\n")
	writeFile(t, project+"/native/example/SKILL.md", "nested original")
	writeFile(t, "native/unrelated/SKILL.md", "root original")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "nested base and unrelated root")
	base := git(t, dir, "rev-parse", "HEAD")
	writeFile(t, project+"/specs/skills/example/SKILL.md", "nested original")
	writeFile(t, "specs/skills/unrelated/SKILL.md", "root original")
	git(t, dir, "rm", "-qr", project+"/native")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "nested migration")
	migrated := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", base)
	writeFile(t, project+"/native/example/SKILL.md", "nested update")
	writeFile(t, "native/unrelated/SKILL.md", "root update")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "nested and root changes")
	upstream := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", migrated)
	writeFile(t, "native/unrelated/SKILL.md", "uncommitted unrelated root change")
	before := git(t, dir, "status", "--porcelain")
	testutil.Chdir(t, filepath.Join(dir, project))
	plan, err := reconcileTestPlan(t, base, migrated, upstream, []string{"native=specs/skills"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 1 || plan.Entries[0] != (reconciliationEntry{"update", "native/example/SKILL.md", "specs/skills/example/SKILL.md"}) {
		t.Errorf("nested plan must use project-relative trees, excluding root changes: %+v", plan.Entries)
	}
	if after := git(t, dir, "status", "--porcelain"); after != before {
		t.Error("nested planning changed files")
	}
	writeFile(t, "specs/skills/example/SKILL.md", "uncommitted project change")
	if _, err := reconcileTestPlan(t, base, migrated, upstream, []string{"native=specs/skills"}); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Errorf("nested mapped dirty tree must still be rejected: %v", err)
	}
}

// reconciledSkillRepo is a committed project whose skill tree already
// holds everything upstream has, so every plan from HEAD is empty.
func reconciledSkillRepo(t *testing.T) {
	t.Helper()
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
	writeFile(t, "native/example/SKILL.md", "original")
	writeFile(t, ".agnostic-ai/skills/example/SKILL.md", "original")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "base")
}

func runReconcile(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := NewRootCmd("dev")
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"import", "reconcile", "--map", "native=.agnostic-ai/skills"}, args...))
	err := cmd.Execute()
	return out.String(), err
}

// The exit status of git must not become the exit status of the CLI.
func TestImportReconcile_UnknownRevisionNamesItsFlag(t *testing.T) {
	reconciledSkillRepo(t)
	for flag, args := range map[string][]string{
		"--base":     {"--base", "nope", "--migrated", "HEAD", "--upstream", "HEAD"},
		"--migrated": {"--base", "HEAD", "--migrated", "nope", "--upstream", "HEAD"},
		"--upstream": {"--base", "HEAD", "--migrated", "HEAD", "--upstream", "nope"},
	} {
		_, err := runReconcile(t, args...)
		if err == nil {
			t.Fatalf("%s nope: want an error", flag)
		}
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			t.Errorf("%s: the error wraps the exit status of git: %v", flag, err)
		}
		if want := `revision "nope" not found (` + flag + `)`; !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to contain %q", err, want)
		}
	}
}

func TestImportReconcile_EmptyPlanSaysSo(t *testing.T) {
	reconciledSkillRepo(t)
	out, err := runReconcile(t, "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "no upstream skill changes to reconcile") || !strings.Contains(out, "base ") {
		t.Errorf("an empty plan must say so under its revisions:\n%s", out)
	}

	out, err = runReconcile(t, "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD", "--quiet")
	if err != nil {
		t.Fatal(err)
	}
	if out != "" {
		t.Errorf("--quiet printed for an empty plan:\n%s", out)
	}

	out, err = runReconcile(t, "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var plan reconciliationPlan
	if err := json.Unmarshal([]byte(out), &plan); err != nil || plan.Base == "" || plan.Entries == nil {
		t.Errorf("--json must keep its fields: %v\n%s", err, out)
	}
}

// Only a revision Git cannot resolve reads as not found; a folder with
// no repository and a Git that does not start keep their own cause.
func TestImportReconcile_RevisionFailuresKeepTheirCause(t *testing.T) {
	revisions := []string{"--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD"}
	t.Run("unknown revision", func(t *testing.T) {
		reconciledSkillRepo(t)
		_, err := runReconcile(t, "--base", "nope", "--migrated", "HEAD", "--upstream", "HEAD")
		if err == nil || err.Error() != `revision "nope" not found (--base)` {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("not a repository", func(t *testing.T) {
		dir := testutil.TempCwd(t)
		t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
		writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
		_, err := runReconcile(t, revisions...)
		if err == nil {
			t.Fatal("want an error outside a repository")
		}
		if strings.Contains(err.Error(), "not found") || !strings.HasPrefix(err.Error(), `resolve revision "HEAD" (--base): git finds no repository here: `) {
			t.Errorf("err = %v", err)
		}
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			t.Errorf("the error wraps the exit status of git: %v", err)
		}
	})
	t.Run("git not found", func(t *testing.T) {
		reconciledSkillRepo(t)
		t.Setenv("PATH", t.TempDir())
		_, err := runReconcile(t, revisions...)
		if err == nil {
			t.Fatal("want an error without git")
		}
		if strings.Contains(err.Error(), "not found (--base)") || !strings.HasPrefix(err.Error(), `resolve revision "HEAD" (--base): cannot run git: `) {
			t.Errorf("err = %v", err)
		}
	})
}

// A --map value that is malformed, points outside the configured skills
// tree or repeats a native tree is a flag mistake and carries its code.
func TestImportReconcile_BadMappingIsAFlagError(t *testing.T) {
	for _, mapping := range []string{"broken", "other=wrong", "native=.agnostic-ai/skills"} {
		t.Run(mapping, func(t *testing.T) {
			reconciledSkillRepo(t)

			_, err := runReconcile(t, "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD", "--map", mapping)

			if got := errs.CodeOf(err); got != errs.CodeFlagConflict {
				t.Errorf("code = %q, want %s: %v", got, errs.CodeFlagConflict, err)
			}
		})
	}
}

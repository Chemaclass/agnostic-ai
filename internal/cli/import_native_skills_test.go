package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImport_PreservesSharedNativeSkillsAndAssets(t *testing.T) {
	for _, target := range []string{"zed", "warp", "antigravity"} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+target+"]\n")
			const body = "---\nname: deploy\ndescription: Deploy the service.\n---\n\nRead references/checks.txt.\n"
			writeFile(t, ".agents/skills/deploy/SKILL.md", body)
			writeFile(t, ".agents/skills/deploy/references/checks.txt", "Check the service status.\n")
			var output bytes.Buffer
			previous := logOut
			logOut = &output
			t.Cleanup(func() { logOut = previous })

			execCLI(t, "import", target)

			if got := readFile(t, ".agnostic-ai/skills/deploy/SKILL.md"); got != body {
				t.Errorf("skill body = %q, want %q", got, body)
			}
			if got := readFile(t, filepath.Join(dir, ".agnostic-ai/skills/deploy/references/checks.txt")); got != "Check the service status.\n" {
				t.Errorf("skill asset = %q", got)
			}
			if !strings.Contains(output.String(), "imported 1 skill") {
				t.Errorf("summary does not count the skill: %s", output.String())
			}
		})
	}
}

func TestImportAntigravity_PrefersCurrentSkillsAndFallsBackToLegacy(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [antigravity]\n")
	writeFile(t, ".agent/skills/deploy/SKILL.md", "Legacy skill.\n")

	execCLI(t, "import", "antigravity")
	if got := readFile(t, ".agnostic-ai/skills/deploy/SKILL.md"); got != "Legacy skill.\n" {
		t.Errorf("legacy fallback = %q", got)
	}

	writeFile(t, ".agents/skills/deploy/SKILL.md", "Current skill.\n")
	execCLI(t, "import", "antigravity")
	if got := readFile(t, ".agnostic-ai/skills/deploy/SKILL.md"); got != "Current skill.\n" {
		t.Errorf("preferred skill = %q", got)
	}
}

// A target that emits a subset of a skill's frontmatter must not delete
// the rest of it on the way back: an edit made in the tool comes back,
// and the keys the target cannot express stay.
func TestImport_SyncThenImportKeepsSpecFrontmatter(t *testing.T) {
	const spec = "---\nname: gh-issues\ndescription: Walk the open issues.\nargument-hint: \"[--limit N]\"\nallowed-tools: \"Read, Bash(gh *)\"\n---\n\nWalk every open issue.\n"
	for _, target := range []string{"cursor", "copilot", "opencode", "zed", "codex"} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+target+"]\n")
			writeFile(t, ".agnostic-ai/skills/gh-issues/SKILL.md", spec)

			execCLI(t, "sync")
			if !editEmitted(t, dir, "Walk every open issue.", "Walk each open issue.") {
				t.Fatal("no emitted file holds the skill body")
			}
			execCLI(t, "import", target)

			got := readFile(t, ".agnostic-ai/skills/gh-issues/SKILL.md")
			frontmatter, _, _ := strings.Cut(strings.TrimPrefix(spec, "---\n"), "---\n")
			for _, want := range []string{"---\n" + frontmatter + "---\n", "Walk each open issue."} {
				if !strings.Contains(got, want) {
					t.Errorf("spec after sync, edit, and import lacks %q:\n%s", want, got)
				}
			}
		})
	}
}

// The same guarantee on the agent surface: every importer that writes an
// agent spec over one already on disk keeps the keys its target drops.
func TestImport_SyncThenImportKeepsAgentSpecFrontmatter(t *testing.T) {
	const spec = "---\nname: reviewer\ndescription: Review the diff.\ntools: [Read, Grep]\neffort: high\n---\n\nReview what changed.\n"
	for _, target := range []string{"antigravity", "cline", "kiro", "qoder", "warp"} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+target+"]\n")
			writeFile(t, ".agnostic-ai/agents/reviewer.md", spec)

			execCLI(t, "sync")
			edited := editEmitted(t, dir, "Review what changed.", "Review every change.")
			var before map[string]string
			if target == "kiro" {
				before = snapshotEmitted(t, dir)
			}
			execCLI(t, "import", target)

			got := readFile(t, ".agnostic-ai/agents/reviewer.md")
			toolsKey := "tools:"
			if target == "kiro" {
				toolsKey = "can:"
			}
			wants := []string{toolsKey, "effort:"}
			if edited {
				wants = append(wants, "Review every change.")
			}
			for _, key := range wants {
				if !strings.Contains(got, key) {
					t.Errorf("%s dropped from the spec after sync and import:\n%s", key, got)
				}
			}
			if target == "kiro" {
				execCLI(t, "sync")
				assertEmittedEqual(t, before, snapshotEmitted(t, dir))
			}
		})
	}
}

// editEmitted replaces old with new in every file sync wrote under dir,
// and reports whether one held it.
func editEmitted(t *testing.T, dir, old, new string) bool {
	t.Helper()
	edited := 0
	for rel, content := range snapshotEmitted(t, dir) {
		if strings.Contains(content, old) {
			writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), strings.Replace(content, old, new, 1))
			edited++
		}
	}
	return edited > 0
}

func TestImportCodex_ImportsEditsWithoutGeneratedSkillHeader(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/skills/example/SKILL.md", "---\nname: example\ndescription: An example.\n---\n\nShared instructions.\n")
	execCLI(t, "sync")
	path := ".agents/skills/example/SKILL.md"
	native := readFile(t, path)
	writeFile(t, path, strings.Replace(native, "Shared instructions.", "Edited Codex instructions.", 1))
	execCLI(t, "import", "codex")
	canonical := readFile(t, ".agnostic-ai/skills/example/SKILL.md")
	if !strings.Contains(canonical, "Edited Codex instructions.") || !strings.Contains(canonical, "Shared instructions.") {
		t.Errorf("import lost authored instructions: %s", canonical)
	}
	if strings.Contains(canonical, "Generated by agnostic-ai") {
		t.Errorf("import included generated provenance in the source: %s", canonical)
	}
}

func TestImportCodex_SyncThenImportKeepsOmittedSkillFields(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	const path = ".agnostic-ai/skills/review/SKILL.md"
	writeFile(t, path, "---\nname: review\ndescription: Review code.\nargument-hint: '[file]'\nallowed-tools: [Read]\neffort: high\n---\n\nReview.\n")
	execCLI(t, "sync")
	execCLI(t, "import", "codex")
	got := readFile(t, path)
	for _, field := range []string{"argument-hint: '[file]'", "allowed-tools: [Read]", "effort: high"} {
		if !strings.Contains(got, field) {
			t.Errorf("omitted skill field %s missing after import:\n%s", field, got)
		}
	}
}

func TestImportCodex_SyncThenImportSkipsGeneratedSkillAssets(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	const path = ".agnostic-ai/skills/demo/SKILL.md"
	const source = "---\nname: demo\ndescription: Demo skill. Use when testing.\ndisable-model-invocation: true\n---\nBody.\n"
	writeFile(t, path, source)
	execCLI(t, "sync")
	before := snapshotEmitted(t, dir)
	execCLI(t, "import", "codex")
	if got := readFile(t, path); got != source {
		t.Errorf("source changed after import:\n%s", got)
	}
	if _, err := os.Stat(".agnostic-ai/skills/demo/agents/openai.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("generated asset imported: %v", err)
	}
	execCLI(t, "sync")
	assertEmittedEqual(t, before, snapshotEmitted(t, dir))
	execCLI(t, "sync", "--check")
}

func TestImportCodex_SkipsGeneratedAssetsInFreshAndMergedSkills(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing bool
		native   string
	}{
		{name: "fresh", native: ".agents/skills/demo"},
		{name: "merged", existing: true, native: ".agents/skills/demo"},
		{name: "legacy", existing: true, native: ".codex/skills/demo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
			const skill = "---\nname: demo\ndescription: Demo.\n---\n\nBody.\n"
			if tc.existing {
				writeFile(t, ".agnostic-ai/skills/demo/SKILL.md", skill)
			}
			writeFile(t, filepath.Join(tc.native, "SKILL.md"), skill)
			writeFile(t, filepath.Join(tc.native, "agents/openai.yaml"), header.Line(header.FormatYAML)+"policy:\n  allow_implicit_invocation: false\n")
			writeFile(t, filepath.Join(tc.native, "agents/custom.yaml"), "custom: keep\n")
			quoted := map[string]string{
				"references/header.md": "# Generated headers\n\nExample: `Generated by agnostic-ai`.\n",
				"scripts/header.sh":    "#!/bin/sh\nprintf '%s\\n' 'Generated by agnostic-ai'\n",
			}
			for rel, body := range quoted {
				writeFile(t, filepath.Join(tc.native, rel), body)
			}
			execCLI(t, "import", "codex")
			for rel, body := range quoted {
				got, err := os.ReadFile(filepath.Join(".agnostic-ai/skills/demo", rel))
				if err != nil || string(got) != body {
					t.Errorf("quoted marker asset %s = %q, err %v", rel, got, err)
				}
			}
			if tc.existing {
				source := readFile(t, ".agnostic-ai/skills/demo/SKILL.md")
				for _, asset := range []string{"references", "scripts"} {
					if !strings.Contains(source, "- "+asset) {
						t.Errorf("quoted marker asset %s not recorded:\n%s", asset, source)
					}
				}
			}
			if _, err := os.Stat(".agnostic-ai/skills/demo/agents/openai.yaml"); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("generated asset imported: %v", err)
			}
			if got := readFile(t, ".agnostic-ai/skills/demo/agents/custom.yaml"); got != "custom: keep\n" {
				t.Errorf("hand-written asset = %q", got)
			}
		})
	}
}

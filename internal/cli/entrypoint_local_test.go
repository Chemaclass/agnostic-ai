package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const (
	sharedInstructions = "# Shared\n\nShared line.\n"
	localInstructions  = "Local line.\n"
)

// syncWithLocalInstructions writes a project whose shared and local
// AGNOSTIC_AI.md both hold text, then runs a real sync.
func syncWithLocalInstructions(t *testing.T, targets string) {
	t.Helper()
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: "+targets+"\n")
	writeFile(t, filepath.Join(".agnostic-ai", "rules", "r1.md"), "---\nname: r1\n---\nRule line.\n")
	writeAgnosticFile(t, sharedInstructions)
	writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), localInstructions)
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
}

func TestSync_AppendsProjectLocalInstructionsToEveryEntryPoint(t *testing.T) {
	syncWithLocalInstructions(t, "[claude, codex, gemini, junie]")

	for _, path := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", filepath.Join(".junie", "AGENTS.md")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s not written: %v", path, err)
		}
		got := string(data)
		shared, local := strings.Index(got, "Shared line."), strings.Index(got, "Local line.")
		if shared < 0 || local < 0 || local < shared {
			t.Errorf("%s: want the local text after the shared text:\n%s", path, got)
		}
		if rules := strings.Index(got, adapters.RulesEndMarker); rules >= 0 && local < rules {
			t.Errorf("%s: want the local text after the rules block:\n%s", path, got)
		}
	}
}

func TestSync_KeepsProjectLocalInstructionsOutOfTheSharedSource(t *testing.T) {
	syncWithLocalInstructions(t, "[claude]")

	data, err := os.ReadFile(adapters.AgnosticEntryPointPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != sharedInstructions {
		t.Errorf("AGNOSTIC_AI.md changed:\n%s", data)
	}
}

func TestSyncCheck_CleanWithProjectLocalInstructions(t *testing.T) {
	syncWithLocalInstructions(t, "[claude, codex]")

	if out, err := runCLI(t, "sync", "--check"); err != nil {
		t.Errorf("sync --check after sync: %v\n%s", err, out)
	}
}

func TestSyncCheck_ReportsDriftWhenProjectLocalInstructionsChange(t *testing.T) {
	syncWithLocalInstructions(t, "[claude]")
	writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), "Changed local line.\n")

	if out, err := runCLI(t, "sync", "--check"); err == nil {
		t.Errorf("sync --check passed after the local instructions changed:\n%s", out)
	}
}

// Import reads the entry points sync wrote. The local text is private, so
// neither the mirrored AGNOSTIC_AI.md nor a sliced rule may absorb it.
func TestImport_KeepsProjectLocalInstructionsOutOfSharedSpecs(t *testing.T) {
	syncWithLocalInstructions(t, "[claude, codex, gemini]")
	// Drop the rules block so the slicers read the whole file, the path a
	// hand-edited or rule-less entry point takes.
	for _, path := range []string{"AGENTS.md", "GEMINI.md"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		stripped := adapters.StripGeneratedAppendices(string(data))
		stripped += "\n" + adapters.LocalStartMarker + "\n\nLocal line.\n\n" + adapters.LocalEndMarker + "\n"
		writeFile(t, path, stripped)
	}

	if _, err := mirrorMainFile(".", "CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := sliceMainFileByH2(".", "GEMINI.md", filepath.Join(".agnostic-ai", "rules")); err != nil {
		t.Fatal(err)
	}
	if _, err := importCodexRules(".", filepath.Join(".agnostic-ai", "rules"), config.Sources{}, importCodexOpts{}); err != nil {
		t.Fatal(err)
	}

	// The local layer is the source of that text; only the shared specs
	// must stay free of it.
	err := filepath.WalkDir(".agnostic-ai", func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && path == filepath.FromSlash(defaultProjectUser) {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), "Local line.") {
			t.Errorf("%s absorbed the local instructions:\n%s", path, data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWatchDirs_IncludesProjectLocalDir(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), localInstructions)

	cfg, _, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(".", defaultProjectUser)
	if slices.Contains(watchDirs(".", cfg), want) {
		return
	}
	t.Errorf("watchDirs missing %s\ngot %v", want, watchDirs(".", cfg))
}

func TestPlanWatchResync_ProjectLocalInstructionsForceFull(t *testing.T) {
	dir := setupIncrementalFixture(t)
	testutil.Chdir(t, dir)

	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md")
	plan := planWatchResync(".", cfg, b, []string{local}, []string{"claude", "cursor"})
	if !plan.full {
		t.Errorf("a local instructions edit must force a full re-sync, got %+v", plan)
	}
	if strings.Contains(plan.reason, "unrecognized") {
		t.Errorf("local instructions are a known input, got reason %q", plan.reason)
	}
}

// `outputs.<target>.rules-file` naming the target's own entry point is the
// legacy layout: the adapter owns that file and the central writer skips
// it. The local text still belongs in the file the tool reads.
func TestSync_AppendsProjectLocalInstructionsToLegacyRulesFileEntryPoint(t *testing.T) {
	for _, tc := range []struct{ target, path string }{
		{"claude", "CLAUDE.md"},
		{"codex", "AGENTS.md"},
		{"gemini", "GEMINI.md"},
		{"copilot", filepath.Join(".github", "copilot-instructions.md")},
	} {
		t.Run(tc.target, func(t *testing.T) {
			testutil.TempCwd(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+tc.target+"]\noutputs:\n  "+tc.target+":\n    rules-file: "+filepath.ToSlash(tc.path)+"\n")
			writeFile(t, filepath.Join(".agnostic-ai", "rules", "r1.md"), "---\nname: r1\n---\nRule line.\n")
			writeAgnosticFile(t, sharedInstructions)
			writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), "Local line.\n\n::target "+tc.target+"\nFenced line.\n::end\n\n::target cursor\nForeign line.\n::end\n")
			if out, err := runCLI(t, "sync"); err != nil {
				t.Fatalf("sync: %v\n%s", err, out)
			}

			data, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatalf("%s not written: %v", tc.path, err)
			}
			got := string(data)
			rules, local := strings.Index(got, "Rule line."), strings.Index(got, "Local line.")
			if rules < 0 || local < 0 || local < rules {
				t.Errorf("%s: want the local text after the rule bodies:\n%s", tc.path, got)
			}
			if !strings.Contains(got, adapters.LocalStartMarker) || !strings.Contains(got, "Fenced line.") {
				t.Errorf("%s: want the marked local block with its %s fence:\n%s", tc.path, tc.target, got)
			}
			if strings.Contains(got, "Foreign line.") {
				t.Errorf("%s: a fence for another target leaked:\n%s", tc.path, got)
			}
			if out, err := runCLI(t, "sync", "--check"); err != nil {
				t.Errorf("sync --check after sync: %v\n%s", err, out)
			}
		})
	}
}

// Two targets whose legacy rules-file is one shared AGENTS.md write the
// same merged document. A local fence for one of them must reach both
// writes alike, as in the central shared file, or they collide.
func TestSync_SharedLegacyRulesFileKeepsOneLocalView(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex, amp]\noutputs:\n  codex:\n    rules-file: AGENTS.md\n  amp:\n    rules-file: AGENTS.md\n")
	writeFile(t, filepath.Join(".agnostic-ai", "rules", "r1.md"), "---\nname: r1\n---\nRule line.\n")
	writeAgnosticFile(t, sharedInstructions)
	writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), "Local line.\n\n::target codex\nCodex line.\n::end\n")
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	data, err := os.ReadFile("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Codex line.") {
		t.Errorf("AGENTS.md: want the codex fence kept for its codex reader:\n%s", data)
	}
}

// With no rule for the legacy document to concatenate, the adapter still
// owns the entry point and the central writer still skips it, so the
// local text alone must keep the file written.
func TestSync_LegacyRulesFileEntryPointWithoutRulesKeepsLocalInstructions(t *testing.T) {
	scoped := "---\nname: go-only\nglobs: \"**/*.go\"\n---\nScoped line.\n"
	for _, tc := range []struct{ name, target, path, rule string }{
		{"claude", "claude", "CLAUDE.md", ""},
		{"codex", "codex", "AGENTS.md", ""},
		{"gemini", "gemini", "GEMINI.md", ""},
		{"copilot", "copilot", filepath.Join(".github", "copilot-instructions.md"), ""},
		{"copilot scoped rules only", "copilot", filepath.Join(".github", "copilot-instructions.md"), scoped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.TempCwd(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+tc.target+"]\noutputs:\n  "+tc.target+":\n    rules-file: "+filepath.ToSlash(tc.path)+"\n")
			if tc.rule != "" {
				writeFile(t, filepath.Join(".agnostic-ai", "rules", "go-only.md"), tc.rule)
			}
			writeAgnosticFile(t, sharedInstructions)
			writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), localInstructions)
			if out, err := runCLI(t, "sync"); err != nil {
				t.Fatalf("sync: %v\n%s", err, out)
			}

			data, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatalf("%s not written: %v", tc.path, err)
			}
			if !strings.Contains(string(data), adapters.LocalStartMarker) || !strings.Contains(string(data), "Local line.") {
				t.Errorf("%s: want the marked local block:\n%s", tc.path, data)
			}
			if strings.Contains(string(data), "Scoped line.") {
				t.Errorf("%s: a scoped rule belongs in its own file:\n%s", tc.path, data)
			}
			if out, err := runCLI(t, "sync", "--check"); err != nil {
				t.Errorf("sync --check after sync: %v\n%s", err, out)
			}
		})
	}
}

func syncWithSharedInstructions(t *testing.T, shared, rule string) string {
	t.Helper()
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex, gemini]\n")
	writeFile(t, filepath.Join(".agnostic-ai", "rules", "r1.md"), "---\nname: r1\n---\n"+rule)
	writeAgnosticFile(t, shared)
	writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), localInstructions)
	out, err := runCLI(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	return out
}

func TestSync_KeepsInstructionsThatMentionAMarker(t *testing.T) {
	start, end := adapters.LocalStartMarker, adapters.LocalEndMarker
	cases := map[string]string{
		"inline code": "# Team rules\nSync wraps private text in `" + start + "` markers.\n## Testing\nRun the unit tests.\n## Release\nTag from main only.\n",
		"prose":       "# Team rules\nSync wraps private text in " + start + " markers.\n## Testing\nRun the unit tests.\n## Release\nTag from main only.\n",
		"fenced pair": "# Team rules\n\n```markdown\n" + start + "\nRun the unit tests.\n" + end + "\n```\n\n## Release\nTag from main only.\n",
	}
	for name, shared := range cases {
		t.Run(name, func(t *testing.T) {
			syncWithSharedInstructions(t, shared, "Rule mentions `"+start+"` too.\n\nRule tail.\n")
			for _, path := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"} {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				for _, want := range []string{"Run the unit tests.", "Tag from main only.", "Local line."} {
					if !strings.Contains(string(data), want) {
						t.Errorf("%s lost %q:\n%s", path, want, data)
					}
				}
			}
			agents, _ := os.ReadFile("AGENTS.md")
			if !strings.Contains(string(agents), "Rule tail.") {
				t.Errorf("AGENTS.md lost the rule text after the marker:\n%s", agents)
			}
			if out, err := runCLI(t, "sync", "--check"); err != nil {
				t.Errorf("sync --check after sync: %v\n%s", err, out)
			}
		})
	}
}

func TestSync_NotesAStartMarkerWithoutEndAndKeepsTheText(t *testing.T) {
	shared := "# Team rules\n\n" + adapters.LocalStartMarker + "\n\n## Testing\nRun the unit tests.\n"
	out := syncWithSharedInstructions(t, shared, "Rule line.\n")
	for _, path := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "Run the unit tests.") || !strings.Contains(string(data), "Local line.") {
			t.Errorf("%s lost text after the unterminated marker:\n%s", path, data)
		}
	}
	if !strings.Contains(out, adapters.AgnosticEntryPointPath+": "+adapters.LocalStartMarker+" has no end marker") {
		t.Errorf("sync printed no note for the unterminated marker:\n%s", out)
	}
	if out, err := runCLI(t, "sync", "--check"); err != nil {
		t.Errorf("sync --check after sync: %v\n%s", err, out)
	}
}

func TestImport_NeverCopiesProjectLocalInstructionsIntoTheSources(t *testing.T) {
	const private = "PRIVATE-LOCAL-LINE"
	local := adapters.LocalStartMarker
	shapes := []struct {
		name, shared, rule, local string
		edit                      func(string) string
		changesNatives            bool
	}{
		{name: "plain", shared: "# Team\n\nBody.\n", rule: "Rule line.\n"},
		{name: "list item fence in a rule", shared: "# Team\n\nBody.\n", rule: "Steps:\n\n- ```sh\n  make test\n  ```\n\nRule tail.\n"},
		{name: "unclosed fence in the body", shared: "# Team\n\nExample:\n\n```sh\nmake test\n", rule: "Rule line.\n"},
		{name: "indented markers", shared: "# Team\n\nBody.\n", rule: "Rule line.\n", edit: func(s string) string {
			s = strings.ReplaceAll(s, local, "  "+local)
			return strings.ReplaceAll(s, adapters.LocalEndMarker, "  "+adapters.LocalEndMarker)
		}},
		{name: "start without end", shared: "# Team\n\nBody.\n", rule: "Rule line.\n", edit: func(s string) string {
			return strings.ReplaceAll(s, adapters.LocalEndMarker+"\n", "")
		}},
		{name: "local file shows its own pair", shared: "# Team\n\nBody.\n", rule: "Rule line.\n",
			local: private + "\n\n```md\n" + local + "\nx\n" + adapters.LocalEndMarker + "\n```\n\n" + private + "-B\n"},
		{name: "local file shows its own end", shared: "# Team\n\nBody.\n", rule: "Rule line.\n",
			local: private + "\n\n```md\n" + adapters.LocalEndMarker + "\n```\n\n" + private + "-B\n"},
		{name: "rule shows the rules pair", shared: "# Team\n\nBody.\n",
			rule: "Rule head.\n\n```\n" + adapters.RulesStartMarker + "\nx\n" + adapters.RulesEndMarker + "\n```\n\nRule tail.\n"},
		{name: "unclosed fence and a fence added after the block", shared: "# Team\n\nExample:\n\n```sh\nmake test\n", rule: "Rule line.\n", changesNatives: true, edit: func(s string) string {
			return s + "\n```\nafter\n```\n"
		}},
	}
	natives := []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"}
	for _, shape := range shapes {
		for _, tool := range []string{"codex", "claude", "gemini", "all"} {
			for _, overwrite := range []bool{false, true} {
				name := shape.name + "/" + tool
				if overwrite {
					name += "/overwrite"
				}
				t.Run(name, func(t *testing.T) {
					testutil.TempCwd(t)
					writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex, gemini]\n")
					writeFile(t, filepath.Join(".agnostic-ai", "rules", "r1.md"), "---\nname: r1\n---\n"+shape.rule)
					writeAgnosticFile(t, shape.shared)
					localText := shape.local
					if localText == "" {
						localText = private + "\n"
					}
					writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), localText)
					if out, err := runCLI(t, "sync"); err != nil {
						t.Fatalf("sync: %v\n%s", err, out)
					}
					synced := map[string]string{}
					for _, path := range natives {
						data, err := os.ReadFile(path)
						if err != nil {
							t.Fatal(err)
						}
						synced[path] = string(data)
						if shape.edit != nil {
							writeFile(t, path, shape.edit(string(data)))
						}
					}
					args := []string{"import", tool}
					if overwrite {
						args = append(args, "--overwrite")
					}
					out, err := runCLI(t, args...)
					if err != nil {
						t.Fatalf("import: %v\n%s", err, out)
					}
					if shape.name == "start without end" && !strings.Contains(out, local+" has no end marker; import drops the text after it") {
						t.Errorf("import printed no note for the start without end:\n%s", out)
					}
					if out, err := runCLI(t, "sync"); err != nil {
						t.Fatalf("second sync: %v\n%s", err, out)
					}
					_ = filepath.WalkDir(".agnostic-ai", func(path string, d fs.DirEntry, err error) error {
						if err == nil && d.IsDir() && path == filepath.FromSlash(defaultProjectUser) {
							return filepath.SkipDir
						}
						if err != nil || d.IsDir() {
							return err
						}
						if data, _ := os.ReadFile(path); strings.Contains(string(data), private) {
							t.Errorf("%s holds the private line:\n%s", path, data)
						}
						return nil
					})
					if shape.changesNatives {
						return
					}
					for _, path := range natives {
						data, _ := os.ReadFile(path)
						if string(data) != synced[path] {
							t.Errorf("%s changed after sync, import, sync:\nbefore:\n%s\nafter:\n%s", path, synced[path], data)
						}
					}
				})
			}
		}
	}
}

func TestSync_NotesAStartMarkerWithoutEndInARuleAndTheLocalFile(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, filepath.Join(".agnostic-ai", "rules", "r1.md"), "---\nname: r1\n---\nSteps:\n"+adapters.RulesStartMarker+"\nRule tail.\n")
	writeAgnosticFile(t, "# Team\n")
	writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), adapters.LocalStartMarker+"\nLocal tail.\n")
	out, err := runCLI(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	for _, want := range []string{
		".agnostic-ai/rules/r1.md: " + adapters.RulesStartMarker + " has no end marker",
		adapters.ProjectLocalEntryPointPath + ": " + adapters.LocalStartMarker + " has no end marker",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("sync printed no %q note:\n%s", want, out)
		}
	}
	data, _ := os.ReadFile("AGENTS.md")
	for _, want := range []string{"Rule tail.", "Local tail."} {
		if !strings.Contains(string(data), want) {
			t.Errorf("AGENTS.md lost %q:\n%s", want, data)
		}
	}
}

func TestImport_NotesALocalMarkerExampleItDrops(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeAgnosticFile(t, "# Team\n\nLocal text looks like:\n\n```md\n"+adapters.LocalStartMarker+"\nexample\n"+adapters.LocalEndMarker+"\n```\n")
	writeFile(t, filepath.Join(defaultProjectUser, "AGNOSTIC_AI.md"), "PRIVATE-LOCAL-LINE\n")
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	out, err := runCLI(t, "import", "codex", "--overwrite")
	if err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if !strings.Contains(out, "AGENTS.md: a local block inside a code example was dropped") {
		t.Errorf("import printed no note for the dropped example:\n%s", out)
	}
	if data, _ := os.ReadFile(filepath.Join(".agnostic-ai", "AGNOSTIC_AI.md")); strings.Contains(string(data), "PRIVATE-LOCAL-LINE") {
		t.Errorf("shared file holds the private line:\n%s", data)
	}
}

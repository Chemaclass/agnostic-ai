package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func explainLookupProject(t *testing.T) {
	t.Helper()
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "tone.md"), "---\nname: tone\ndescription: Tone.\nalwaysApply: true\n---\n\nBe kind.\n")
}

func TestExplain_FindsASpecByItsPathUnderTheSpecRoot(t *testing.T) {
	explainLookupProject(t)
	for _, args := range [][]string{{"explain", "rules/tone.md"}, {"explain", "rules/tone.md", "--layers"}} {
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !strings.Contains(out, ".agnostic-ai/rules/tone.md") {
			t.Errorf("%v does not name the spec:\n%s", args, out)
		}
	}
}

func TestExplain_FindsAUniqueSpecByNameStemOrSkillFolder(t *testing.T) {
	explainLookupProject(t)
	writeFile(t, filepath.Join(".agnostic-ai", "skills", "greet", "SKILL.md"), "---\nname: greet\ndescription: Use to greet.\n---\n\nSay hi.\n")
	firstLine := func(args ...string) string {
		t.Helper()
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		line, _, _ := strings.Cut(out, "\n")
		return line
	}
	root, err := filepath.Abs(".agnostic-ai")
	if err != nil {
		t.Fatal(err)
	}
	for full, short := range map[string][]string{
		".agnostic-ai/rules/tone.md":         {"tone", "rules/tone", ".agnostic-ai/rules/tone", filepath.Join(root, "rules", "tone")},
		".agnostic-ai/skills/greet/SKILL.md": {"greet", "skills/greet", ".agnostic-ai/skills/greet", filepath.Join(root, "skills", "greet")},
	} {
		want := firstLine("explain", full)
		for _, input := range short {
			if got := firstLine("explain", input); got != want {
				t.Errorf("explain %s starts with %q, want %q", input, got, want)
			}
		}
	}
}

func TestExplain_ListsTheSpecsThatShareAName(t *testing.T) {
	explainLookupProject(t)
	writeFile(t, filepath.Join(".agnostic-ai", "skills", "tone", "SKILL.md"), "---\nname: tone\ndescription: Use to set the tone.\n---\n\nBe kind.\n")
	out, err := runCLI(t, "explain", "tone")
	if err == nil || !strings.Contains(err.Error(), "Did you mean: .agnostic-ai/rules/tone.md, .agnostic-ai/skills/tone/SKILL.md") {
		t.Errorf("explain tone: %v\n%s", err, out)
	}
}

func TestExplain_SuggestsASpecByFileName(t *testing.T) {
	explainLookupProject(t)
	out, err := runCLI(t, "explain", "tone.md")
	if err == nil || !strings.Contains(err.Error(), "Did you mean: .agnostic-ai/rules/tone.md") {
		t.Errorf("explain tone.md: %v\n%s", err, out)
	}
}

func TestExplain_AnUnknownErrorCodeNamesThePublicPage(t *testing.T) {
	explainLookupProject(t)
	_, err := runCLI(t, "explain", "AAI-999")
	if err == nil || !strings.Contains(err.Error(), "https://agnostic-ai.org/docs/errors/") {
		t.Errorf("explain AAI-999: %v", err)
	}
}

func TestExplain_LayersPicksTheProjectSpecAmongItsLayers(t *testing.T) {
	explainLookupProject(t)
	writeFile(t, filepath.Join(".agnostic-ai", "local", "rules", "tone.md"), "Also be brief.\n")
	out, err := runCLI(t, "explain", "rules/tone.md", "--layers")
	if err != nil || !strings.Contains(out, ".agnostic-ai/local/rules/tone.md") {
		t.Errorf("explain --layers: %v\n%s", err, out)
	}
}

func TestExplain_AFileAtTheGivenPathWinsOverTheSpecRoot(t *testing.T) {
	explainLookupProject(t)
	writeFile(t, filepath.Join("rules", "tone.md"), "Not a spec.\n")
	_, err := runCLI(t, "explain", "rules/tone.md")
	if err == nil || !strings.Contains(err.Error(), "exists but is not loaded as a spec") {
		t.Errorf("explain rules/tone.md: %v", err)
	}
}

func TestExplain_EverySpecViewFindsAUniqueSpecByShortName(t *testing.T) {
	_, source := userAgentTestHome(t)
	explainLookupProject(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [claude]\n")
	writeFile(t, filepath.Join(source, "rules", "tone.md"), "---\nname: tone\ndescription: Tone.\n---\n\nBe kind.\n")
	for _, tc := range []struct {
		name  string
		flags []string
		full  string
	}{
		{"default", nil, ".agnostic-ai/rules/tone.md"},
		{"layers", []string{"--layers"}, ".agnostic-ai/rules/tone.md"},
		{"user scope", []string{"--scope", "user"}, "rules/tone.md"},
	} {
		want, err := runCLI(t, append([]string{"explain", tc.full}, tc.flags...)...)
		if err != nil {
			t.Fatalf("%s: explain %s: %v\n%s", tc.name, tc.full, err, want)
		}
		for _, input := range []string{"tone", "rules/tone"} {
			got, err := runCLI(t, append([]string{"explain", input}, tc.flags...)...)
			if err != nil || got != want {
				t.Errorf("%s: explain %s: %v\ngot:\n%s\nwant:\n%s", tc.name, input, err, got, want)
			}
		}
	}
}

func TestExplain_AFileAtTheTypedPathWinsOverAShortName(t *testing.T) {
	_, source := userAgentTestHome(t)
	explainLookupProject(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [claude]\n")
	writeFile(t, filepath.Join(source, "rules", "tone.md"), "---\nname: tone\ndescription: Tone.\n---\n\nBe kind.\n")
	writeFile(t, filepath.Join(source, "rules", "tone"), "Not a spec.\n")
	writeFile(t, filepath.Join(".agnostic-ai", "rules", "tone"), "Not a spec.\n")
	for _, args := range [][]string{
		{"explain", "--scope", "user", "rules/tone"},
		{"explain", ".agnostic-ai/rules/tone"},
		{"explain", ".agnostic-ai/rules/tone", "--layers"},
	} {
		out, err := runCLI(t, args...)
		if err == nil || !strings.Contains(err.Error(), "exists but is not loaded as a spec") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
}

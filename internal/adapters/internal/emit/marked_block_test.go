package emit

import (
	"reflect"
	"testing"
)

func TestStripAuthoredAppendices_MarkerMentions(t *testing.T) {
	t.Parallel()
	start, end := LocalStartMarker, LocalEndMarker
	cases := map[string]string{
		"prose":       "# Rules\nSync wraps private text in " + start + " markers.\n## Testing\nRun the tests.\n",
		"inline code": "# Rules\nSync wraps private text in `" + start + "` markers.\n## Testing\nRun the tests.\n",
		"fenced pair": "# Rules\n\n```markdown\n" + start + "\nprivate\n" + end + "\n```\n\n## Testing\nRun the tests.\n",
		"tilde fence": "# Rules\n\n~~~\n" + start + "\n~~~\n\n## Testing\nRun the tests.\n",
		"indented":    "# Rules\n\n    " + start + "\n    private\n    " + end + "\n\n## Testing\n",
		"end only":    "# Rules\n\n" + end + "\n\n## Testing\nRun the tests.\n",
		"start only":  "# Rules\n\n" + start + "\n\n## Testing\nRun the tests.\n",
		"list fence":  "# Rules\n\n- ```md\n  " + start + "\n  ```\n\n" + start + "\n\n## Testing\n",
		"other pairs": "# Rules\n\nUse `" + RulesStartMarker + "` and `" + MemoryEndMarker + "`.\n\n## Testing\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := StripAuthoredAppendices(body); got != body {
				t.Errorf("got %q, want unchanged", got)
			}
		})
	}
}

func TestStripAuthoredBlock_StripsBlocksOnTheirOwnLines(t *testing.T) {
	t.Parallel()
	start, end := LocalStartMarker, LocalEndMarker
	cases := []struct{ name, body, want string }{
		{"one block", "# Shared\n\n" + start + "\n\nPrivate.\n\n" + end + "\n", "# Shared\n"},
		{"block between text", "# Shared\n\n" + start + "\n\nPrivate.\n\n" + end + "\n\n## After\n", "# Shared\n\n## After\n"},
		{"two blocks", "# A\n\n" + start + "\none\n" + end + "\n\n# B\n\n" + start + "\ntwo\n" + end + "\n\n# C\n", "# A\n\n# B\n\n# C\n"},
		{"fenced example before block", "# A\n\n```\n" + start + "\n```\n\n" + start + "\nprivate\n" + end + "\n", "# A\n\n```\n" + start + "\n```\n"},
		{"unclosed fence inside block", "# A\n\n" + start + "\n```\nprivate\n" + end + "\n", "# A\n"},
		{"stale start before block", "# A\n\n" + start + "\nkept\n\n" + start + "\nprivate\n" + end + "\n", "# A\n\n" + start + "\nkept\n"},
		{"crlf", "# Shared\r\n\r\n" + start + "\r\n\r\nPrivate.\r\n\r\n" + end + "\r\n\r\n## After\r\n", "# Shared\r\n\r\n## After\r\n"},
		{"crlf mention", "# Shared\r\nSee `" + start + "`.\r\n## After\r\n", "# Shared\r\nSee `" + start + "`.\r\n## After\r\n"},
		{"start and end in separate fences", "A\n\n```\n" + start + "\n```\n\nTEAM\n\n```\n" + end + "\n```\n", "A\n\n```\n" + start + "\n```\n\nTEAM\n\n```\n" + end + "\n```\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := stripAuthoredBlock(tc.body, start, end); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStripGeneratedAppendices_ReadsNativeFilesLiberally(t *testing.T) {
	t.Parallel()
	start, end := LocalStartMarker, LocalEndMarker
	block := start + "\n\nPRIVATE\n\n" + end + "\n"
	cases := []struct{ name, body, want string }{
		{"prose mention", "# A\nSee `" + start + "`.\n\n" + block, "# A\nSee `" + start + "`.\n"},
		{"fenced example pair is dropped, never kept over the private block", "# A\n\n```\n" + start + "\nexample\n" + end + "\n```\n\n" + block, "# A\n\n```\n\n```\n"},
		{"fenced start before block runs to the block end", "# A\n\n```\n" + start + "\n```\n\n" + block, "# A\n\n```\n"},
		{"block shows its own pair in a fence", "# A\n\n" + start + "\n\nPRIVATE-A\n\n```md\n" + start + "\nx\n" + end + "\n```\n\nPRIVATE-B\n\n" + end + "\n", "# A\n"},
		{"block shows its own end in a fence", "# A\n\n" + start + "\n\nPRIVATE-A\n\n```\n" + end + "\n```\n\nPRIVATE-B\n\n" + end + "\n", "# A\n"},
		{"unclosed fence before block and a fence after it", "# A\n\n```sh\nmake\n\n" + block + "\n```\nafter\n```\n", "# A\n\n```sh\nmake\n\n```\nafter\n```\n"},
		{"list item fence", "# A\n\n- ```sh\n  make test\n  ```\n\n" + block, "# A\n\n- ```sh\n  make test\n  ```\n"},
		{"quoted fence", "# A\n\n> ```sh\n> make test\n> ```\n\n" + block, "# A\n\n> ```sh\n> make test\n> ```\n"},
		{"unclosed fence", "# A\n\n```sh\nmake test\n\n" + block, "# A\n\n```sh\nmake test\n"},
		{"fence closed inside a block", "# A\n\n```sh\n\n" + start + "\n\n```\nPRIVATE\n" + end + "\n", "# A\n\n```sh\n"},
		{"indented markers", "# A\n\n  " + start + "\nPRIVATE\n  " + end + "\n", "# A\n"},
		{"start without end", "# A\n\n" + start + "\nPRIVATE\n", "# A\n"},
		{"stale start before block", "# A\n\n" + start + "\nstale\n\n" + block, "# A\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := StripGeneratedAppendices(tc.body); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAppendLocalInstructions_KeepsBodyThatMentionsMarker(t *testing.T) {
	t.Parallel()
	body := "# Rules\n\nA rule body may cite `" + LocalStartMarker + "`.\n\n## Testing\n"
	want := body + "\n" + LocalStartMarker + "\n\nPrefer tabs.\n\n" + LocalEndMarker + "\n"
	once := AppendLocalInstructions(body, "Prefer tabs.")
	if once != want {
		t.Fatalf("got %q, want %q", once, want)
	}
	if twice := AppendLocalInstructions(once, "Prefer tabs."); twice != once {
		t.Errorf("block stacked on repeated append:\nonce  %q\ntwice %q", once, twice)
	}
}

func TestAppendLocalInstructions_DoesNotStackAfterUnterminatedStart(t *testing.T) {
	t.Parallel()
	body := "# Rules\n\n" + LocalStartMarker + "\nold text\n"
	once := AppendLocalInstructions(body, "Prefer tabs.")
	if twice := AppendLocalInstructions(once, "Prefer tabs."); twice != once {
		t.Errorf("block stacked on repeated append:\nonce  %q\ntwice %q", once, twice)
	}
}

func TestUnterminatedNativeMarkers(t *testing.T) {
	t.Parallel()
	body := "# A\n  " + LocalStartMarker + "\nPRIVATE\n"
	if got := UnterminatedNativeMarkers(body); !reflect.DeepEqual(got, []string{LocalStartMarker}) {
		t.Errorf("got %v", got)
	}
}

func TestMarkedBlockInner(t *testing.T) {
	t.Parallel()
	body := "Mention `" + RulesStartMarker + "` first.\n\n" + RulesStartMarker + "\n\n## Rules\n\n" + RulesEndMarker + "\n"
	inner, ok := MarkedBlockInner(body, RulesStartMarker, RulesEndMarker)
	if !ok || inner != "\n\n## Rules\n\n" {
		t.Errorf("got %q, %v", inner, ok)
	}
	if _, ok := MarkedBlockInner("Mention `"+RulesStartMarker+"` only.\n", RulesStartMarker, RulesEndMarker); ok {
		t.Error("an inline mention is not a block")
	}
}

func TestUnterminatedGeneratedMarkers(t *testing.T) {
	t.Parallel()
	body := "# Rules\nSee `" + MemoryStartMarker + "`.\n" + LocalStartMarker + "\nkept\n\n" + RulesStartMarker + "\nx\n" + RulesEndMarker + "\n"
	want := []string{LocalStartMarker}
	if got := UnterminatedGeneratedMarkers(body); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestStripMarkedBlock_RulesBlockThatShowsItsOwnPair(t *testing.T) {
	t.Parallel()
	start, end := RulesStartMarker, RulesEndMarker
	body := "# A\n\n" + start + "\n\nRule head.\n\n```\n" + start + "\nx\n" + end + "\n```\n\nRule tail.\n\n" + end + "\n"
	if got := stripMarkedBlock(body, start, end); got != "# A\n" {
		t.Errorf("got %q", got)
	}
}

func TestLocalBlockInCodeFence(t *testing.T) {
	t.Parallel()
	start, end := LocalStartMarker, LocalEndMarker
	block := start + "\n\nPRIVATE\n\n" + end + "\n"
	cases := []struct {
		name, body string
		want       bool
	}{
		{"plain block", "# A\n\n" + block, false},
		{"no block", "# A\n", false},
		{"block that shows its own pair", "# A\n\n" + start + "\n```\n" + start + "\nx\n" + end + "\n```\n" + end + "\n", false},
		{"fenced example in the shared text", "# A\n\n```\n" + start + "\nexample\n" + end + "\n```\n\n" + block, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := LocalBlockInCodeFence(tc.body); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

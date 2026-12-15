package importer

import (
	"testing"
)

func TestImportPortableAgentKey_KeepsANativeValueItCannotMap(t *testing.T) {
	for _, src := range []string{
		"---\nmax_turns: lots\n---\n\nBody.\n",
		"---\nmax_turns: 3\nmaxTurns: 4\n---\n\nBody.\n",
		"---\nname: a\n---\n\nBody.\n",
	} {
		if got, _ := importPortableAgentKey([]byte(src), "", "gemini", "max_turns", "maxTurns", false); string(got) != src {
			t.Errorf("changed %q to %q", src, got)
		}
	}
	out, err := importPortableAgentKey([]byte("---\nname: a # keep\nmax_turns: 3 # turns\n---\n\nBody.\n"), "", "gemini", "max_turns", "maxTurns", false)
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if want := "---\nname: a # keep\nmaxTurns: 3 # turns\n---\n\nBody.\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

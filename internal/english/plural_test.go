package english

import "testing"

func TestPlural_AddsTheSuffixForEveryCountButOne(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{0: "s", 1: "", 2: "s"} {
		if got := Plural(n); got != want {
			t.Errorf("Plural(%d) = %q, want %q", n, got, want)
		}
	}
}

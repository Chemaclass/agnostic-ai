package textedit

import (
	"fmt"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/preview"
)

// DiffBodyMax caps the changed lines shown per file so a large rewrite does
// not flood CI logs. Past it, a summary line reports the remainder.
const DiffBodyMax = 200

// QuotedDiff renders changed lines and applies quote to each when provided.
func QuotedDiff(path, haveLabel, wantLabel, have, want string, create bool, maxLines int, quote func(string) string) string {
	before, after := preview.Display(path, have), preview.Display(path, want)
	if have != want && before.Text == after.Text && (before.Hidden || after.Hidden) {
		return fmt.Sprintf("--- %s\n+++ %s\nsensitive value changed; contents hidden\n", haveLabel, wantLabel)
	}
	var haveLines []string
	if !create {
		haveLines = SplitLines(before.Text)
	}
	return QuotedLabeledDiff(haveLabel, wantLabel, haveLines, SplitLines(after.Text), maxLines, quote)
}

// QuotedLabeledDiff renders changed lines in one hunk with the given labels.
func QuotedLabeledDiff(haveLabel, wantLabel string, haveLines, wantLines []string, maxLines int, quote func(string) string) string {
	p := CommonPrefix(haveLines, wantLines)
	s := 0
	for s < len(haveLines)-p && s < len(wantLines)-p &&
		haveLines[len(haveLines)-1-s] == wantLines[len(wantLines)-1-s] {
		s++
	}
	removed := haveLines[p : len(haveLines)-s]
	added := wantLines[p : len(wantLines)-s]

	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n", haveLabel)
	fmt.Fprintf(&b, "+++ %s\n", wantLabel)
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", p+1, len(removed), p+1, len(added))

	shown := 0
	body := len(removed) + len(added)
	write := func(mark string, lines []string) {
		for _, ln := range lines {
			if shown >= maxLines {
				return
			}
			if quote != nil {
				ln = quote(ln)
			}
			fmt.Fprintf(&b, "%s%s\n", mark, ln)
			shown++
		}
	}
	write("-", removed)
	write("+", added)
	if body > maxLines {
		fmt.Fprintf(&b, "... %d more changed line%s truncated\n", body-maxLines, english.Plural(body-maxLines))
	}
	return b.String()
}

// CommonPrefix returns the count of leading lines a and b share.
func CommonPrefix(a, b []string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

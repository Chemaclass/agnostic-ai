package markdown

import (
	"fmt"
	"regexp"
	"strings"
)

// H2Heading matches a `## heading` line and captures its title.
var H2Heading = regexp.MustCompile(`^##[ \t]+(.+?)[ \t]*$`)

// FoldText returns captured with each section of body that held lacks
// appended, the titles of those sections, and the titles held already
// has: an edited section comes back as a second copy. held is captured,
// plus any view rendered from it.
func FoldText(captured, heldText, body string) (string, []string, []string) {
	var added, titles, twice []string
	// A code example that quotes a section does not capture it, so a
	// section without a fence is looked for outside code examples.
	have := collapseSpace(heldText)
	prose := collapseSpace(WithoutCodeFences(heldText))
	held := map[string]bool{}
	for _, section := range h2Sections(heldText) {
		held[sectionTitle(section)] = true
	}
	for _, section := range h2Sections(body) {
		in := prose
		if WithoutCodeFences(section) != section {
			in = have
		}
		if strings.Contains(in, collapseSpace(section)) {
			continue
		}
		added = append(added, section)
		titles = append(titles, fmt.Sprintf("%q", sectionTitle(section)))
		if held[sectionTitle(section)] {
			twice = append(twice, fmt.Sprintf("%q", sectionTitle(section)))
		}
	}
	if len(added) == 0 {
		return captured, nil, nil
	}
	return strings.TrimRight(captured, "\n") + "\n\n" + strings.Join(added, "\n\n") + "\n", titles, twice
}

// WithoutCodeFences returns text with every fenced code block removed.
func WithoutCodeFences(text string) string {
	lines := strings.Split(text, "\n")
	fenced := FencedLines(lines)
	var kept []string
	for i, line := range lines {
		if !fenced[i] {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

func h2Sections(body string) []string {
	var sections []string
	var current []string
	flush := func() {
		if s := strings.TrimSpace(strings.Join(current, "\n")); s != "" {
			sections = append(sections, s)
		}
		current = nil
	}
	lines := strings.Split(body, "\n")
	fenced := FencedLines(lines)
	for i, line := range lines {
		if !fenced[i] && H2Heading.MatchString(line) {
			flush()
		}
		current = append(current, line)
	}
	flush()
	return sections
}

func sectionTitle(section string) string {
	first, _, _ := strings.Cut(section, "\n")
	return strings.TrimSpace(strings.TrimLeft(first, "#"))
}

// collapseSpace reduces every run of whitespace to one space, so a section
// that differs from the body only in line wrapping still counts as held.
func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

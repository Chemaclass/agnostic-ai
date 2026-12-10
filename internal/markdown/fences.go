package markdown

import "strings"

type FenceLineKind uint8

const (
	FenceOutside FenceLineKind = iota
	FenceOpen
	FenceContent
	FenceClose
)

// FenceLine describes one line. Indent and Info are set on opening lines.
type FenceLine struct {
	Kind   FenceLineKind
	Indent int
	Info   string
}

// Fences scans top-level CommonMark code fences in line order. Its zero
// value starts outside a fence. An unclosed fence runs to the end of input.
type Fences struct {
	marker byte
	length int
}

// Scan classifies a line without its newline and advances the scanner.
func (f *Fences) Scan(line string) FenceLine {
	indent, run, info := fenceRun(line)
	if f.length > 0 {
		if len(run) >= f.length && run[0] == f.marker && strings.Trim(info, " \t") == "" {
			*f = Fences{}
			return FenceLine{Kind: FenceClose}
		}
		return FenceLine{Kind: FenceContent}
	}
	if !opensFence(run, info) {
		return FenceLine{Kind: FenceOutside}
	}
	f.marker, f.length = run[0], len(run)
	return FenceLine{Kind: FenceOpen, Indent: indent, Info: strings.Trim(info, " \t")}
}

// OpeningFenceMarker returns the delimiter of a valid opening line, or "".
func OpeningFenceMarker(line string) string {
	_, marker, info := fenceRun(line)
	if !opensFence(marker, info) {
		return ""
	}
	return marker
}

func opensFence(marker, info string) bool {
	return len(marker) >= 3 && (marker[0] != '`' || !strings.Contains(info, "`"))
}

func fenceRun(line string) (indent int, run, info string) {
	for indent < min(3, len(line)) && line[indent] == ' ' {
		indent++
	}
	rest := line[indent:]
	if len(rest) < 3 || rest[0] != '`' && rest[0] != '~' {
		return 0, "", ""
	}
	n := 1
	for n < len(rest) && rest[n] == rest[0] {
		n++
	}
	return indent, rest[:n], strings.TrimSuffix(rest[n:], "\r")
}

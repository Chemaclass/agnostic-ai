package emit

import (
	"slices"
	"strings"
)

// generatedBlockMarkers pairs the start and end marker of every block
// sync wraps around generated text in an entry-point file.
var generatedBlockMarkers = [][2]string{
	{ModelTiersStartMarker, ModelTiersEndMarker},
	{OverviewStartMarker, OverviewEndMarker},
	{MemoryStartMarker, MemoryEndMarker},
	{LocalStartMarker, LocalEndMarker},
	{ReviewsStartMarker, ReviewsEndMarker},
	{RulesStartMarker, RulesEndMarker},
	{AgentsStartMarker, AgentsEndMarker},
	{builtinSkillsStartMarker, builtinSkillsEndMarker},
}

// markerReading says how a marker scan treats text it cannot place.
// Authored text risks losing the author's words, so a block needs a
// start at column 0 and an end, and an end closes the nearest start.
// A native file risks leaking generated or private text into the
// sources, so a marker may be indented, the first start runs to the
// next end, and a start without an end runs to the end of the file.
type markerReading int

const (
	authoredText markerReading = iota
	nativeFile
)

type markedBlock struct {
	start, end           int
	innerStart, innerEnd int
}

type markedLine struct {
	text           string
	offset, next   int
	isStart, isEnd bool
}

func scanMarkedLines(body, startMarker, endMarker string, reading markerReading) []markedLine {
	var lines []markedLine
	offset := 0
	for raw := range strings.SplitAfterSeq(body, "\n") {
		text := strings.TrimRight(raw, "\r\n")
		marker := strings.TrimRight(text, " \t")
		if reading == nativeFile {
			marker = strings.TrimLeft(marker, " \t")
		}
		lines = append(lines, markedLine{
			text:    text,
			offset:  offset,
			next:    offset + len(raw),
			isStart: marker == startMarker,
			isEnd:   marker == endMarker,
		})
		offset += len(raw)
	}
	return lines
}

// markedBlocks finds the blocks startMarker and endMarker delimit in
// body: each marker alone on its line, outside fenced code. A marker in
// prose or inline code is a mention. unterminated counts the starts
// left without an end.
func markedBlocks(body, startMarker, endMarker string, reading markerReading) (blocks []markedBlock, unterminated int) {
	lines := scanMarkedLines(body, startMarker, endMarker, reading)
	if reading == nativeFile {
		return nativeBlocks(body, lines, startMarker != LocalStartMarker)
	}
	open := -1
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		switch {
		case open >= 0 && line.isEnd:
			blocks = append(blocks, newMarkedBlock(lines[open], startMarker, line.offset, line.next))
			open = -1
		case line.isStart:
			if open >= 0 {
				unterminated++
			}
			open = i
		case open < 0:
			if closer := closedFenceEnd(lines, i); closer > i {
				i = closer
			}
		}
	}
	if open >= 0 {
		unterminated++
	}
	return blocks, unterminated
}

// nativeBlocks reads a file sync wrote, where a block may hold text
// that shows its own markers. Nested pairs are counted, and a block
// ends at the last end marker before the next start. A start without
// an end runs to the end of the file. The private local block ignores
// code fences, so no fence can hide it and let its text reach the
// sources.
func nativeBlocks(body string, lines []markedLine, skipFences bool) (blocks []markedBlock, unterminated int) {
	startMarker := ""
	for i := 0; i < len(lines); i++ {
		if !lines[i].isStart {
			if skipFences {
				if closer := hidingFenceEnd(lines, i); closer > i {
					i = closer
				}
			}
			continue
		}
		if startMarker == "" {
			startMarker = strings.TrimSpace(lines[i].text)
		}
		depth, end := 0, -1
		for j := i; j < len(lines) && end < 0; j++ {
			switch {
			case lines[j].isStart:
				depth++
			case lines[j].isEnd:
				if depth--; depth == 0 {
					end = j
				}
			}
		}
		if end < 0 {
			unterminated++
			blocks = append(blocks, newMarkedBlock(lines[i], startMarker, len(body), len(body)))
			break
		}
		for k := end + 1; k < len(lines) && !lines[k].isStart; k++ {
			if lines[k].isEnd {
				end = k
			}
		}
		blocks = append(blocks, newMarkedBlock(lines[i], startMarker, lines[end].offset, lines[end].next))
		i = end
	}
	return blocks, unterminated
}

func newMarkedBlock(start markedLine, startMarker string, innerEnd, end int) markedBlock {
	inner := start.offset + strings.Index(start.text, startMarker) + len(startMarker)
	return markedBlock{start: start.offset, end: end, innerStart: inner, innerEnd: innerEnd}
}

// closedFenceEnd returns the closing line of a fenced code block opened
// at line i, or -1 when line i opens none or the fence never closes.
// Authored text treats every marker inside a closed fence as code.
func closedFenceEnd(lines []markedLine, i int) int {
	_, fence := openingCodeFence(fenceContent(lines[i].text))
	if fence == "" {
		return -1
	}
	for j := i + 1; j < len(lines); j++ {
		if closesCodeFence(fenceContent(lines[j].text), fence) {
			return j
		}
	}
	return -1
}

// hidingFenceEnd returns the closing line of a fenced code block opened
// at line i, or -1 when line i opens none. A fence that never closes is
// no fence. Nor is one that holds a start marker whose end comes after
// the fence with no other start between: that marker begins a real
// block, and the fence closer came from inside it.
func hidingFenceEnd(lines []markedLine, i int) int {
	_, fence := openingCodeFence(fenceContent(lines[i].text))
	if fence == "" {
		return -1
	}
	closer := -1
	for j := i + 1; j < len(lines); j++ {
		if closesCodeFence(fenceContent(lines[j].text), fence) {
			closer = j
			break
		}
	}
	if closer < 0 {
		return -1
	}
	pending := false
	for _, line := range lines[i+1 : closer] {
		switch {
		case line.isStart:
			pending = true
		case line.isEnd:
			pending = false
		}
	}
	if !pending {
		return closer
	}
	for _, line := range lines[closer+1:] {
		if line.isStart {
			return closer
		}
		if line.isEnd {
			return -1
		}
	}
	return closer
}

// fenceContent drops the blockquote and list item prefixes and the
// indent before a line's content, so a fence inside a list item or a
// quote opens and closes like one at column 0.
func fenceContent(line string) string {
	for {
		rest := strings.TrimLeft(line, " \t")
		switch {
		case strings.HasPrefix(rest, ">"):
			rest = rest[1:]
		case len(rest) > 1 && strings.ContainsRune("-*+", rune(rest[0])) && (rest[1] == ' ' || rest[1] == '\t'):
			rest = rest[2:]
		default:
			digits := len(rest) - len(strings.TrimLeft(rest, "0123456789"))
			if digits == 0 || digits > 9 || len(rest) < digits+2 || !strings.ContainsRune(".)", rune(rest[digits])) || (rest[digits+1] != ' ' && rest[digits+1] != '\t') {
				return rest
			}
			rest = rest[digits+2:]
		}
		line = rest
	}
}

// LocalBlockInCodeFence reports whether a native file holds a local
// block that sits inside a code fence. Import drops such a block anyway,
// so private text never reaches the sources, and it may be an example
// the author meant to keep.
func LocalBlockInCodeFence(body string) bool {
	if !strings.Contains(body, LocalStartMarker) {
		return false
	}
	lines := scanMarkedLines(body, LocalStartMarker, LocalEndMarker, nativeFile)
	all, _ := nativeBlocks(body, lines, false)
	outside, _ := nativeBlocks(body, lines, true)
	return !slices.Equal(all, outside)
}

// MarkedBlockInner returns the text inside the first block startMarker
// and endMarker delimit in a native file (see markerReading).
func MarkedBlockInner(body, startMarker, endMarker string) (string, bool) {
	blocks, _ := markedBlocks(body, startMarker, endMarker, nativeFile)
	if len(blocks) == 0 {
		return "", false
	}
	return body[blocks[0].innerStart:blocks[0].innerEnd], true
}

// UnterminatedGeneratedMarkers returns each generated-block start marker
// alone on a line of authored body with no end marker after it. Sync
// keeps the text after such a marker.
func UnterminatedGeneratedMarkers(body string) []string {
	return unterminatedMarkers(body, authoredText)
}

// UnterminatedNativeMarkers returns each generated-block start marker in
// a native file with no end marker after it. Import drops the text
// after such a marker.
func UnterminatedNativeMarkers(body string) []string {
	return unterminatedMarkers(body, nativeFile)
}

func unterminatedMarkers(body string, reading markerReading) []string {
	var found []string
	for _, pair := range generatedBlockMarkers {
		if _, open := markedBlocks(body, pair[0], pair[1], reading); open > 0 {
			found = append(found, pair[0])
		}
	}
	return found
}

// stripMarkedBlock removes every block startMarker and endMarker
// delimit in a native file (markers included).
func stripMarkedBlock(body, startMarker, endMarker string) string {
	return stripBlocks(body, startMarker, endMarker, nativeFile)
}

// stripAuthoredBlock removes every block startMarker and endMarker
// delimit in authored text, or in a body sync rendered from it.
func stripAuthoredBlock(body, startMarker, endMarker string) string {
	return stripBlocks(body, startMarker, endMarker, authoredText)
}

func stripBlocks(body, startMarker, endMarker string, reading markerReading) string {
	if !strings.Contains(body, startMarker) {
		return body
	}
	blocks, _ := markedBlocks(body, startMarker, endMarker, reading)
	if len(blocks) == 0 {
		return body
	}
	newline := "\n"
	if strings.Contains(body, "\r\n") {
		newline = "\r\n"
	}
	for _, block := range slices.Backward(blocks) {
		body = joinAroundBlock(body[:block.start], body[block.end:], newline)
	}
	return body
}

func joinAroundBlock(head, tail, newline string) string {
	head = strings.TrimRight(head, "\r\n")
	tail = strings.TrimLeft(tail, "\r\n")
	switch {
	case head == "":
		return tail
	case tail == "":
		return head + newline
	}
	return head + newline + newline + tail
}

// StripAuthoredAppendices is StripGeneratedAppendices for authored text:
// a marker the author only mentions, or a start without an end, keeps
// the text around it.
func StripAuthoredAppendices(body string) string {
	for _, pair := range generatedBlockMarkers {
		body = stripAuthoredBlock(body, pair[0], pair[1])
	}
	return restoreImportInlines(body)
}

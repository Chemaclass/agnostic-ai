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

type markedBlock struct {
	start, end           int
	innerStart, innerEnd int
}

// markedBlocks finds the blocks sync writes: a start marker line closed
// by a later end marker line, each marker alone on its line and outside
// fenced code. A marker inside prose or code is a mention, and an end
// pairs with the nearest start before it, so a start without an end
// never claims the text after it. Fences are not tracked inside a
// block, so an unclosed fence in generated text cannot hide its end.
func markedBlocks(body, startMarker, endMarker string) (blocks []markedBlock, unterminated int) {
	var fence string
	open, openStart, openInner := false, 0, 0
	offset := 0
	for _, raw := range strings.SplitAfter(body, "\n") {
		next := offset + len(raw)
		line := strings.TrimRight(raw, "\r\n")
		switch {
		case fence != "":
			if closesCodeFence(line, fence) {
				fence = ""
			}
		case strings.TrimRight(line, " \t") == startMarker:
			if open {
				unterminated++
			}
			open, openStart, openInner = true, offset, offset+len(startMarker)
		case strings.TrimRight(line, " \t") == endMarker && open:
			blocks = append(blocks, markedBlock{start: openStart, end: next, innerStart: openInner, innerEnd: offset})
			open = false
		case !open:
			_, fence = openingCodeFence(line)
		}
		offset = next
	}
	if open {
		unterminated++
	}
	return blocks, unterminated
}

// MarkedBlockInner returns the text between the first well-formed
// startMarker and endMarker block in body (see markedBlocks).
func MarkedBlockInner(body, startMarker, endMarker string) (string, bool) {
	blocks, _ := markedBlocks(body, startMarker, endMarker)
	if len(blocks) == 0 {
		return "", false
	}
	return body[blocks[0].innerStart:blocks[0].innerEnd], true
}

// UnterminatedGeneratedMarkers returns each generated-block start marker
// that sits alone on a line of body with no end marker after it. Sync
// keeps the text after such a marker.
func UnterminatedGeneratedMarkers(body string) []string {
	var found []string
	for _, pair := range generatedBlockMarkers {
		if _, open := markedBlocks(body, pair[0], pair[1]); open > 0 {
			found = append(found, pair[0])
		}
	}
	return found
}

// stripMarkedBlock removes every well-formed startMarker and endMarker
// block (markers included) from body, see markedBlocks. Returns body
// unchanged when there is none.
func stripMarkedBlock(body, startMarker, endMarker string) string {
	blocks, _ := markedBlocks(body, startMarker, endMarker)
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

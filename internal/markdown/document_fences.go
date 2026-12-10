package markdown

import (
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// FencedLines reports which lines belong to fenced code blocks, including
// their delimiters and fences inside lists and block quotes.
func FencedLines(lines []string) []bool {
	inside := make([]bool, len(lines))
	var fences Fences
	mayContainHTML := false
	for i, line := range lines {
		if fences.length == 0 {
			mayContainHTML = mayContainHTML || strings.Contains(line, "<")
			backtickAt, tildeAt := strings.Index(line, "```"), strings.Index(line, "~~~")
			if backtickAt > 0 || tildeAt > 0 || mayContainHTML && (backtickAt == 0 || tildeAt == 0) {
				// Markdown containers and raw HTML can change what a delimiter means.
				clear(inside)
				ctx := parser.NewContext()
				ctx.Set(fencedLinesKey, inside)
				fencedDocument.Parse(text.NewReader([]byte(strings.Join(lines, "\n"))), parser.WithContext(ctx))
				return inside
			}
		}
		inside[i] = fences.Scan(line).Kind != FenceOutside
	}
	return inside
}

var fencedLinesKey = parser.NewContextKey()

var fencedDocument = func() parser.Parser {
	blocks := parser.DefaultBlockParsers()
	fence := parser.NewFencedCodeBlockParser()
	for i, block := range blocks {
		if block.Value == fence {
			blocks[i].Value = fenceLineRecorder{fence}
			break
		}
	}
	return parser.NewParser(parser.WithBlockParsers(blocks...), parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...))
}()

type fenceLineRecorder struct{ parser.BlockParser }

func (r fenceLineRecorder) Open(parent ast.Node, reader text.Reader, ctx parser.Context) (ast.Node, parser.State) {
	node, state := r.BlockParser.Open(parent, reader, ctx)
	if node != nil {
		recordFenceLine(reader, ctx)
	}
	return node, state
}

func (r fenceLineRecorder) Continue(node ast.Node, reader text.Reader, ctx parser.Context) parser.State {
	recordFenceLine(reader, ctx)
	return r.BlockParser.Continue(node, reader, ctx)
}

func recordFenceLine(reader text.Reader, ctx parser.Context) {
	line, _ := reader.Position()
	ctx.Get(fencedLinesKey).([]bool)[line] = true
}

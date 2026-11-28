package preview

import (
	"path/filepath"
	"strings"
)

func frontmatter(path, body string) Result {
	lines := strings.SplitAfter(body, "\n")
	end := 1
	for end < len(lines) && strings.TrimSpace(lines[end]) != "---" {
		end++
	}
	if end == len(lines) {
		return withheld()
	}
	front := structured("yaml", strings.Join(lines[1:end], ""))
	tailBody := strings.Join(lines[end+1:], "")
	tail := markdown(tailBody)
	if strings.ToLower(filepath.Ext(path)) != ".md" {
		tail = Display("preview.txt", tailBody)
	}
	if front.Withheld || tail.Withheld {
		return withheld()
	}
	if !front.Hidden && !tail.Hidden {
		return Result{Text: body}
	}
	return Result{Text: lines[0] + front.Text + lines[end] + tail.Text, Hidden: true}
}

// markdown withholds prose that labels a credential, since a value in a
// table, a tag, or a sentence has no structure to redact it from. Fenced
// structured blocks are otherwise redacted in place.
func markdown(body string) Result {
	if labelsCredential(body) {
		return withheld()
	}
	lines := strings.SplitAfter(body, "\n")
	hidden := false
	for i := 0; i < len(lines); i++ {
		line := unquotedLine(lines[i])
		if !strings.HasPrefix(line, "```") && !strings.HasPrefix(line, "~~~") {
			continue
		}
		count := len(line) - len(strings.TrimLeft(line, line[:1]))
		marker := line[:count]
		// The tag is the first word, in any case: `JSON`, `json title=x`.
		format, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(line[count:])), " ")
		switch format {
		case "json5":
			format = "jsonc"
		case "json", "jsonc", "yaml", "yml", "toml", "sh", "bash":
		default:
			continue
		}
		end := i + 1
		for end < len(lines) {
			closing := unquotedLine(lines[end])
			if strings.HasPrefix(closing, marker) && strings.Trim(closing, marker[:1]) == "" {
				break
			}
			end++
		}
		block := strings.Join(lines[i+1:end], "")
		if strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
			// A quoted block cannot be redacted in place, so it is
			// shown only when it holds nothing to redact.
			var plain strings.Builder
			for _, quoted := range lines[i+1 : end] {
				plain.WriteString(unquotedLine(quoted) + "\n")
			}
			if Display("preview."+format, plain.String()).Hidden {
				return withheld()
			}
			i = end
			continue
		}
		safe := Display("preview."+format, block)
		if safe.Withheld {
			return safe
		}
		if safe.Hidden {
			lines[i+1] = safe.Text
			for j := i + 2; j < end; j++ {
				lines[j] = ""
			}
			hidden = true
		}
		i = end
	}
	return Result{Text: strings.Join(lines, ""), Hidden: hidden}
}

// unquotedLine is a line without the space around it or the `>` marks
// of a blockquote it sits in.
func unquotedLine(line string) string {
	line = strings.TrimSpace(line)
	for strings.HasPrefix(line, ">") {
		line = strings.TrimSpace(line[1:])
	}
	return line
}

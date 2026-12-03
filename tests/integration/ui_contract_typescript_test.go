package integration

import (
	"fmt"
	"maps"
	"regexp"
	"strings"
)

type typeScriptContract map[string]typeScriptObject

type typeScriptObject struct {
	bases  []string
	fields typeScriptFields
}

type typeScriptFields map[string]typeScriptMember

type typeScriptMember struct {
	fields    typeScriptFields
	reference string
}

const typeScriptString = `"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|` + "`(?:\\\\.|[^`\\\\])*`"

var (
	typeScriptToken = regexp.MustCompile(`(?s)//[^\n]*|/\*.*?\*/|` + typeScriptString + `|[A-Za-z_$][\w$]*|=>|\n|\S`)
	typeScriptName  = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)
)

func readTypeScriptContract(source string) typeScriptContract {
	tokens := typeScriptToken.FindAllString(source, -1)
	var clean []string
	for _, token := range tokens {
		if !strings.HasPrefix(token, "//") && !strings.HasPrefix(token, "/*") {
			clean = append(clean, token)
		}
	}
	types := typeScriptContract{}
	for i := 0; i+3 < len(clean); i++ {
		if clean[i] != "export" {
			continue
		}
		name := clean[i+2]
		head := i + 3
		var bases []string
		switch clean[i+1] {
		case "type":
			if clean[head] != "=" {
				continue
			}
			head++
		case "interface":
			if clean[head] == "extends" {
				head++
				for head < len(clean) && clean[head] != "{" {
					if clean[head] != "," && clean[head] != "\n" {
						bases = append(bases, clean[head])
					}
					head++
				}
			}
		default:
			continue
		}
		for head < len(clean) && clean[head] == "\n" {
			head++
		}
		if head < len(clean) && clean[head] == "{" {
			fields, end := readTypeScriptFields(clean[head+1:])
			if fields != nil {
				types[name] = typeScriptObject{bases: bases, fields: fields}
			}
			i = head + end
		}
	}
	return types
}

func readTypeScriptFields(tokens []string) (typeScriptFields, int) {
	fields := typeScriptFields{}
	depth, boundary := 0, true
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if depth == 0 && token == "}" {
			return fields, i + 1
		}
		if depth == 0 && boundary {
			if key, count := typeScriptFieldHead(tokens[i:]); count != 0 {
				i += count
				for i < len(tokens) && tokens[i] == "\n" {
					i++
				}
				if i == len(tokens) {
					return nil, i
				}
				var member typeScriptMember
				if tokens[i] == "{" {
					var used int
					member.fields, used = readTypeScriptFields(tokens[i+1:])
					i += used + 1
				} else if typeScriptName.MatchString(tokens[i]) {
					member.reference = tokens[i]
				}
				fields[key] = member
				i--
				boundary = false
				continue
			}
		}
		// Nested type expressions can contain colons and member separators.
		switch token {
		case "{", "(", "[", "<":
			depth++
		case "}", ")", "]", ">":
			depth--
		}
		boundary = depth == 0 && (token == "\n" || token == ";" || token == ",")
	}
	return nil, len(tokens)
}

func typeScriptFieldHead(tokens []string) (string, int) {
	if len(tokens) < 2 {
		return "", 0
	}
	at := 0
	if tokens[0] == "readonly" && tokens[1] != ":" && tokens[1] != "?" {
		at++
	}
	name := tokens[at]
	if len(name) > 1 && (strings.HasPrefix(name, "'") || strings.HasPrefix(name, "\"")) {
		name = name[1 : len(name)-1]
	} else if !typeScriptName.MatchString(name) {
		return "", 0
	}
	at++
	if at < len(tokens) && tokens[at] == "?" {
		at++
	}
	if at < len(tokens) && tokens[at] == ":" {
		return name, at + 1
	}
	return "", 0
}

func (types typeScriptContract) resolve(name string, active map[string]bool) (typeScriptFields, error) {
	if active[name] {
		return nil, fmt.Errorf("contract.ts has cyclic inheritance at %s", name)
	}
	object, ok := types[name]
	if !ok {
		return nil, fmt.Errorf("contract.ts has no object type %s", name)
	}
	active[name] = true
	defer delete(active, name)
	fields := make(typeScriptFields)
	for _, base := range object.bases {
		inherited, err := types.resolve(base, active)
		if err != nil {
			return nil, err
		}
		maps.Copy(fields, inherited)
	}
	maps.Copy(fields, object.fields)
	return fields, nil
}

func (types typeScriptContract) fieldsAt(path string) (typeScriptFields, error) {
	name, tail, nested := strings.Cut(path, ".")
	fields, err := types.resolve(name, map[string]bool{})
	if err != nil {
		return nil, err
	}
	if !nested {
		return fields, nil
	}
	for segment := range strings.SplitSeq(tail, ".") {
		member, ok := fields[segment]
		next := member.fields
		if next == nil && member.reference != "" {
			next, _ = types.resolve(member.reference, map[string]bool{})
		}
		if !ok || next == nil {
			return nil, fmt.Errorf("contract.ts has no object fields at %s", path)
		}
		fields = next
	}
	return fields, nil
}

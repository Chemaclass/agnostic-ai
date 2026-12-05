package approvals

import (
	"maps"
	"strings"
	"unicode"
)

// Answer is the first question of an answered call and the option the
// gate chose for it, as the agent wrote them.
type Answer struct {
	Question string
	Option   string
}

// answerFirst answers each question of an AskUserQuestion call with its
// first option, in the answers field Claude Code reads: question text to
// the chosen label. A multi-select question gets its first option alone.
// A call it cannot read asks: no questions, a question without text or
// options, a first option without a label, two questions with the same
// text, or answers already filled in.
func answerFirst(input map[string]any) Decision {
	questions, ok := input["questions"].([]any)
	if !ok || len(questions) == 0 {
		return asked(RuleQuestion)
	}
	if _, set := input["answers"]; set {
		return asked(RuleQuestion)
	}
	answers := map[string]any{}
	var first *Answer
	for _, item := range questions {
		question, ok := item.(map[string]any)
		if !ok {
			return asked(RuleQuestion)
		}
		text, _ := question["question"].(string)
		options, _ := question["options"].([]any)
		if blank(text) || len(options) == 0 {
			return asked(RuleQuestion)
		}
		option, _ := options[0].(map[string]any)
		label, _ := option["label"].(string)
		if blank(label) {
			return asked(RuleQuestion)
		}
		if _, twice := answers[text]; twice {
			return asked(RuleQuestion)
		}
		answers[text] = label
		if first == nil {
			first = &Answer{Question: text, Option: label}
		}
	}
	answered := maps.Clone(input)
	answered["answers"] = answers
	return Decision{Outcome: Answered, Input: answered, Answer: first}
}

// blank reports text with nothing but spaces and invisible format
// characters, such as a zero-width space.
func blank(text string) bool {
	return strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) }) == ""
}

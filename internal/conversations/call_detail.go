package conversations

import (
	"encoding/json"
	"strings"
	"unicode"
)

// CallDetail is what a tool call acts on, shortened as a "Needs you"
// row shows it, or "" when the call or its input may hold a credential.
func CallDetail(tool string, input json.RawMessage) string {
	return approvalOf(toolCall{name: tool, input: callInput(tool, input)}).Detail
}

// Lengths of the two halves of AnswerDetail, in runes.
const (
	answerQuestionRunes = 40
	answerOptionRunes   = 30
)

// AnswerDetail names a question and the option chosen for it on one
// short line, with control and format characters removed, or "" when
// either may hold a credential.
func AnswerDetail(question, option string) string {
	if mayHoldCredential(keptStart(question)) || mayHoldCredential(keptStart(option)) {
		return ""
	}
	question = truncate(oneLine(printable(question)), answerQuestionRunes)
	option = truncate(oneLine(printable(option)), answerOptionRunes)
	if question == "" || option == "" {
		return ""
	}
	return question + " -> " + option
}

// printable is text with control and format characters, such as
// terminal escapes and direction marks, turned into spaces.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, text)
}

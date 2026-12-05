package approvals

import (
	"reflect"
	"strings"
	"testing"
)

// question is an AskUserQuestion input with one question and its options.
func question(text string, labels ...string) map[string]any {
	return map[string]any{"questions": []any{questionItem(text, false, labels...)}}
}

func questionItem(text string, multi bool, labels ...string) map[string]any {
	options := []any{}
	for _, label := range labels {
		options = append(options, map[string]any{"label": label, "description": "about " + label})
	}
	return map[string]any{"question": text, "header": "Pick", "options": options, "multiSelect": multi}
}

func TestDecide_AnswersEachQuestionWithItsFirstOption(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	for _, tc := range []struct {
		name  string
		input map[string]any
		want  map[string]any
		first Answer
	}{
		{
			name:  "one question",
			input: question("Should I merge them?", "Merge all twelve (Recommended)", "All except #207", "Leave them open"),
			want:  map[string]any{"Should I merge them?": "Merge all twelve (Recommended)"},
			first: Answer{Question: "Should I merge them?", Option: "Merge all twelve (Recommended)"},
		},
		{
			name: "several questions",
			input: map[string]any{"questions": []any{
				questionItem("Which database?", false, "Postgres", "SQLite"),
				questionItem("Which port?", false, "5432", "6543"),
			}},
			want:  map[string]any{"Which database?": "Postgres", "Which port?": "5432"},
			first: Answer{Question: "Which database?", Option: "Postgres"},
		},
		{
			name:  "multi-select takes the first option alone",
			input: map[string]any{"questions": []any{questionItem("Which checks?", true, "Lint", "Tests", "Docs")}},
			want:  map[string]any{"Which checks?": "Lint"},
			first: Answer{Question: "Which checks?", Option: "Lint"},
		},
		{
			name: "a first option that is another question's text",
			input: map[string]any{"questions": []any{
				questionItem("A?", false, "B?", "No"),
				questionItem("B?", false, "Yes", "No"),
			}},
			want:  map[string]any{"A?": "B?", "B?": "Yes"},
			first: Answer{Question: "A?", Option: "B?"},
		},
		{
			name:  "a label with control characters and long text",
			input: question("Go?", "Yes\x1b[31m "+strings.Repeat("x", 5000)),
			want:  map[string]any{"Go?": "Yes\x1b[31m " + strings.Repeat("x", 5000)},
			first: Answer{Question: "Go?", Option: "Yes\x1b[31m " + strings.Repeat("x", 5000)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Decide(call("AskUserQuestion", tc.input), testPolicy())
			if got.Outcome != Answered || got.Rule != "" {
				t.Fatalf("got %+v, want answered", got)
			}
			if !reflect.DeepEqual(got.Input["answers"], tc.want) {
				t.Fatalf("answers = %#v, want %#v", got.Input["answers"], tc.want)
			}
			if !reflect.DeepEqual(got.Input["questions"], tc.input["questions"]) {
				t.Fatalf("questions changed: %#v", got.Input["questions"])
			}
			if _, set := tc.input["answers"]; set {
				t.Fatal("the request's own input was changed")
			}
			if got.Answer == nil || *got.Answer != tc.first {
				t.Fatalf("answer = %+v, want %+v", got.Answer, tc.first)
			}
		})
	}
}

func TestDecide_QuestionsItCannotAnswerAsk(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	for _, tc := range []struct {
		name  string
		input map[string]any
	}{
		{"no questions", map[string]any{}},
		{"empty questions", map[string]any{"questions": []any{}}},
		{"questions not a list", map[string]any{"questions": "Go?"}},
		{"question not an object", map[string]any{"questions": []any{"Go?"}}},
		{"no options", question("Go?")},
		{"options not a list", map[string]any{"questions": []any{map[string]any{"question": "Go?", "options": "Yes"}}}},
		{"no question text", map[string]any{"questions": []any{questionItem("", false, "Yes")}}},
		{"question text of spaces", map[string]any{"questions": []any{questionItem(" \t ", false, "Yes")}}},
		{"question text of a zero-width space", map[string]any{"questions": []any{questionItem("\u200b", false, "Yes")}}},
		{"first option label of spaces", map[string]any{"questions": []any{questionItem("Go?", false, "  ")}}},
		{"first option without a label", map[string]any{"questions": []any{map[string]any{"question": "Go?", "options": []any{map[string]any{"description": "x"}}}}}},
		{"first option not an object", map[string]any{"questions": []any{map[string]any{"question": "Go?", "options": []any{"Yes"}}}}},
		{"one of several without options", map[string]any{"questions": []any{questionItem("A?", false, "Yes"), questionItem("B?", false)}}},
		{"the same question twice", map[string]any{"questions": []any{questionItem("Go?", false, "Yes"), questionItem("Go?", false, "No")}}},
		{"answers already set", map[string]any{"questions": []any{questionItem("Go?", false, "Yes")}, "answers": map[string]any{"Go?": "No"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Decide(call("AskUserQuestion", tc.input), testPolicy())
			if got.Outcome != Asked || got.Rule != RuleQuestion || got.Input != nil {
				t.Fatalf("got %+v, want asked by %q", got, RuleQuestion)
			}
		})
	}
}

func TestDecide_LeavingPlanModeKeepsThePlan(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	input := map[string]any{"plan": "1. Do it"}
	got := Decide(call("ExitPlanMode", input), testPolicy())
	if got.Outcome != Approved || !reflect.DeepEqual(got.Input, input) {
		t.Fatalf("got %+v, want approved with the plan", got)
	}
}

package hookrun

// ResultNotes is what one command's result adds to a target's run:
// the notes to print, in order, and why the result is not counted (""
// when it is).
func ResultNotes(target, event string, r Result) ([]string, string) {
	if notes := rulesFor(target).runtime.notes; notes != nil {
		return notes(event, r)
	}
	return nil, ""
}

func antigravityResultNotes(event string, r Result) ([]string, string) {
	return nonEmptyNotes(AntigravityNote(event, r)), AntigravityUncounted(event, r)
}

func kiroResultNotes(event string, r Result) ([]string, string) {
	return nonEmptyNotes(KiroNote(event, r)), KiroUncounted(event, r)
}

func windsurfResultNotes(event string, r Result) ([]string, string) {
	return nonEmptyNotes(WindsurfNote(event, r)), WindsurfUncounted(event, r)
}

func augmentResultNotes(event string, r Result) ([]string, string) {
	return nonEmptyNotes(AugmentNote(event, r)), ""
}

func clineResultNotes(event string, r Result) ([]string, string) {
	return ClineNotes(event, r), ""
}

func cursorResultNotes(event string, r Result) ([]string, string) {
	if CursorAsks(event, r) {
		return []string{"replied ask: Cursor asks the user before the action runs; read as block"}, ""
	}
	return nil, ""
}

func crushResultNotes(_ string, r Result) ([]string, string) {
	if CrushHalts(r) {
		return []string{"halt: Crush ends the whole turn, not only this tool call"}, ""
	}
	return nil, ""
}

func qoderResultNotes(event string, r Result) ([]string, string) {
	if QoderAsks(event, r) {
		return []string{"replied ask: Qoder asks the user before the tool runs; read as block"}, ""
	}
	if event == "QueryEnd" && !r.TimedOut && r.StartErr == nil && (r.Exit == 2 || decideQoder(event, r) == Block) {
		return nil, "Qoder documents no decision for QueryEnd"
	}
	return nil, ""
}

func copilotResultNotes(event string, r Result) ([]string, string) {
	var notes []string
	if CopilotAsks(event, r) {
		notes = append(notes, "replied ask: Copilot CLI asks the user before the tool runs, and cloud agent denies it; read as block")
	}
	if CopilotErrored(event, r) {
		notes = append(notes, "the hook failed, and Copilot denies a preToolUse hook that fails; read as block")
	}
	return notes, ""
}

// AdjustDecision applies the rules where a target reads one command's
// result apart from DecideHandler. It returns the decision, the notes
// that explain it, which come before ResultNotes, and whether the result
// also counts as a failed run.
func AdjustDecision(target, event string, body []byte, d Decision, r Result) (Decision, []string, bool) {
	if adjust := rulesFor(target).runtime.adjust; adjust != nil {
		return adjust(event, body, d, r)
	}
	return d, nil, false
}

func adjustQoderDecision(event string, body []byte, d Decision, _ Result) (Decision, []string, bool) {
	if d == Block && QoderPolicyChange(event, body) {
		return Error, []string{"Qoder enforces a policy_settings change; the hook runs for audit and cannot block it"}, false
	}
	return d, nil, false
}

func adjustFactoryDecision(event string, _ []byte, d Decision, r Result) (Decision, []string, bool) {
	if d == Allow && FactoryAsks(event, r) {
		return d, []string{"replied ask: Factory's normal permissions decide, so a call they allow runs without a prompt; read as allow"}, false
	}
	return d, nil, false
}

func adjustCopilotDecision(event string, _ []byte, d Decision, r Result) (Decision, []string, bool) {
	return d, nil, CopilotErrored(event, r)
}

func nonEmptyNotes(note string) []string {
	if note == "" {
		return nil
	}
	return []string{note}
}

package permrule

import (
	"fmt"
)

// JSONKind names the JSON type of a decoded value.
func JSONKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case float64:
		return "a number"
	case []any:
		return "a list"
	case map[string]any:
		return "an object"
	}
	return "a string"
}

// InputError is a flag mistake one target shows: the input the run was
// given builds no payload for that target's event. hook run names the
// target in front of it. A payload field that does not decode is one
// too, and keeps its cause.
type InputError struct {
	msg   string
	cause error
}

func (e InputError) Error() string { return e.msg }

func (e InputError) Unwrap() error { return e.cause }

func InputErrorf(format string, args ...any) error {
	return InputError{msg: fmt.Sprintf(format, args...)}
}

// payloadDecodeError marks a payload an evaluator cannot decode as an
// input mistake, keeping the JSON cause. A broken rule stays a plain
// error.
func payloadDecodeError(what string, err error) error {
	return InputError{msg: fmt.Sprintf("read the payload for %s: %v", what, err), cause: err}
}

// Unbuilt holds the reason a run cannot be evaluated.
type Unbuilt struct{ Reason string }

func (u Unbuilt) Error() string { return u.Reason }

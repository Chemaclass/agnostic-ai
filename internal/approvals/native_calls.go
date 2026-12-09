package approvals

import (
	"maps"

	"github.com/chemaclass/agnostic-ai/internal/permrule"
)

// NativeRequest maps a tool call that target names its own way into the
// call names and input fields the gate reads. A call it does not map
// keeps its name, unless that name is one the gate reads, so a native
// tool cannot pass for a Claude Code tool of the same name.
func NativeRequest(target string, r Request) Request {
	switch target {
	case "kiro":
		return kiroRequest(r)
	case "qwen":
		return qwenRequest(r)
	}
	return r
}

// kiroRequest maps the Kiro CLI V3 tools whose input the gate can read
// (kiro.dev/docs/hooks/types.md): execute_bash, whose summary describes
// the command, and read_file, whose path is the file it reads.
func kiroRequest(r Request) Request {
	switch r.Call {
	case "execute_bash":
		r.Call, r.Input = "Bash", renamed(r.Input, "summary", "description")
	case "read_file":
		r.Call, r.Input = "Read", renamed(r.Input, "path", "file_path")
	default:
		r.Call = unborrowed("kiro", r.Call)
	}
	return r
}

// qwenRequest maps the Qwen Code tools whose input the gate can read
// (packages/core/src/tools): run_shell_command, whose is_background is
// run_in_background, read_file, edit and write_file.
func qwenRequest(r Request) Request {
	switch r.Call {
	case "run_shell_command":
		r.Call, r.Input = "Bash", renamed(r.Input, "is_background", "run_in_background")
	case "read_file":
		r.Call = "Read"
	case "edit":
		r.Call = "Edit"
	case "write_file":
		r.Call = "Write"
	default:
		r.Call = unborrowed("qwen", r.Call)
	}
	return r
}

// unborrowed is call, prefixed with target when the gate reads a tool of
// that name.
func unborrowed(target, call string) string {
	if shellCalls[call] || permrule.EditField(call) != "" || readCalls[call] || patchCalls[call] || call == callQuestion || call == callExitPlan {
		return target + ":" + call
	}
	return call
}

// renamed is input with the field from renamed to to. A call that
// already holds to keeps both.
func renamed(input map[string]any, from, to string) map[string]any {
	value, ok := input[from]
	if !ok {
		return input
	}
	if _, clash := input[to]; clash {
		return input
	}
	out := maps.Clone(input)
	delete(out, from)
	out[to] = value
	return out
}

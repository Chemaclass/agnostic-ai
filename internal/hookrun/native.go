package hookrun

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

type nativeDriftFunc func(body []byte, event, matcher string, handlers []Handler, covers func(native, spec string) bool) ([]HandlerDrift, error)

type nativeRules struct {
	drift               nativeDriftFunc
	parseHooks          func([]byte) (map[string][]nativeGroup, error)
	timeoutUnit         time.Duration
	keepsSiblingTimeout bool
	checksOnFailure     bool
	checksEnv           bool
	readsOnFailure      bool
	fireAndForget       func(event string) bool
	contract            assumedContract
}

func driftWithoutCoverage(drift func([]byte, string, string, []Handler) ([]HandlerDrift, error)) nativeDriftFunc {
	return func(body []byte, event, matcher string, handlers []Handler, _ func(string, string) bool) ([]HandlerDrift, error) {
		return drift(body, event, matcher, handlers)
	}
}

func driftCrush(body []byte, _, matcher string, handlers []Handler, _ func(string, string) bool) ([]HandlerDrift, error) {
	return crushDrift(body, matcher, handlers)
}

func driftCline(body []byte, event, _ string, handlers []Handler, _ func(string, string) bool) ([]HandlerDrift, error) {
	return clineDrift(body, event, handlers), nil
}

// nativeGroup is one matcher group in the hooks block Claude Code,
// Codex, and Gemini CLI share: per event, groups that list handlers.
type nativeGroup struct {
	Matcher string          `json:"matcher"`
	Hooks   []nativeHandler `json:"hooks"`
}

type nativeHandler struct {
	Type           string            `json:"type"`
	Command        string            `json:"command"`
	Args           []string          `json:"args"`
	CommandWindows string            `json:"commandWindows"`
	Timeout        float64           `json:"timeout"`
	Env            map[string]string `json:"env"`
	OnFailure      string            `json:"on_failure"`
	// ClaudeOnFailure is Claude Code's and Factory's `onFailure`, unlike
	// Goose's key.
	ClaudeOnFailure string `json:"onFailure"`
}

// runs compares what the target starts on goos: Codex runs
// commandWindows on Windows and command elsewhere. Each target needs
// type command to run a command at all.
func (n nativeHandler) runs(h Handler, goos string) bool {
	if n.Type != "command" {
		return false
	}
	if goos == "windows" && n.CommandWindows != h.CommandWindows {
		return false
	}
	return n.Command == h.Command && slices.Equal(n.Args, h.Args)
}

func (r nativeRules) timeout(n nativeHandler) time.Duration {
	unit := r.timeoutUnit
	if unit == 0 {
		unit = time.Second
	}
	return time.Duration(n.Timeout * float64(unit))
}

// HandlerDrift is a handler the synced native file does not run as the
// spec says, and why.
type HandlerDrift struct {
	Handler Handler
	Reason  string
}

// Drift compares each handler with the handlers under event in the
// synced native file body: the command (with args), the group matcher,
// the timeout, and, on Gemini CLI, the handler env. covers reports
// whether a native matcher can be what sync wrote for the spec's, since
// Codex joins the matchers of specs that share a command.
func Drift(target string, body []byte, event, matcher, goos string, handlers []Handler, covers func(native, spec string) bool) ([]HandlerDrift, error) {
	rules := rulesFor(target).native
	if rules.drift != nil {
		return rules.drift(body, event, matcher, handlers, covers)
	}
	events, err := rules.readHooks(body)
	if err != nil {
		return nil, err
	}
	var drift []HandlerDrift
	for _, h := range handlers {
		reason := fmt.Sprintf("has no %s command %q", event, shownCommand(h, goos))
		for _, group := range events[event] {
			for _, n := range group.Hooks {
				if !n.runs(h, goos) {
					continue
				}
				reason = rules.fieldDrift(group.Matcher, matcher, n, h, covers)
				if reason == "" {
					break
				}
			}
			if reason == "" {
				break
			}
		}
		if reason != "" {
			drift = append(drift, HandlerDrift{Handler: h, Reason: reason})
		}
	}
	return drift, nil
}

func (r nativeRules) readHooks(body []byte) (map[string][]nativeGroup, error) {
	if r.parseHooks != nil {
		return r.parseHooks(body)
	}
	var doc struct {
		Hooks map[string][]nativeGroup `json:"hooks"`
	}
	err := json.Unmarshal(body, &doc)
	return doc.Hooks, err
}

// Factory and Devin CLI key their standalone hooks files directly by event.
func topLevelNativeHooks(body []byte) (map[string][]nativeGroup, error) {
	var events map[string][]nativeGroup
	err := json.Unmarshal(body, &events)
	return events, err
}

func (r nativeRules) fieldDrift(nativeMatcher, matcher string, n nativeHandler, h Handler, covers func(native, spec string) bool) string {
	if !covers(nativeMatcher, matcher) {
		return fmt.Sprintf("runs %q with matcher %q, not %q", h.Command, nativeMatcher, matcher)
	}
	// Codex keeps the first timeout among specs that share a command, so
	// a spec without one cannot tell a stale value from a sibling's.
	if got := r.timeout(n); got != h.Timeout && (!r.keepsSiblingTimeout || h.Timeout != 0) {
		return fmt.Sprintf("runs %q with timeout %s, not %s", h.Command, got, h.Timeout)
	}
	if r.checksOnFailure && (n.ClaudeOnFailure == "block") != h.FailClosed {
		return fmt.Sprintf("runs %q with onFailure %q, not what failClosed %t writes", h.Command, n.ClaudeOnFailure, h.FailClosed)
	}
	if r.checksEnv && !maps.Equal(n.Env, h.Env) {
		return fmt.Sprintf("runs %q with different env %s", h.Command, strings.Join(envKeysDiffering(n.Env, h.Env), ", "))
	}
	return ""
}

// envKeysDiffering names the keys whose value differs or that only one
// side sets. Values stay out of the warning: an env can hold secrets.
func envKeysDiffering(a, b map[string]string) []string {
	var keys []string
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			keys = append(keys, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func shownCommand(h Handler, goos string) string {
	command := h.Command
	if goos == "windows" && h.CommandWindows != "" {
		command = h.CommandWindows
	}
	var commandSb173 strings.Builder
	for _, a := range h.Args {
		commandSb173.WriteString(" " + a)
	}
	command += commandSb173.String()
	return command
}

// HandlersFromDoc reads the command handlers out of the hooks file sync
// writes for one spec, in the `hooks` shape Trae, OpenHands, Goose, and
// Augment share, or the top-level one of Factory and Devin CLI.
func HandlersFromDoc(target string, body []byte) ([]Handler, error) {
	if len(body) == 0 {
		return nil, nil
	}
	rules := rulesFor(target).native
	events, err := rules.readHooks(body)
	if err != nil {
		return nil, err
	}
	var out []Handler
	for _, groups := range events {
		for _, g := range groups {
			for _, n := range g.Hooks {
				if n.Type != "" && n.Type != "command" {
					continue
				}
				out = append(out, Handler{Command: n.Command, Args: n.Args, Timeout: rules.timeout(n), FailClosed: n.OnFailure == "block" || rules.readsOnFailure && n.ClaudeOnFailure == "block"})
			}
		}
	}
	return out, nil
}

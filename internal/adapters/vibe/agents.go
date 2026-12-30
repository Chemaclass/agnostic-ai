package vibe

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var tools = map[string]string{"Bash": "bash", "Read": "read_file", "Write": "write_file", "Edit": "edit", "Grep": "grep"}

// Vibe 3.0.3 refuses an agent file whose stem is main in any case: a
// post_agent hook's match = "main" selects the user's agent.
const reservedAgentName = "main"

func IsReservedAgentName(name string) bool { return strings.EqualFold(name, reservedAgentName) }

// approvalPolicies are the values of default_approval_policy. A file named
// after one overrides that policy instead of defining an agent, and only
// ~/.vibe/agents/ may do that (docs.mistral.ai/vibe/code/cli/agents).
var approvalPolicies = []string{"ask", "accept-edits", "smart-approve", "auto-approve"}

// IsApprovalPolicyName reports whether an agent file with this name would
// be read as an approval policy override. Vibe matches the four names
// exactly, unlike main.
func IsApprovalPolicyName(name string) bool {
	return slices.Contains(approvalPolicies, name)
}

func (Adapter) EmitAgents(sess *emit.Session, agents []spec.Entry, dir string, dryRun bool) error {
	for _, a := range agents {
		path := filepath.Join(dir, a.Name+".toml")
		if IsReservedAgentName(a.Name) {
			return fmt.Errorf("vibe: agent %s: Vibe reserves the name main for hook matching and does not load %s; rename the agent", a.Name, path)
		}
		if IsApprovalPolicyName(a.Name) {
			return fmt.Errorf("vibe: agent %s: Vibe reads %s as an override of the %s approval policy, not as an agent, and ignores it in a project; rename the agent", a.Name, path, a.Name)
		}
		if _, ok := a.Meta["can"]; ok {
			native, reason := a.NativeToolsFor(target)
			if reason != "" {
				return fmt.Errorf("vibe: agent %s: %s", a.Name, reason)
			}
			a = native
		}
		m := emit.ResolveMeta(a.Meta, target)
		doc := native(a.Meta)
		doc["agent_type"] = "subagent"
		doc["description"] = a.Name
		if d, ok := m["description"]; ok {
			doc["description"] = d
		}
		doc["instructions"] = strings.TrimSpace(a.Body)
		if v, ok := m["model"]; ok {
			doc["active_model"] = v
		}
		_, nativeTools := native(a.Meta)["enabled_tools"]
		if can, ok := a.Meta["tools"]; ok && !nativeTools {
			var list []string
			var omitted []string
			for _, name := range stringsList(can) {
				tool, ok := tools[name]
				if !ok {
					omitted = append(omitted, name)
					continue
				}
				list = append(list, tool)
			}
			if len(list) == 0 {
				return fmt.Errorf("vibe: agent %s has no supported allowed tools; an empty list would enable all tools; set x-vibe.enabled_tools explicitly", a.Name)
			}
			if len(omitted) > 0 {
				sess.ReportEntryNotes([]spec.Entry{a}, func(agents []spec.Entry) {
					sess.Notes().NoteAgentToolsNoOp(target, agents, "unsupported names "+strings.Join(omitted, ", ")+" are omitted; native enabled_tools keeps the supported restriction")
				})
			}
			doc["enabled_tools"] = list
		}
		maps.Copy(doc, native(a.Meta))
		noteIgnoredApprovalKeys(sess, a, doc)
		sess.ReportEntryNotes([]spec.Entry{a}, func(agents []spec.Entry) {
			noteUserConfigOnlyKeys(sess.Notes(), spec.KindAgent, doc, len(agents))
		})
		if v, ok := doc["enabled_tools"]; ok && len(stringsList(v)) == 0 {
			return fmt.Errorf("vibe: agent %s empty enabled_tools would enable all tools", a.Name)
		}
		sess.RecordEntryDestination(path, a)
		if err := writeDocument(sess, path, doc, true, dryRun); err != nil {
			return err
		}
	}
	return nil
}

// ignoredApprovalKeys are the approval settings Vibe 3.1.4 and later ignore
// in an agent file and report as config issues
// (docs.mistral.ai/vibe/code/cli/agents).
var ignoredApprovalKeys = []string{"safety", "bypass_tool_permissions"}

const ignoredApprovalReason = "Vibe ignores it in an agent file and reports a config issue; the approval policy sets what runs without asking"

func noteIgnoredApprovalKeys(sess *emit.Session, a spec.Entry, doc map[string]any) {
	var fields []string
	for _, key := range ignoredApprovalKeys {
		if _, ok := doc[key]; ok {
			fields = append(fields, key)
		}
	}
	if toolsSetAlways(doc["tools"]) {
		fields = append(fields, `permission = "always"`)
	}
	if len(fields) == 0 {
		return
	}
	sess.ReportEntryNotes([]spec.Entry{a}, func(agents []spec.Entry) {
		for _, field := range fields {
			sess.Notes().FieldNoOp(target, spec.KindAgent, field, len(agents), ignoredApprovalReason)
		}
	})
}

// userConfigOnlyKeys are the settings Vibe drops from a project config and an
// agent file, whatever their value.
var userConfigOnlyKeys = []string{"headless_keep_processes", "experimental_shared_app_server", "experimental_enable_sandbox", "experimental_target_runtime"}

// falseValues are the spellings Vibe reads as a false boolean.
var falseValues = []string{"false", "0", "off", "f", "n", "no"}

func noteUserConfigOnlyKeys(notes *emit.Notes, kind spec.Kind, doc map[string]any, count int) {
	for _, key := range userConfigOnlyKeys {
		if _, ok := doc[key]; ok {
			notes.FieldNoOp(target, kind, key, count, "Vibe ignores it in a project config or agent file; set it in the user config")
		}
	}
	if v, ok := doc["enable_telemetry"]; ok && !slices.Contains(falseValues, strings.ToLower(fmt.Sprint(v))) {
		notes.FieldNoOp(target, kind, "enable_telemetry", count, "Vibe lets a project config or agent file turn telemetry off, never on")
	}
}

func toolsSetAlways(v any) bool {
	tools, _ := v.(map[string]any)
	for _, tool := range tools {
		table, _ := tool.(map[string]any)
		if permission, _ := table["permission"].(string); strings.EqualFold(permission, "always") {
			return true
		}
	}
	return false
}

func native(meta map[string]any) map[string]any {
	m, _ := meta["x-vibe"].(map[string]any)
	return maps.Clone(nonNil(m))
}
func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
func stringsList(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		var r []string
		for _, a := range x {
			if s, ok := a.(string); ok {
				r = append(r, s)
			}
		}
		return r
	case string:
		return strings.FieldsFunc(x, func(c rune) bool { return c == ',' || c == ' ' })
	}
	return nil
}
func (Adapter) ToolCapabilities() emit.ToolCapabilityTable {
	return emit.ToolCapabilityTable{
		"read": {Agent: []string{"read_file"}}, "edit": {Agent: []string{"edit"}}, "write": {Agent: []string{"write_file"}}, "shell": {Agent: []string{"bash"}},
	}
}

func (Adapter) TranslateAgentCapability(name string) ([]string, bool) {
	if tool, ok := tools[name]; ok {
		return []string{tool}, true
	}
	return nil, false
}

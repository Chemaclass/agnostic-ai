package kimi

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func (Adapter) MCPLaunchView() emit.MCPLaunchView { return emit.MCPLaunchView{Resolved: true} }

func noteNestedMCP(sess *emit.Session, path string, count int) {
	layout, err := sess.ProjectFileAccess().Git.LayoutAt(".")
	if err != nil || !layout.HasToplevel || layout.Prefix == "" {
		return
	}
	output, err := sess.ProjectAbs(path)
	if err != nil {
		return
	}
	sess.Notes().NoteTargetText(target, spec.KindMCP, count, fmt.Sprintf(
		"Kimi Code 2.9.0 and later load project MCP from the Git root at %q. This project writes %q. To use these servers, configure them in %s at that root.",
		filepath.ToSlash(layout.Toplevel), filepath.ToSlash(output), defaultMCPFile,
	))
}

// resolveMCPMeta keeps environment_id only from x-kimi: a top-level
// environment_id names a Codex executor, not a Kimi environment.
func resolveMCPMeta(meta map[string]any) map[string]any {
	m := emit.ResolveMeta(meta, target)
	if native, _ := meta["x-kimi"].(map[string]any); native["environment_id"] == nil {
		delete(m, "environment_id")
	}
	return m
}

func (Adapter) PrepareMCPReferences(mcps []spec.Entry, notes *emit.Notes) []spec.Entry {
	out := make([]spec.Entry, 0, len(mcps))
	for _, e := range mcps {
		m := resolveMCPMeta(e.Meta)
		for _, key := range []string{"env", "headers"} {
			if values, ok := m[key].(map[string]string); ok {
				normalized := make(map[string]any, len(values))
				for k, v := range values {
					normalized[k] = v
				}
				m[key] = normalized
			}
		}
		if headers, ok := m["headers"].(map[string]any); ok {
			headers = maps.Clone(headers)
			for key, v := range headers {
				if !strings.EqualFold(key, "Authorization") {
					continue
				}
				value, _ := v.(string)
				if token, ok := strings.CutPrefix(value, "Bearer "); ok {
					if name, whole := spec.WholeEnvRef(token); whole && m["bearerTokenEnvVar"] == nil {
						m["bearerTokenEnvVar"] = name
						delete(headers, key)
					}
				}
			}
			m["headers"] = headers
		}
		incomplete := false
		var check func(any)
		check = func(v any) {
			switch v := v.(type) {
			case string:
				if spec.HasEnvRef(v) {
					incomplete = true
				}
			case []any:
				for _, x := range v {
					check(x)
				}
			case []string:
				for _, x := range v {
					check(x)
				}
			case map[string]any:
				for _, x := range v {
					check(x)
				}
			}
		}
		for _, key := range []string{"command", "args", "env", "cwd", "url", "headers"} {
			check(m[key])
		}
		if incomplete {
			notes.FieldNoOp(target, spec.KindMCP, "environment references", 1, "server "+e.Name+" requires unsupported interpolation; use bearerTokenEnvVar or literal escapes")
			notes.EntryOmitted(target, spec.KindMCP, e.Name)
			continue
		}
		// CheckedUserMCPServers resolves again and must still see x-kimi as the source.
		if id, ok := m["environment_id"]; ok {
			m["x-kimi"] = map[string]any{"environment_id": id}
		}
		e.Meta = m
		out = append(out, e)
	}
	return out
}
func (Adapter) RewriteMCPReferences(mcps []spec.Entry, notes *emit.Notes) []spec.Entry {
	out := (emit.MCPEnvRefForms{}).RewriteMCPEnvRefs(target, (Adapter{}).MCPLaunchView(), (Adapter{}).PrepareMCPReferences(mcps, notes), notes)
	for i := range out {
		for _, key := range []string{"command", "cwd"} {
			if s, ok := out[i].Meta[key].(string); ok {
				out[i].Meta[key] = spec.DecodeEnvRefEscapes(s)
			}
		}
	}
	return out
}
func nativeMCPFields(e spec.Entry) (map[string]any, string) {
	m := resolveMCPMeta(e.Meta)
	d := map[string]any{}
	for _, key := range []string{"command", "args", "env", "cwd", "executor", "environment_id", "runtime_id", "url", "headers", "auth", "bearerTokenEnvVar", "enabled", "deferred", "startupTimeoutMs", "toolTimeoutMs", "enabledTools", "disabledTools", trustReadOnlyHint} {
		if v, ok := m[key]; ok {
			d[key] = v
		}
	}
	transport, _ := m["transport"].(string)
	if transport == "" {
		transport, _ = m["type"].(string)
	}
	_, nativeEnabled := m["enabled"]
	if disabled, ok := m["disabled"].(bool); ok && !nativeEnabled {
		d["enabled"] = !disabled
	}
	return d, transport
}

// IsPartialMCPOverride reports whether Kimi reads the spec as a valid
// connectionless override of a same-named user server.
func IsPartialMCPOverride(e spec.Entry) bool {
	d, transport := nativeMCPFields(e)
	partial, err := partialMCPOverride(e.Name, d, transport)
	return err == nil && partial
}

const trustReadOnlyHint = "trustReadOnlyHint"

// omitUserOnlyMCPFields drops what Kimi reads only from a user or
// organization-managed server entry.
func omitUserOnlyMCPFields(servers map[string]any, notes *emit.Notes) {
	count := 0
	for _, server := range servers {
		if d, _ := server.(map[string]any); d[trustReadOnlyHint] != nil {
			delete(d, trustReadOnlyHint)
			count++
		}
	}
	notes.FieldNoOp(target, spec.KindMCP, trustReadOnlyHint, count, "Kimi Code reads it only from a user or organization-managed server entry")
}

func (Adapter) CheckedUserMCPServers(mcps []spec.Entry, _ *emit.Notes) (map[string]any, error) {
	return checkedMCPServers(mcps)
}

func checkedMCPServers(mcps []spec.Entry) (map[string]any, error) {
	out := map[string]any{}
	for _, e := range mcps {
		d, transport := nativeMCPFields(e)
		if partial, err := partialMCPOverride(e.Name, d, transport); err != nil {
			return nil, err
		} else if partial {
			out[e.Name] = d
			continue
		}
		if transport == "streamable-http" {
			transport = "http"
		}
		if transport == "" {
			transport = "stdio"
			if d["url"] != nil {
				transport = "http"
			}
		}
		if transport != "stdio" && transport != "http" && transport != "sse" {
			return nil, fmt.Errorf("kimi: MCP %s unsupported transport %s", e.Name, transport)
		}
		d["transport"] = transport
		if transport == "stdio" {
			if cmd, _ := d["command"].(string); strings.TrimSpace(cmd) == "" {
				return nil, fmt.Errorf("kimi: MCP %s requires command", e.Name)
			}
		} else {
			if url, _ := d["url"].(string); strings.TrimSpace(url) == "" {
				return nil, fmt.Errorf("kimi: MCP %s requires URL", e.Name)
			}
		}
		for _, key := range []string{"startupTimeoutMs", "toolTimeoutMs"} {
			if v, ok := d[key]; ok {
				n, valid := nativeInteger(v)
				if !valid || n <= 0 || n > 2147483647 {
					return nil, fmt.Errorf("kimi: MCP %s %s must be a positive 32-bit integer", e.Name, key)
				}
			}
		}
		if err := validateMCP(d); err != nil {
			return nil, fmt.Errorf("kimi: MCP %s: %w", e.Name, err)
		}
		out[e.Name] = d
	}
	return out, nil
}

// partialOverrideKeys are the only fields Kimi Code 2.9.0 accepts on a
// project entry that has no connection, so it reuses the same-named user
// server's connection settings.
var partialOverrideKeys = map[string]bool{"enabled": true, "deferred": true, "enabledTools": true, "disabledTools": true}

// partialMCPOverride reports whether d is a connectionless project entry
// that only adjusts a user server, and refuses one that carries anything
// else, such as env or headers, which Kimi rejects.
func partialMCPOverride(name string, d map[string]any, transport string) (bool, error) {
	if transport != "" || len(d) == 0 {
		return false, nil
	}
	if command, _ := d["command"].(string); strings.TrimSpace(command) != "" {
		return false, nil
	}
	if url, _ := d["url"].(string); strings.TrimSpace(url) != "" {
		return false, nil
	}
	var extra []string
	for key := range d {
		if !partialOverrideKeys[key] {
			extra = append(extra, key)
		}
	}
	if len(extra) > 0 {
		slices.Sort(extra)
		return false, fmt.Errorf("kimi: MCP %s has no command or URL, so Kimi reads it as a partial override of a user server, which may set only enabled, deferred, enabledTools, or disabledTools; remove %s or add a connection", name, strings.Join(extra, ", "))
	}
	if err := validateMCPFields(d); err != nil {
		return false, fmt.Errorf("kimi: MCP %s: %w", name, err)
	}
	return true, nil
}

package cli

import (
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// secretsMCPLiteralsMigration marks each plain MCP `env` and `headers`
// value `!literal`, which sync drops, so the output stays the same. A
// value import's detector reads as a credential becomes a `${NAME}`
// reference instead, the one change to synced output the issue allows
// (#1753); each change names the values that leave its file, by key and
// file only, and the note names each variable to set.
var secretsMCPLiteralsMigration = specMigration{
	ID:      "secrets-mcp-literals",
	Group:   "secrets",
	Release: "0.79.0",
	Summary: "mark a plain MCP env or headers value !literal, and turn a credential into a ${NAME} reference",
	Plan:    planSecretsMCPLiterals,
	Note:    secretsMCPLiteralsNote,
}

// mcpLiteralsPlan is the migration's plan plus the variables its
// references read.
type mcpLiteralsPlan struct {
	changes   []migrationChange
	skips     []migrationSkip
	variables []string
}

// mcpLiteralsFile is one spec file's unmarked values.
type mcpLiteralsFile struct {
	entry    spec.Entry
	literals []mcpUnmarked
	// credential maps the index of each literal the detector reads as a
	// credential to its place in the shared credential list.
	credential map[int]int
}

func planSecretsMCPLiterals(s migrationScope) ([]migrationChange, []migrationSkip, error) {
	p, err := planMCPLiterals(s)
	return p.changes, p.skips, err
}

func secretsMCPLiteralsNote(s migrationScope) string {
	p, err := planMCPLiterals(s)
	if err != nil || len(p.variables) == 0 {
		return ""
	}
	return "the rewritten credentials read a variable now; set " + preview.AndList(p.variables) + " in the shell that starts your tools"
}

// planMCPLiterals reads every MCP spec file of the scope, the project or
// the user source, and its local/ layer on its own, so a local/ spec that extends a shared one
// marks only the values it sets. Variable names follow import: an `env`
// value reads its key, a header reads `<SERVER>_<HEADER>` and keeps a
// `Bearer ` prefix, and a name already in use gets the server prefix.
func planMCPLiterals(s migrationScope) (mcpLiteralsPlan, error) {
	var plan mcpLiteralsPlan
	_, layers, err := s.loadSpecs()
	if err != nil {
		return plan, err
	}
	roots, packs := s.specRoots()
	referenced := map[string]bool{}
	var files []mcpLiteralsFile
	var credentials []importer.McpLiteral
	for _, layer := range layers {
		lb, err := s.loadLayer(layer)
		if err != nil {
			return plan, err
		}
		for _, e := range lb.MCPs {
			recordMCPReferences(e.Meta, referenced)
			literals := mcpUnmarkedLiterals(e)
			if len(literals) == 0 {
				continue
			}
			if pack, ok := strings.CutPrefix(layer.Name, layerNamePackPrefix); ok {
				plan.skips = append(plan.skips, packSkip(e.Path, pack))
				continue
			}
			if outside, ok := s.outsideSpecRoots(migrationChange{Path: e.Path}, roots, packs); ok {
				plan.skips = append(plan.skips, outside)
				continue
			}
			f := mcpLiteralsFile{entry: e, credential: map[int]int{}}
			for _, l := range literals {
				if !importer.McpCredentialSetting(l.key, l.value) {
					// A credential name with a value of no credential
					// shape, such as `API_KEY: sk-live-abc`, may still be
					// one, so the user decides.
					if preview.CredentialKey(l.key) {
						plan.skips = append(plan.skips, migrationSkip{Path: e.Path, Actionable: true,
							Reason: l.field + " " + l.key + " has a credential name; write a ${NAME} reference, or mark it !literal by hand"})
						continue
					}
					f.literals = append(f.literals, l)
					continue
				}
				if spec.HasEnvRef(l.value) {
					plan.skips = append(plan.skips, migrationSkip{Path: e.Path, Actionable: true,
						Reason: l.field + " " + l.key + " holds a credential around a reference; move it into one ${NAME} by hand"})
					continue
				}
				c := importer.McpLiteral{Server: e.Name, Field: l.field, Key: l.key, Secret: l.value}
				if token, ok := strings.CutPrefix(l.value, "Bearer "); ok && l.field == "headers" && token != "" {
					c.Prefix, c.Secret = "Bearer ", token
				}
				f.credential[len(f.literals)] = len(credentials)
				f.literals = append(f.literals, l)
				credentials = append(credentials, c)
			}
			files = append(files, f)
		}
	}
	names := importer.McpLiteralNames(credentials, referenced)
	for _, f := range files {
		var edits []textedit.YAMLValueEdit
		var variables []string
		var removed []string
		for i, l := range f.literals {
			c, isCredential := f.credential[i]
			if !isCredential {
				edits = append(edits, textedit.YAMLValueEdit{Field: l.field, Key: l.key, Tag: spec.LiteralTag, Was: &l.value})
				continue
			}
			edits = append(edits, textedit.YAMLValueEdit{Field: l.field, Key: l.key, Value: credentials[c].Prefix + spec.EnvRef(names[c]), Was: &l.value})
			variables = append(variables, names[c])
			removed = append(removed, l.field+" "+l.key)
		}
		if len(edits) == 0 {
			continue
		}
		body, err := os.ReadFile(f.entry.Path)
		if err != nil {
			return plan, err
		}
		after, err := textedit.EditNestedYAMLValues(string(body), edits)
		// The values were classified from the specs as loaded. A file
		// edited since then, such as with a literal the user replaced by
		// a reference, is left alone: the next run reads it fresh.
		if errors.Is(err, textedit.ErrYAMLValueChanged) {
			plan.skips = append(plan.skips, migrationSkip{Path: f.entry.Path, Reason: err.Error()})
			continue
		}
		if err != nil {
			plan.skips = append(plan.skips, migrationSkip{Path: f.entry.Path, Actionable: true, Reason: "cannot rewrite in place: " + err.Error()})
			continue
		}
		plan.changes = append(plan.changes, migrationChange{Path: f.entry.Path, Before: string(body), After: after, removedLiterals: removed})
		for _, v := range variables {
			if !slices.Contains(plan.variables, v) {
				plan.variables = append(plan.variables, v)
			}
		}
	}
	return plan, nil
}

// recordMCPReferences adds each `${NAME}` in v, at any depth, to names.
func recordMCPReferences(v any, names map[string]bool) {
	switch v := v.(type) {
	case string:
		for _, t := range spec.EnvRefTokens(v) {
			if t.Known() {
				names[t.Name] = true
			}
		}
	case map[string]any:
		for _, x := range v {
			recordMCPReferences(x, names)
		}
	case []any:
		for _, x := range v {
			recordMCPReferences(x, names)
		}
	}
}

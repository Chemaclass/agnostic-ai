package emit

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/markdown"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// SourceComment renders an HTML comment that names the source spec for a
// merged-document section. Returns empty when path is empty.
//
// Example:
//
//	<!-- source: rules/conventional-commits.md -->
//
// The comment is harmless in Markdown and lets readers (and adapter
// authors) find the originating spec when staring at AGENTS.md or
// CONVENTIONS.md.
func SourceComment(path string) string {
	return SectionSourceComment(path, 0)
}

// SectionSourceComment is SourceComment for a section whose body headings
// sync moved shift levels down. It records the shift so import can move
// them back:
//
//	<!-- source: rules/content.md headings: +1 -->
func SectionSourceComment(path string, shift int) string {
	return sectionSourceComment(path, shift, false)
}

// InlineScopeMarker is the source comment field that tells import sync
// wrote an "Applies to:" line below it, so a body that merely begins with
// those words is kept.
const InlineScopeMarker = "scope: 1"

func sectionSourceComment(path string, shift int, scoped bool) string {
	if path == "" {
		return ""
	}
	comment := "<!-- source: " + filepath.ToSlash(path)
	if shift != 0 {
		comment += " headings: +" + strconv.Itoa(shift)
	}
	if scoped {
		comment += " " + InlineScopeMarker
	}
	return comment + " -->\n"
}

func BodySourceComment(path, body string, shift int) string {
	return bodySourceComment(path, body, shift, false)
}

func bodySourceComment(path, body string, shift int, scoped bool) string {
	comment := sectionSourceComment(path, shift, scoped)
	if comment == "" || !markdown.LeavesBlockOpen(body) {
		return comment
	}
	return strings.TrimSuffix(comment, " -->\n") + " body-lines: " + strconv.Itoa(strings.Count(body, "\n")) + " -->\n"
}

// MergedOpts configures MergedDocument output.
type MergedOpts struct {
	// OutFile is the target path.
	OutFile string
	// Title is the H1 heading (e.g. "AGENTS.md").
	Title string
	// Intro is an optional paragraph rendered after the title.
	Intro string
	// RulesHeading defaults to "Rules".
	RulesHeading string
	// AgentsHeading defaults to "Agents".
	AgentsHeading string
	// SkillsHeading defaults to "Skills".
	SkillsHeading string
	// AgentSectionPrefix is prepended to each agent's H3 heading.
	// Default: empty.
	AgentSectionPrefix string
	// SkillsIntro is rendered under the Skills heading. The target tool
	// has no native skill execution; the intro should explain how to
	// invoke them (typically: read the source file).
	SkillsIntro string
	// Nested marks a document that lives in its own scope directory, so a
	// rule's globs are not restated in it.
	Nested bool
	// local is the project-local text appended last in its marked
	// block. Set by EmitLegacyRulesFile only.
	local string
	// tiers is the model tiers block written after the intro. Set by
	// EmitLegacyRulesFile only.
	tiers string
}

// MergedDocument writes a single markdown file with rules, agents, and
// skills merged into sections. Used by adapters whose target CLI consumes
// a single file (Codex's flat mode, Gemini, Copilot, Aider).
//
// Returns nil without writing when the bundle has no rules, agents, or
// skills, so a fresh `init` followed by `sync` does not pollute the
// project root with empty stub files. Local text or model tiers alone
// still write the file: an entry point this document owns has no other
// writer.
func (s *Session) MergedDocument(b spec.Bundle, opts MergedOpts, dryRun bool) error {
	if len(b.Rules) == 0 && len(b.Agents) == 0 && len(b.Skills) == 0 && strings.TrimSpace(opts.local) == "" && opts.tiers == "" {
		return nil
	}
	s.RecordEntryDestination(opts.OutFile, b.Rules...)
	s.RecordEntryDestination(opts.OutFile, b.Agents...)
	if opts.RulesHeading == "" {
		opts.RulesHeading = "Rules"
	}
	if opts.AgentsHeading == "" {
		opts.AgentsHeading = "Agents"
	}
	if opts.SkillsHeading == "" {
		opts.SkillsHeading = "Skills"
	}
	if opts.SkillsIntro == "" {
		opts.SkillsIntro = "No native skill execution. Reference only; invoke by reading the source file."
	}

	var sb strings.Builder
	sb.WriteString("# " + opts.Title + "\n\n")
	if opts.Intro != "" {
		sb.WriteString(opts.Intro + "\n\n")
	}
	if opts.tiers != "" {
		sb.WriteString(opts.tiers + "\n")
	}

	if len(b.Rules) > 0 {
		sb.WriteString("## " + opts.RulesHeading + "\n\n")
		for _, r := range b.Rules {
			if opts.Nested {
				WriteSection(&sb, r.Name, r)
				continue
			}
			WriteInlineRule(&sb, r)
		}
	}

	if len(b.Agents) > 0 {
		sb.WriteString("## " + opts.AgentsHeading + "\n\n")
		for _, a := range b.Agents {
			WriteSection(&sb, opts.AgentSectionPrefix+a.Name, a)
		}
	}

	if slices.ContainsFunc(b.Skills, func(e spec.Entry) bool { return e.Layer != "builtin" }) {
		sb.WriteString("## " + opts.SkillsHeading + "\n\n")
		sb.WriteString(opts.SkillsIntro + "\n\n")
		for _, sk := range b.Skills {
			if sk.Layer == "builtin" {
				continue
			}
			WriteReference(&sb, sk, sk.Path)
		}
	}
	sb.WriteString(renderBuiltinSkills(b.Skills))

	return s.WriteFile(opts.OutFile, AppendLocalInstructions(sb.String(), opts.local), dryRun)
}

// WriteSection writes a "### <heading>" block followed by source
// provenance comment, optional italic description, and body.
//
// heading is taken as a parameter (rather than e.Name) so callers can
// prepend a prefix like "Agent: ".
func WriteSection(sb *strings.Builder, heading string, e spec.Entry) {
	writeSection(sb, heading, e, "")
}

// WriteInlineRule is WriteSection for a rule inlined into a root
// instruction file, where its globs have no file to live in. The section
// states them in an "Applies to:" line, so a scoped rule does not read as
// one for the whole repository.
func WriteInlineRule(sb *strings.Builder, r spec.Entry) {
	writeSection(sb, r.Name, r, InlineScopeLine(r))
}

// InlineScopeLine renders the "Applies to:" line for a rule whose globs
// narrow it, or "" when the rule applies everywhere or its globs cannot be
// shown safely. It reads the scope the way nested-file emission does.
func InlineScopeLine(r spec.Entry) string {
	if always, _ := r.Meta["alwaysApply"].(bool); always {
		return ""
	}
	patterns, err := scopePatterns(r, "")
	if err != nil || len(patterns) == 0 {
		return ""
	}
	quoted := make([]string, len(patterns))
	for i, p := range patterns {
		if p == "**" || strings.Contains(p, "`") {
			return ""
		}
		quoted[i] = "`" + p + "`"
	}
	return "Applies to: " + strings.Join(quoted, ", ")
}

func writeSection(sb *strings.Builder, heading string, e spec.Entry, scopeLine string) {
	body, shift := e.Body, 0
	if e.Kind == spec.KindRule || e.Kind == spec.KindSkill {
		body, shift = markdown.NestHeadings(body, 3)
	}
	sb.WriteString("### " + heading + "\n\n")
	if d := e.Description(); d != "" {
		body = "_" + d + "_\n\n" + body
	}
	if scopeLine != "" {
		body = scopeLine + "\n\n" + body
	}
	body += "\n\n"
	sb.WriteString(bodySourceComment(EntrySourcePath(e), body, shift, scopeLine != ""))
	sb.WriteString(body)
}

// WriteReference writes a "### <name>" reference block: provenance
// comment, italic description, and a `Source: <path>` pointer. Unlike
// WriteSection it does NOT inline the spec body — callers use it when
// the body lives in a separate generated file (e.g. one agent per
// TOML, one skill per folder) and the merged document only indexes
// them.
func WriteReference(sb *strings.Builder, e spec.Entry, sourcePath string) {
	sb.WriteString("### " + e.Name + "\n\n")
	sb.WriteString(SourceComment(EntrySourcePath(e)))
	if d := e.Description(); d != "" {
		sb.WriteString("_" + d + "_\n\n")
	}
	if sourcePath != "" {
		sb.WriteString("Source: `" + filepath.ToSlash(sourcePath) + "`\n\n")
	}
}

// EntrySourcePath is the provenance path stamped for e. A built-in spec
// lives in a per-machine cache, so it is named `builtin:<name>` instead.
func EntrySourcePath(e spec.Entry) string {
	if e.Layer == "builtin" {
		return "builtin:" + e.Name
	}
	return e.Path
}

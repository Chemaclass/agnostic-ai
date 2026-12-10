package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// Applicability of one configured instruction to one source file.
const (
	contextAlways     = "always"         // loads with no file condition
	contextMatch      = "match"          // a file or directory selector covers the file
	contextNoMatch    = "no-match"       // a selector exists and misses the file
	contextModel      = "model-selected" // the agent decides from the description
	contextManual     = "manual"         // loads only when @-mentioned
	contextExcluded   = "excluded"       // target selection drops it for this target
	contextNotEmitted = "not-emitted"    // sync writes no output for it on this target
	contextUnknown    = "unknown"        // semantics this command cannot evaluate
)

// contextOrder sorts the report so what applies reads first.
var contextOrder = map[string]int{
	contextAlways: 0, contextMatch: 1, contextModel: 2, contextManual: 3,
	contextUnknown: 4, contextNoMatch: 5, contextExcluded: 6, contextNotEmitted: 7,
}

// fileContextNote is printed with every report. The command reads
// configuration, never a live session.
const fileContextNote = "Configured applicability, not a record of the model's active context. " +
	"Opening or reading a file does not guarantee the tool loads a matching instruction."

// fileContextItem is one configured instruction and its applicability.
type fileContextItem struct {
	Status   string `json:"status"`
	Source   string `json:"source"`
	Output   string `json:"output,omitempty"`
	Selector string `json:"selector,omitempty"`
	Reason   string `json:"reason"`
}

// explainFileOutput is the JSON envelope for `explain --file`.
type explainFileOutput struct {
	Version string `json:"version"`
	Command string `json:"command"`
	File    string `json:"file"`
	Target  string `json:"target"`
	Note    string `json:"note"`
	// FileNote says the file is not on disk, so the report matched its
	// path only.
	FileNote     string            `json:"file_note,omitempty"`
	Instructions []fileContextItem `json:"instructions"`
}

// fileContextTargets lists the targets whose discovery semantics
// `explain --file` models. Each one is verified against vendor docs.
var fileContextTargets = []string{"cursor", "claude", "codex"}

// sourceMarkerRE captures the spec path from the `<!-- source: ... -->`
// marker WriteSection stamps before each section of a merged document.
var sourceMarkerRE = regexp.MustCompile(`(?m)^[ \t]*<!--\s*source:\s*(\S+)(?:\s+headings:\s*\+\d+)?(?:\s+scope:\s*1)?(?:\s+body-lines:\s*\d+)?\s*-->`)

// validateExplainInput rejects mixed or incomplete input modes before
// any project loading happens.
func validateExplainInput(args []string, file, target string) error {
	switch {
	case file != "" && len(args) > 0:
		return errs.Coded(errs.CodeFlagConflict, "--file cannot be combined with a spec or error code argument")
	case file != "" && target == "":
		return errs.Coded(errs.CodeFlagConflict, "--file requires --target (supported: %s)", strings.Join(fileContextTargets, ", "))
	case file == "" && target != "":
		return errs.Coded(errs.CodeFlagConflict, "--target needs --file or --context")
	case file == "" && len(args) == 0:
		return errs.Coded(errs.CodeFlagConflict, "explain needs a spec path, an AAI-NNN or LINTNNN code, --file, --context, or --inputs")
	}
	return nil
}

// explainFile reports which configured instructions apply to one
// project file for target, using the output sync would plan. It writes
// nothing: every emission runs in capture mode.
func explainFile(input, target string, cfg *config.Config, b spec.Bundle, projectRoot string) (explainFileOutput, error) {
	out, err := explainFileScope(input, target, cfg, b, projectRoot, false)
	return out, codeFileFlagError(err)
}

// codeFileFlagError gives a --file path outside the project, or a
// --target that file context does not cover, the flag error code for
// the command line. The served context view shows the plain error.
func codeFileFlagError(err error) error {
	_, outside := errors.AsType[outsideProjectError](err)
	_, unsupported := errors.AsType[unsupportedFileTargetError](err)
	if outside || unsupported {
		return errs.Coded(errs.CodeFlagConflict, "%w", err)
	}
	return err
}

// unsupportedFileTargetError is a --target whose instructions file
// context cannot report.
type unsupportedFileTargetError struct{ target string }

func (e unsupportedFileTargetError) Error() string {
	return fmt.Sprintf("explain --file: target %q is unsupported (supported: %s)", e.target, strings.Join(fileContextTargets, ", "))
}

// outsideProjectError is a --file path outside the project. The command
// line gives it the flag error code; the context view shows it as is.
type outsideProjectError struct{ input string }

func (e outsideProjectError) Error() string { return e.input + ": file is outside the project" }

// explainFileScope is explainFile for the context report, which passes
// notesOnly: there a directory or an unreadable path is noted like a missing file, since
// its callers read an error as a rejected file and target.
func explainFileScope(input, target string, cfg *config.Config, b spec.Bundle, projectRoot string, notesOnly bool) (explainFileOutput, error) {
	rel, fileNote, err := explainFilePath(input, target, projectRoot, notesOnly)
	if err != nil {
		return explainFileOutput{}, err
	}
	if !slices.Contains(cfg.Targets, target) {
		return explainFileOutput{}, notATargetError(target, cfg.Targets)
	}

	if err := adapters.ValidateScopedRules(cfg, b, cfg.Targets, projectLedger{}); err != nil {
		return explainFileOutput{}, err
	}
	docs, err := plannedInstructionDocs(cfg, b, func(p string) bool {
		if target == "codex" {
			return path.Base(p) == "AGENTS.md" || path.Base(p) == "AGENTS.override.md" ||
				p == filepath.ToSlash(adapters.EntryPointPath(cfg, "codex")) ||
				p == filepath.ToSlash(cfg.Outputs["codex"].RulesFile)
		}
		if target == "claude" {
			return filepath.Ext(p) == ".md" ||
				p == filepath.ToSlash(adapters.EntryPointPath(cfg, "claude")) ||
				p == filepath.ToSlash(cfg.Outputs["claude"].RulesFile)
		}
		return path.Base(p) == "AGENTS.md"
	})
	if err != nil {
		return explainFileOutput{}, err
	}
	adapter, err := adapters.Resolve(target)
	if err != nil {
		return explainFileOutput{}, err
	}
	included := b.For(target).Rules
	reached := map[string]bool{}
	var items []fileContextItem
	switch target {
	case "claude":
		items, err = claudeFileItems(cfg, b, adapter, docs, rel, projectRoot, reached)
	case "codex":
		items, err = codexFileItems(cfg, b, adapter, docs, rel, projectRoot, reached)
	default:
		items, err = cursorFileItems(cfg, b, adapter, docs, rel, reached)
	}
	if err != nil {
		return explainFileOutput{}, err
	}
	items = append(items, unreachedRuleItems(b.Rules, included, reached, target)...)

	sort.SliceStable(items, func(i, j int) bool {
		if contextOrder[items[i].Status] != contextOrder[items[j].Status] {
			return contextOrder[items[i].Status] < contextOrder[items[j].Status]
		}
		if items[i].Output != items[j].Output {
			return items[i].Output < items[j].Output
		}
		return items[i].Source < items[j].Source
	})
	return explainFileOutput{
		Version:      "1",
		Command:      "explain",
		File:         rel,
		Target:       target,
		Note:         fileContextNote,
		FileNote:     fileNote,
		Instructions: items,
	}, nil
}

func cursorFileItems(cfg *config.Config, b spec.Bundle, adapter adapters.Adapter, docs []instructionDoc, rel string, reached map[string]bool) ([]fileContextItem, error) {
	files, err := captureEmit(adapter, b, cfg, adapters.DiscardNotes)
	if err != nil {
		return nil, fmt.Errorf("cursor: %w", err)
	}
	byName := make(map[string]spec.Entry)
	for _, r := range b.For("cursor").Rules {
		byName[r.Name] = r
	}
	var items []fileContextItem
	for _, f := range files {
		if filepath.Ext(f.Path) != ".mdc" {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(f.Path), ".mdc")
		item := classifyMDC(f.Content, rel)
		item.Output = filepath.ToSlash(f.Path)
		if r, ok := byName[name]; ok {
			item.Source = filepath.ToSlash(adapters.EntrySourcePath(r))
			reached[item.Source] = true
		}
		items = append(items, item)
	}
	for _, d := range docs {
		items = append(items, agentsDocItems(d, rel, reached)...)
	}
	return items, nil
}

// instructionDoc holds a planned instruction document and its writers.
type instructionDoc struct {
	Path          string
	Content       string
	Writers       []string
	CanonicalBody bool
}

// plannedInstructionDocs captures entry points and adapter documents without writing them.
func plannedInstructionDocs(cfg *config.Config, b spec.Bundle, accept func(string) bool) ([]instructionDoc, error) {
	byPath := map[string]*instructionDoc{}
	add := func(p, content, writer string) {
		p = filepath.ToSlash(p)
		if !accept(p) || cfg.IsUnmanaged(p) {
			return
		}
		d, ok := byPath[p]
		if !ok {
			d = &instructionDoc{Path: p, Content: content}
			byPath[p] = d
		}
		d.Writers = append(d.Writers, writer)
	}

	sess := newProjectPredictingSession()
	sess.StartCapture()
	body, err := resolveAgnosticBody(sess, false)
	sess.StopCapture()
	if err != nil {
		return nil, err
	}
	entryPoints, err := renderEntryPointFiles(cfg, b, cfg.Targets, body, sess.Notes())
	if err != nil {
		return nil, err
	}
	for _, f := range entryPoints {
		for _, t := range cfg.Targets {
			if !adapters.LegacyRulesFileOwnsEntryPoint(cfg, t) && adapters.EntryPointPath(cfg, t) == f.Path {
				add(f.Path, f.Content, t)
				if d := byPath[filepath.ToSlash(f.Path)]; d != nil {
					d.CanonicalBody = true
				}
			}
		}
	}
	for _, t := range cfg.Targets {
		a, err := adapters.Resolve(t)
		if err != nil {
			continue
		}
		captured, err := captureEmit(a, b, cfg, adapters.DiscardNotes)
		if err != nil {
			return nil, adapters.TargetError(t, err)
		}
		for _, f := range captured {
			add(f.Path, f.Content, t)
		}
	}
	docs := make([]instructionDoc, 0, len(byPath))
	for _, d := range byPath {
		docs = append(docs, *d)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Path < docs[j].Path })
	return docs, nil
}

// agentsDocItems reports one AGENTS.md: the canonical entry-point body
// for a root file, then every spec section it carries. A root file has
// no activation metadata; a nested one covers its directory subtree.
func agentsDocItems(d instructionDoc, rel string, reached map[string]bool) []fileContextItem {
	dir := path.Dir(d.Path)
	writers := strings.Join(d.Writers, ", ")
	var status, selector, reason string
	if dir == "." {
		status, selector = contextAlways, "project-root AGENTS.md"
		reason = "written for " + writers + "; Cursor reads the project-root AGENTS.md, which has no activation metadata"
	} else {
		selector = "directory: " + dir
		if strings.HasPrefix(rel, dir+"/") {
			status = contextMatch
			reason = "written for " + writers + "; the file is under " + dir + "/ and Cursor reads AGENTS.md in subdirectories"
		} else {
			status = contextNoMatch
			reason = "written for " + writers + "; the file is outside " + dir + "/"
		}
	}
	item := func(source string) fileContextItem {
		return fileContextItem{Status: status, Source: source, Output: d.Path, Selector: selector, Reason: reason}
	}
	var items []fileContextItem
	if dir == "." {
		items = append(items, item(adapters.AgnosticEntryPointPath))
	}
	for _, m := range sourceMarkerRE.FindAllStringSubmatch(d.Content, -1) {
		reached[m[1]] = true
		items = append(items, item(m[1]))
	}
	return items
}

// unreachedRuleItems explains rules with no instruction reaching the
// target: dropped by target selection, or skipped during emission.
// reached is keyed by the slash-separated source sync stamps.
func unreachedRuleItems(all, included []spec.Entry, reached map[string]bool, target string) []fileContextItem {
	in := make(map[string]bool, len(included))
	for _, r := range included {
		in[r.Path] = true
	}
	var items []fileContextItem
	for _, r := range all {
		source := filepath.ToSlash(adapters.EntrySourcePath(r))
		switch {
		case !in[r.Path]:
			items = append(items, fileContextItem{
				Status: contextExcluded,
				Source: source,
				Reason: "target selection (target, targets, target-exclude) leaves out " + target,
			})
		case !reached[source]:
			items = append(items, fileContextItem{
				Status: contextNotEmitted,
				Source: source,
				Reason: "sync writes no " + target + " instruction for this rule; `agnostic-ai sync` prints the coverage note",
			})
		}
	}
	return items
}

// cursorRuleFront is the `.mdc` frontmatter Cursor reads to decide when
// a rule loads (cursor.com/docs/rules, "Rule anatomy").
type cursorRuleFront struct {
	Description string `yaml:"description"`
	Globs       any    `yaml:"globs"`
	AlwaysApply *bool  `yaml:"alwaysApply"`
}

// classifyMDC applies Cursor's documented alwaysApply/description/globs
// matrix to one planned `.mdc` file:
//   - alwaysApply: true loads in every session; globs and description are ignored.
//   - alwaysApply: false with globs auto-attaches when a matching file is in context.
//   - alwaysApply: false with a description and no globs is model-selected.
//   - alwaysApply: false with neither loads only when @-mentioned.
//
// Anything outside that matrix is reported unknown instead of guessed.
func classifyMDC(content, rel string) fileContextItem {
	raw, _, _, ok := spec.SplitRawFrontmatter([]byte(content))
	var fm cursorRuleFront
	if !ok || yaml.Unmarshal(raw, &fm) != nil || fm.AlwaysApply == nil {
		return fileContextItem{Status: contextUnknown, Reason: "the planned .mdc has no readable alwaysApply frontmatter"}
	}
	if *fm.AlwaysApply {
		return fileContextItem{Status: contextAlways, Selector: "alwaysApply: true", Reason: "Cursor includes it in every chat session"}
	}
	if fm.Globs != nil {
		globs, isString := fm.Globs.(string)
		if !isString {
			return fileContextItem{Status: contextUnknown, Selector: "globs", Reason: "globs is not a comma-separated string"}
		}
		if strings.TrimSpace(globs) != "" {
			return classifyGlobs(globs, rel)
		}
	}
	if strings.TrimSpace(fm.Description) != "" {
		return fileContextItem{Status: contextModel, Selector: "description", Reason: "Cursor's agent reads the description and decides whether the rule is relevant"}
	}
	return fileContextItem{Status: contextManual, Selector: "@-mention", Reason: "Cursor includes it only when the rule is @-mentioned in chat"}
}

// classifyGlobs matches rel against Cursor's comma-separated globs.
// Brace sets, character classes, and negation have no documented Cursor
// semantics, so a pattern using them makes the result unknown unless
// another pattern already matches.
func classifyGlobs(globs, rel string) fileContextItem {
	selector := "globs: " + globs
	unknown := false
	for _, p := range spec.GlobList(globs) {
		if strings.ContainsAny(p, "{}[]!") {
			unknown = true
			continue
		}
		re, err := compileGlob(p)
		if err != nil {
			unknown = true
			continue
		}
		if re.MatchString(rel) {
			return fileContextItem{Status: contextMatch, Selector: selector, Reason: "pattern " + p + " matches the file; Cursor auto-attaches the rule when a matching file is in context"}
		}
	}
	if unknown {
		return fileContextItem{Status: contextUnknown, Selector: selector, Reason: "a pattern uses syntax Cursor does not document (braces, classes, or negation)"}
	}
	return fileContextItem{Status: contextNoMatch, Selector: selector, Reason: "no pattern matches the file"}
}

func runExplainForFile(cmd *cobra.Command, cfg *config.Config, bundle spec.Bundle, file, target string, jsonOut bool) error {
	// Every rule renders alone, and each render reads the state file
	// through the prior-state hooks unless it is held.
	defer holdStateFile(".")()
	report, err := explainFile(file, target, cfg, bundle, ".")
	if err != nil {
		return err
	}
	if jsonOut {
		if report.Instructions == nil {
			report.Instructions = []fileContextItem{}
		}
		return writeEscapedJSON(cmd.OutOrStdout(), report)
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "%s (%s)\n", term.Printable(report.File), report.Target)
	_, _ = fmt.Fprintf(out, "%s\n", report.Note)
	if report.FileNote != "" {
		_, _ = fmt.Fprintf(out, "note: %s\n", term.Printable(report.FileNote))
	}
	_, _ = fmt.Fprintln(out)
	if len(report.Instructions) == 0 {
		_, _ = fmt.Fprintln(out, "  (no configured instructions)")
	}
	for _, it := range report.Instructions {
		output := it.Output
		if output == "" {
			output = "(no " + report.Target + " output)"
		}
		_, _ = fmt.Fprintf(out, "  [%s] %s <- %s\n", it.Status, term.Printable(output), term.Printable(it.Source))
		detail := it.Reason
		if it.Selector != "" {
			detail = it.Selector + ": " + detail
		}
		_, _ = fmt.Fprintf(out, "      %s\n", term.Printable(detail))
	}
	return nil
}

// explainFilePath checks what --file and --target say without the
// project config: a target the report cannot model, a path outside the
// project, and a folder are mistakes. It returns the project-relative
// path and a note when the file is not on disk, so a planned file still
// gets an answer.
func explainFilePath(input, target, projectRoot string, notesOnly bool) (rel, fileNote string, err error) {
	if !slices.Contains(fileContextTargets, target) {
		return "", "", unsupportedFileTargetError{target: target}
	}
	_, rel, err = normalizeInputPath(input, projectRoot)
	if err != nil {
		return "", "", err
	}
	rel = filepath.ToSlash(rel)
	if !filealias.RelativePathBelow(filepath.FromSlash(rel)) || filepath.IsAbs(rel) {
		return "", "", outsideProjectError{input: input}
	}
	// A planned file is a fair question, so a missing path still gets an
	// answer. A directory matches no file pattern and would mislead.
	info, statErr := statInProject(projectRoot, rel)
	switch {
	case errors.Is(statErr, os.ErrNotExist):
		fileNote = rel + " does not exist; matching is by path only"
	case statErr != nil:
		// os.Stat names the path itself, so keep only its cause.
		if pathErr, ok := errors.AsType[*fs.PathError](statErr); ok {
			statErr = pathErr.Err
		}
		if !notesOnly {
			return "", "", fmt.Errorf("%s: %w", input, statErr)
		}
		// The context view reports by path, as it did before the check.
		fileNote = fmt.Sprintf("%s cannot be read (%v); matching is by path only", rel, statErr)
	case info.IsDir() && notesOnly:
		fileNote = rel + " is a directory, not a file"
	case info.IsDir():
		return "", "", errs.Coded(errs.CodeFlagConflict, "%s: is a directory; --file takes a file", input)
	}
	return rel, fileNote, nil
}

// statInProject stats rel through a root opened at projectRoot, so a
// path that leaves the project, by its spelling or through a link, is
// an error instead of a lookup outside it.
func statInProject(projectRoot, rel string) (fs.FileInfo, error) {
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.Stat(filepath.FromSlash(rel))
}

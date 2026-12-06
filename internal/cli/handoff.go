package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/mailbox"
)

type handoffWorktree struct {
	path, branch, head string
	bare, prunable     bool
}
type listedHandoff struct {
	path, branch, worktree, head, date, status, pr, dirty string
	automatic, detached, detachedExplicit                 bool
	modified                                              time.Time
}

func newHandoffCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "handoff", Short: "Inspect task handoffs shared across worktrees."}
	var asJSON bool
	list := &cobra.Command{
		Use: "list", Short: "List saved task handoffs and their local Git state.", Args: cobra.NoArgs,
		Long: "Prints one row per branch that has a saved handoff note, with the Git state of its worktree. " +
			"It reads only the header of each note and never changes or deletes one.\n\n" +
			"Notes are read from .agnostic-ai/local/handoffs/*.md, .agnostic-ai/local/HANDOFF.md and " +
			".agnostic-ai/local/HANDOFF.auto.md, in this project and in the same folder of the main worktree. " +
			"A note that Git tracks or does not ignore is skipped, and so is one reached through a link.\n\n" +
			"WORKTREE is \"removed\" when no live worktree has the branch checked out. " +
			"DIRTY is \"unknown\" when the worktree is removed or Git could not report its state. " +
			"HEAD, DATE, STATUS and PR come from the note, and \"-\" means the note does not give one. " +
			"The table shortens the commit and the paths; --json prints them in full.",
		Example: `  agnostic-ai handoff list
  agnostic-ai handoff list --json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root := memoryProjectRoot("")
			var worktrees []handoffWorktree
			var handoffs []listedHandoff
			if root != "" {
				worktrees = handoffWorktrees(root)
				var err error
				if handoffs, err = listHandoffFiles(root, worktrees); err != nil {
					return err
				}
			}
			if asJSON {
				rows := make([]handoffRow, len(handoffs))
				for i, note := range handoffs {
					rows[i] = handoffRow{note.branch, note.worktree, note.head, note.dirty, note.date, note.status, note.pr, note.path}
				}
				return writeIndentedJSON(cmd, rows)
			}
			if len(handoffs) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No task handoffs found.")
				return err
			}
			out := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(out, "BRANCH\tWORKTREE\tHEAD\tDIRTY\tDATE\tSTATUS\tPR\tFILE"); err != nil {
				return err
			}
			shown := canonicalDir(root)
			for _, note := range handoffs {
				head := note.head
				if handoffCommitID(head) {
					head = gitquery.ShortRevision(head)
				}
				dir, file := filepath.Split(handoffShownPath(shown, note.path))
				if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", handoffShortTask(note.branch), handoffShownPath(shown, note.worktree), head, note.dirty, note.date, note.status, note.pr, dir+handoffShortTask(file)); err != nil {
					return err
				}
			}
			if err := out.Flush(); err != nil {
				return err
			}
			if len(worktrees) > 0 && !worktrees[0].bare {
				for _, note := range handoffs {
					if handoffBranchMerged(root, note, worktrees[0]) {
						if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Review %s for removal: %s is merged into %s.\n", handoffShownPath(shown, note.path), note.branch, worktrees[0].branch); err != nil {
							return err
						}
					}
				}
			}
			return nil
		},
	}
	list.Flags().BoolVar(&asJSON, "json", false, "Print the rows as a JSON array, with the full commit and absolute paths")
	cmd.AddCommand(list)
	return rejectUnknownSubcommands(cmd)
}

// handoffRow is one row of handoff list --json.
type handoffRow struct {
	Branch   string `json:"branch"`
	Worktree string `json:"worktree"`
	Head     string `json:"head"`
	Dirty    string `json:"dirty"`
	Date     string `json:"date"`
	Status   string `json:"status"`
	PR       string `json:"pr"`
	File     string `json:"file"`
}

// handoffShownPath shortens an absolute path for a table row: relative to
// root when inside it, else from the home folder as ~/. Any other value,
// such as "removed", prints as it is.
func handoffShownPath(root, path string) string {
	if !filepath.IsAbs(path) {
		return path
	}
	if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	if short := homeRelative(path); strings.HasPrefix(short, "~/") {
		return short
	}
	return path
}

// handoffShortTask shortens the commit in the name of a detached task,
// detached-<commit ID>, or of its note file, which adds an extension.
func handoffShortTask(name string) string {
	rest, ok := strings.CutPrefix(name, "detached-")
	commit, _, _ := strings.Cut(rest, ".")
	if !ok || !handoffCommitID(commit) {
		return name
	}
	return "detached-" + gitquery.ShortRevision(commit) + rest[len(commit):]
}

// handoffCommitID reports whether head, a value read from a note, looks
// like a commit ID and not free text.
func handoffCommitID(head string) bool {
	if len(head) < 7 || len(head) > 64 {
		return false
	}
	for _, char := range head {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') && (char < 'A' || char > 'F') {
			return false
		}
	}
	return true
}

// handoffGitRun runs one read-only Git command in root, with stdin as its
// input, and returns its standard output. A test replaces it to count the
// commands.
var handoffGitRun = func(root, stdin string, args ...string) (string, error) {
	// Git reads the ignore files itself and waits on a pipe there.
	if args[0] == "check-ignore" {
		if err := gitquery.ExcludeFileProblem(root); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), againstGitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", gitquery.Args(append([]string{"--no-optional-locks"}, args...)...)...)
	cmd.Dir, cmd.Env = root, isolatedGitEnv()
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

func handoffGit(root string, args ...string) (string, error) {
	return handoffGitRun(root, "", args...)
}

// handoffTracked returns the files Git tracks in the project's local
// folder and its task store. A disk may open one file under another
// spelling of a folder or file name than the index holds, so Git matches
// the folder in any letter case and the caller compares each entry with a
// note on the disk. The path starts at the top level: Git compares the
// folders above the working one letter for letter. Git folds ASCII letters
// only.
func handoffTracked(project string) ([]os.FileInfo, error) {
	prefix, err := handoffGit(project, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	listed, err := handoffGit(project, "ls-files", "-z", "--", ":(top,literal,icase)"+strings.TrimRight(prefix, "\r\n")+".agnostic-ai/local")
	if err != nil {
		return nil, err
	}
	var tracked []os.FileInfo
	for name := range strings.SplitSeq(listed, "\x00") {
		if name == "" {
			continue
		}
		if info, err := os.Lstat(filepath.Join(project, filepath.FromSlash(name))); err == nil {
			tracked = append(tracked, info)
		}
	}
	return tracked, nil
}

// handoffChecks answers two questions for one project with three Git
// commands, however many files there are: whether Git ignores the task
// store, and which of files are safe to read. A safe file is a regular
// file reached through no link that Git ignores and does not track. When
// the batched ignore check fails, each file is checked on its own instead.
// safe returns the file it approved, or nil, so the reader can tell a file
// that was swapped since.
// The error is Git failing to say which files it tracks; safe then
// approves nothing.
func handoffChecks(project, store string, files []string) (storeIgnored bool, safe func(string) os.FileInfo, err error) {
	probe := filepath.Join(store, "handoff.md")
	infos := map[string]os.FileInfo{}
	var ask []string
	if handoffNoSymlinks(project, store) {
		ask = append(ask, probe)
	}
	for _, path := range files {
		if !handoffNoSymlinks(project, path) {
			continue
		}
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			infos[path] = info
			ask = append(ask, path)
		}
	}
	none := func(string) os.FileInfo { return nil }
	if len(ask) == 0 {
		return false, none, nil
	}
	// check-ignore exits 1 when it matched no path, which is an answer.
	ignored, err := handoffGitRun(project, strings.Join(ask, "\x00")+"\x00", "check-ignore", "-z", "--stdin")
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		ignored, err = "", nil
	}
	var isIgnored func(string) bool
	if err != nil {
		storeIgnored = handoffIgnoredStore(project)
		isIgnored = func(path string) bool {
			_, err := handoffGit(project, "check-ignore", "-q", "--", path)
			return err == nil
		}
	} else {
		// Git echoes each ignored path as it was given, bar the separator.
		names := map[string]bool{}
		for name := range strings.SplitSeq(ignored, "\x00") {
			names[filepath.ToSlash(name)] = true
		}
		storeIgnored = names[filepath.ToSlash(probe)]
		isIgnored = func(path string) bool { return names[filepath.ToSlash(path)] }
	}
	// Only an ignored file needs the list of tracked files. A folder
	// outside Git has none, so it is never asked there.
	for path := range infos {
		if !isIgnored(path) {
			delete(infos, path)
		}
	}
	if len(infos) == 0 {
		return storeIgnored, none, nil
	}
	// With no list of tracked files, no file is known to be untracked.
	tracked, err := handoffTracked(project)
	if err != nil {
		return storeIgnored, none, err
	}
	return storeIgnored, func(path string) os.FileInfo {
		info, ok := infos[path]
		if !ok || slices.ContainsFunc(tracked, func(other os.FileInfo) bool { return os.SameFile(info, other) }) {
			return nil
		}
		return info
	}, nil
}

func handoffWorktrees(root string) []handoffWorktree {
	raw, err := handoffGit(root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil
	}
	var out []handoffWorktree
	current := handoffWorktree{}
	for _, field := range strings.Split(raw, "\x00") {
		if field == "" {
			if current.path != "" {
				out = append(out, current)
				current = handoffWorktree{}
			}
			continue
		}
		key, value, _ := strings.Cut(field, " ")
		switch key {
		case "worktree":
			current.path = canonicalDir(value)
		case "branch":
			current.branch = strings.TrimPrefix(value, "refs/heads/")
		case "HEAD":
			current.head = value
		case "bare":
			current.bare = true
		case "prunable":
			current.prunable = true
		}
	}
	if current.path != "" {
		out = append(out, current)
	}
	return out
}

func handoffResume(ctx context.Context, folder string) (*mailbox.Resume, *mailbox.Refusal) {
	outsideWorktree := &mailbox.Refusal{
		Guard: "refs", Reason: "The sender's folder is outside a Git worktree.",
		Next: "Open a Git worktree or choose a local session in one.",
	}
	worktree, err := mailbox.ResolveClaimWorktree(ctx, folder)
	if err != nil {
		if refusal, ok := errors.AsType[*mailbox.Refusal](err); ok && refusal.Guard == "secret" {
			return nil, refusal
		}
		return nil, outsideWorktree
	}
	folder = canonicalDir(folder)
	if relative, err := filepath.Rel(worktree, folder); err != nil || !filepath.IsLocal(relative) {
		return nil, outsideWorktree
	}
	worktrees := handoffWorktrees(worktree)
	i := slices.IndexFunc(worktrees, func(candidate handoffWorktree) bool {
		return candidate.path == worktree && !candidate.bare && !candidate.prunable
	})
	if i < 0 || strings.Trim(worktrees[i].head, "0") == "" {
		return nil, &mailbox.Refusal{
			Guard: "refs", Reason: "The sender's Git commit could not be resolved.",
			Next: "Choose a worktree with a checked-out commit.",
		}
	}
	sender := worktrees[i]
	resume := &mailbox.Resume{Worktree: worktree, Branch: sender.branch, Head: sender.head}
	isUser := userRootMatcher()
	project := configuredMemoryProject(folder, worktree, isUser)
	if project == "" {
		if isUser(worktree) {
			return resume, nil
		}
		project = worktree
	}
	if project != worktree {
		resume.Project = project
	}
	notes, _ := readHandoffNotes(project, worktrees, false)
	branch := resume.Branch
	if branch == "" {
		branch = "detached-" + resume.Head
	}
	if note, ok := notes[branch]; ok {
		resume.Note, resume.NoteKind = note.path, "manual"
		if note.automatic {
			resume.NoteKind = "auto"
		}
	}
	return resume, nil
}

func readHandoffNotes(root string, worktrees []handoffWorktree, strict bool) (map[string]listedHandoff, error) {
	// The main worktree's project is read first, and only when Git
	// ignores its task store.
	projects, shared := []string{canonicalDir(root)}, ""
	if len(worktrees) > 0 && !worktrees[0].bare && !worktrees[0].prunable {
		top, err := handoffGit(root, "rev-parse", "--show-toplevel")
		if err == nil {
			prefix, err := filepath.Rel(canonicalDir(strings.TrimSpace(top)), root)
			if err == nil {
				candidate := canonicalDir(filepath.Join(worktrees[0].path, prefix))
				relative, err := filepath.Rel(worktrees[0].path, candidate)
				if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && candidate != projects[0] {
					shared = candidate
					projects = append([]string{shared}, projects...)
				}
			}
		}
	}
	notes := map[string]listedHandoff{}
	for _, project := range projects {
		store := filepath.Join(project, ".agnostic-ai", "local", "handoffs")
		var files []string
		var storeErr error
		if handoffNoSymlinks(project, store) {
			var entries []os.DirEntry
			entries, storeErr = os.ReadDir(store)
			for _, entry := range entries {
				if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".md") {
					files = append(files, filepath.Join(store, entry.Name()))
				}
			}
		}
		legacy := []string{filepath.Join(project, ".agnostic-ai", "local", "HANDOFF.md"), filepath.Join(project, ".agnostic-ai", "local", "HANDOFF.auto.md")}
		storeIgnored, safe, err := handoffChecks(project, store, slices.Concat(files, legacy))
		if strict && err != nil {
			return nil, fmt.Errorf("%s: %w", project, err)
		}
		if !storeIgnored {
			if project == shared {
				continue
			}
			files = nil
		} else if strict && storeErr != nil && !os.IsNotExist(storeErr) {
			return nil, fmt.Errorf("%s: %w", store, storeErr)
		}
		for _, path := range append(files, legacy...) {
			approved := safe(path)
			if approved == nil {
				continue
			}
			note, ok, err := readHandoffHeader(path, approved)
			if strict && err != nil {
				return nil, err
			}
			if err != nil || !ok {
				continue
			}
			note.branch = handoffTaskBranch(note, worktrees)
			previous, exists := notes[note.branch]
			if !exists || previous.automatic && !note.automatic || previous.automatic == note.automatic && handoffNewer(note, previous) {
				notes[note.branch] = note
			}
		}
	}
	return notes, nil
}

func listHandoffFiles(root string, worktrees []handoffWorktree) ([]listedHandoff, error) {
	notes, err := readHandoffNotes(root, worktrees, true)
	if err != nil {
		return nil, err
	}
	out := make([]listedHandoff, 0, len(notes))
	dirty := map[string]string{}
	for _, note := range notes {
		note.worktree = "removed"
		note.dirty = "unknown"
		for _, worktree := range worktrees {
			branch := worktree.branch
			if branch == "" {
				branch = "detached-" + worktree.head
			}
			if worktree.bare || worktree.prunable || branch != note.branch {
				continue
			}
			note.worktree = worktree.path
			if state, ok := dirty[worktree.path]; ok {
				note.dirty = state
			} else {
				raw, err := handoffGit(worktree.path, "status", "--porcelain", "--untracked-files=all")
				state := "unknown"
				if err == nil {
					state = "clean"
					if strings.TrimSpace(raw) != "" {
						state = "dirty"
					}
				}
				dirty[worktree.path] = state
				note.dirty = state
			}
			break
		}
		out = append(out, note)
	}
	slices.SortFunc(out, func(a, b listedHandoff) int { return strings.Compare(a.branch, b.branch) })
	return out, nil
}

func handoffIgnoredStore(project string) bool {
	if !handoffNoSymlinks(project, filepath.Join(project, ".agnostic-ai", "local", "handoffs")) {
		return false
	}
	_, err := handoffGit(project, "check-ignore", "-q", "--", filepath.Join(project, ".agnostic-ai", "local", "handoffs", "handoff.md"))
	return err == nil
}

func handoffNoSymlinks(root, path string) bool {
	for path != root {
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return false
		} else if err != nil && !os.IsNotExist(err) {
			return false
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
	return true
}

var handoffHeaderField = regexp.MustCompile(`(?:^| \| )(tool|date|branch|head):[ \t]*`)

// readHandoffHeader reads the header of the note at path. approved is the
// file the safety checks saw there. The checks ran a while ago, so a path
// that now names a link or another file is skipped, before it is opened
// and again on the opened file.
func readHandoffHeader(path string, approved os.FileInfo) (listedHandoff, bool, error) {
	note := listedHandoff{path: path, status: "-", pr: "-", head: "-", date: "-"}
	if now, err := os.Lstat(path); err != nil || !now.Mode().IsRegular() || !os.SameFile(approved, now) {
		return note, false, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return note, false, fmt.Errorf("%s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return note, false, fmt.Errorf("%s: %w", path, err)
	}
	if !os.SameFile(approved, info) {
		return note, false, nil
	}
	note.modified = info.ModTime()
	scan := bufio.NewScanner(io.LimitReader(file, 16*1024))
	scan.Buffer(make([]byte, 1024), 16*1024)
	for line := 0; line < 3 && scan.Scan(); line++ {
		text := strings.TrimSpace(scan.Text())
		if line == 0 {
			switch text {
			case "# Handoff":
			case "# Automatic handoff":
				note.automatic = true
			default:
				return note, false, nil
			}
			continue
		}
		if line == 2 {
			note.readWorktreeHeader(text)
			continue
		}
		fields := handoffHeaderField.FindAllStringSubmatchIndex(text, -1)
		for i, field := range fields {
			end := len(text)
			if i+1 < len(fields) {
				end = fields[i+1][0]
			}
			value := strings.TrimSpace(text[field[1]:end])
			if value == "" {
				continue
			}
			switch text[field[2]:field[3]] {
			case "branch":
				note.branch = value
			case "head":
				note.head = value
			case "date":
				note.date = value
			}
		}
	}
	if err := scan.Err(); err != nil {
		return note, false, fmt.Errorf("%s: read header: %w", path, err)
	}
	return note, note.branch != "", nil
}

func (note *listedHandoff) readWorktreeHeader(text string) {
	value, ok := strings.CutPrefix(text, "worktree: ")
	if !ok {
		return
	}
	if note.automatic {
		if path, ok := strings.CutSuffix(value, " | detached: true"); ok {
			value, note.detached, note.detachedExplicit = path, true, true
		} else if path, ok := strings.CutSuffix(value, " | detached: false"); ok {
			value, note.detachedExplicit = path, true
		}
	} else if prAt := strings.LastIndex(value, " | pr: "); prAt >= 0 {
		beforePR := value[:prAt]
		if statusAt := strings.LastIndex(beforePR, " | status: "); statusAt >= 0 {
			status := strings.TrimSpace(beforePR[statusAt+len(" | status: "):])
			pr := strings.TrimSpace(value[prAt+len(" | pr: "):])
			if status != "" && pr != "" {
				note.status, note.pr = status, pr
				value = beforePR[:statusAt]
			}
		}
	}
	note.worktree = strings.TrimSpace(value)
}

func handoffNewer(a, b listedHandoff) bool {
	at, aok := handoffDate(a.date)
	bt, bok := handoffDate(b.date)
	if aok && bok && !at.Equal(bt) {
		return at.After(bt)
	}
	return a.modified.After(b.modified)
}

func handoffDate(value string) (time.Time, bool) {
	for _, format := range []string{time.RFC3339, "2006-01-02T15:04Z"} {
		if parsed, err := time.Parse(format, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func handoffTaskBranch(note listedHandoff, worktrees []handoffWorktree) string {
	if !note.automatic || note.branch != "detached" || note.head == "-" {
		return note.branch
	}
	key := "detached-" + note.head
	if note.detachedExplicit {
		if note.detached {
			return key
		}
		return note.branch
	}
	if filepath.Base(note.path) == key+".auto.md" {
		return key
	}
	if filepath.IsAbs(note.worktree) {
		path := canonicalDir(note.worktree)
		for _, worktree := range worktrees {
			if worktree.path == path {
				if worktree.branch == "" && !worktree.bare {
					return key
				}
				return note.branch
			}
		}
	}
	if !slices.ContainsFunc(worktrees, func(worktree handoffWorktree) bool { return worktree.branch == "detached" }) && slices.ContainsFunc(worktrees, func(worktree handoffWorktree) bool {
		return worktree.branch == "" && !worktree.bare && worktree.head == note.head
	}) {
		return key
	}
	return note.branch
}

func handoffBranchMerged(root string, note listedHandoff, main handoffWorktree) bool {
	if note.branch == main.branch || main.branch == "" || note.head == "-" || note.worktree != "removed" && note.dirty != "clean" {
		return false
	}
	if !handoffCommitID(note.head) {
		return false
	}
	ref := "refs/heads/" + note.branch
	if _, err := handoffGit(root, "show-ref", "--verify", "--quiet", ref); err != nil {
		return false
	}
	if _, err := handoffGit(root, "merge-base", "--is-ancestor", note.head, ref); err != nil {
		return false
	}
	_, err := handoffGit(root, "merge-base", "--is-ancestor", ref, main.head)
	return err == nil
}

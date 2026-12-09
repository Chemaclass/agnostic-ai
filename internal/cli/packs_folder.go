package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

// splitSourceFolder splits a Git source written as "repo//folder" into
// the repository and the folder inside it, as Go and Terraform write it.
// The "//" of a scheme is not a split, and a local folder is kept whole,
// since it can already point at any folder.
func splitSourceFolder(source string) (repo, folder string, ok bool) {
	if isLocalSource(source) {
		return source, "", false
	}
	start := 0
	if scheme := strings.Index(source, "://"); scheme >= 0 {
		start = scheme + len("://")
	}
	at := strings.Index(source[start:], "//")
	if at < 0 {
		return source, "", false
	}
	repo = source[:start+at]
	// "https://host//org/repo" names no repository before its "//", so
	// it goes to Git whole, as it always has.
	hasRepo := sourceHasPath(repo)
	if strings.HasPrefix(repo, "git@") {
		hasRepo = isSCPLikeSource(repo)
	}
	if !hasRepo {
		return source, "", false
	}
	return repo, source[start+at+len("//"):], true
}

// trimSourceFolder drops the slashes that end the folder of a
// "repo//folder" source, so the lockfile records one spelling.
func trimSourceFolder(source string) string {
	repo, folder, ok := splitSourceFolder(source)
	if !ok {
		return source
	}
	return repo + "//" + strings.TrimRight(folder, "/")
}

// packRefusedError is a pack that was fetched and then refused for what
// it holds, which fetching it again, or at another commit, would not
// change.
type packRefusedError struct{ err error }

func (e *packRefusedError) Error() string { return e.err.Error() }
func (e *packRefusedError) Unwrap() error { return e.err }

// checkSourceFolder refuses a folder that could name anything but a
// folder below the repository root, or that Git could read as an option.
// A query or fragment is refused without printing the folder, since a
// token can ride in either.
func checkSourceFolder(folder string) error {
	if sourceHasQuery(folder) {
		return errors.New("the folder after // must not hold ?, #, %3F or %23; name a folder inside the repository, as in host/org/repo//agents/pack")
	}
	// The folder is not printed: a token can ride in it in any spelling.
	refuse := func(why string) error {
		return fmt.Errorf("the folder after // %s; name a folder inside the repository, as in host/org/repo//agents/pack", why)
	}
	if folder == "" {
		return refuse("is empty")
	}
	if strings.HasPrefix(folder, "/") || strings.HasPrefix(folder, `\`) {
		return refuse("must not start with a slash")
	}
	if len(folder) >= 2 && folder[1] == ':' {
		return refuse("must not start with a drive letter")
	}
	for segment := range strings.SplitSeq(strings.ReplaceAll(strings.TrimSuffix(folder, "/"), `\`, "/"), "/") {
		switch {
		case segment == "" || segment == ".":
			return refuse("has an empty part")
		case segment == "..":
			return refuse("must not hold ..")
		case strings.HasPrefix(segment, "-"):
			return refuse("has a part that starts with -")
		}
	}
	if !filepath.IsLocal(filepath.FromSlash(folder)) {
		return refuse("is not a path inside the repository")
	}
	return nil
}

// fetchGitPack fills dest with the pack that source names. fetch gets the
// repository, without its Git folder, into the folder it is given. For a
// "repo//folder" source that is a scratch folder beside dest, in the
// staging folder that installPack removes, and only the folder is moved
// into dest. A link in the pack is kept as a link, as in a pack from a
// repository root, and refused when it leads outside the pack.
func fetchGitPack(ctx context.Context, source, dest string, fetch func(repo, into string) (string, error)) (string, error) {
	repo, folder, hasFolder := splitSourceFolder(source)
	// A token can ride in any part of the path or the folder, which no
	// refusal below may print.
	shown := maskSourcePath(source)
	if !hasFolder {
		sha, err := fetch(repo, dest)
		if err != nil {
			return "", err
		}
		if err := checkClonedPackLinks(shown, dest); err != nil {
			return "", &packRefusedError{err}
		}
		return sha, nil
	}
	if err := checkSourceFolder(folder); err != nil {
		return "", &packRefusedError{err}
	}
	scratch := filepath.Join(filepath.Dir(dest), packStageRepoDir)
	if err := os.RemoveAll(scratch); err != nil {
		return "", fmt.Errorf("remove %s: %w", scratch, err)
	}
	sha, err := fetch(repo, scratch)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	pack, err := resolveSourceFolder(scratch, folder, shown)
	if err != nil {
		return "", &packRefusedError{err}
	}
	if err := checkClonedPackLinks(shown, pack); err != nil {
		return "", &packRefusedError{err}
	}
	if err := os.Rename(pack, dest); err != nil {
		return "", fmt.Errorf("%s: move the folder after // into the pack: %w", shown, err)
	}
	return sha, nil
}

// resolveSourceFolder returns the real path of folder in the repository
// cloned at clone. source names the repository in a refusal, as
// maskSourcePath shows it; the folder is not printed, since a token can
// ride in it. A repository can hold a link named like the folder that
// points anywhere on disk, so the resolved path must stay inside the
// clone.
func resolveSourceFolder(clone, folder, source string) (string, error) {
	realClone, err := filepath.EvalSymlinks(clone)
	if err != nil {
		return "", fmt.Errorf("%s: %w", clone, err)
	}
	pack, err := filepath.EvalSymlinks(filepath.Join(realClone, filepath.FromSlash(folder)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", &plainError{msg: source + ": the repository has no such folder as the one after //", err: err}
	}
	if err != nil {
		return "", &plainError{msg: source + ": cannot read the folder after //", err: err}
	}
	if _, inside := filealias.PathBelow(realClone, pack); !inside {
		return "", fmt.Errorf("%s: the folder after // is a link that leads outside the repository", source)
	}
	info, err := os.Stat(pack)
	if err != nil {
		return "", &plainError{msg: source + ": cannot read the folder after //", err: err}
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s: the folder after // is a file in the repository, not a folder", source)
	}
	return pack, nil
}

package projectfs

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	ConfigFileName        = "agnostic-ai.yaml"
	LocalOverrideFileName = "agnostic-ai.local.yaml"
	SourceBaseDir         = ".agnostic-ai"
)

// GitDirName reports whether one path segment names the Git folder on
// this system, as Git itself refuses it in a tree.
func GitDirName(seg string) bool {
	return gitDirName(seg, runtime.GOOS)
}

// gitDirName matches DotGitName, since case-insensitive and Windows file
// systems drop the difference. On Windows it also matches the short name
// `git~1`, and reads a segment with a colon as an NTFS stream of the file
// before the colon, so `.git::$INDEX_ALLOCATION` names the Git folder and
// `git:commit` does not.
func gitDirName(seg, goos string) bool {
	if DotGitName(seg) {
		return true
	}
	if goos != "windows" {
		return false
	}
	base, _, _ := strings.Cut(seg, ":")
	return DotGitName(base) || strings.EqualFold(strings.TrimRight(base, ". "), "git~1")
}

// ErrDataStream refuses a file name that NamesDataStream matches.
var ErrDataStream = errors.New("refusing a file name with a colon, which Windows stores as a hidden stream of the file before it")

// NamesDataStream reports whether p holds a colon after its volume on
// this system. Windows stores such a name as a hidden stream of the file
// named before the colon, not as a file of its own.
func NamesDataStream(p string) bool {
	return namesDataStream(p, runtime.GOOS)
}

// dataStreamCheck holds the check behind a pointer, so Access stays
// comparable.
type dataStreamCheck struct{ names func(string) bool }

// WithDataStream returns access with names in place of NamesDataStream.
func (access Access) WithDataStream(names func(string) bool) Access {
	access.dataStream = &dataStreamCheck{names: names}
	return access
}

// NamesDataStream is NamesDataStream, or the check WithDataStream set.
func (access Access) NamesDataStream(p string) bool {
	if access.dataStream == nil || access.dataStream.names == nil {
		return NamesDataStream(p)
	}
	return access.dataStream.names(p)
}

func namesDataStream(p, goos string) bool {
	return goos == "windows" && strings.Contains(p[len(filepath.VolumeName(p)):], ":")
}

// DotGitName reports whether seg is `.git` once case and trailing dots
// or spaces are ignored, on any system.
func DotGitName(seg string) bool {
	return strings.EqualFold(strings.TrimRight(seg, ". "), ".git")
}

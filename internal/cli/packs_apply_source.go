package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type packApplySource struct {
	name, sourceID string
	bundle         spec.Bundle
	checkout       string
}

func (s packApplySource) close() error {
	if s.checkout == "" {
		return nil
	}
	if err := os.RemoveAll(s.checkout); err != nil {
		return fmt.Errorf("remove temporary pack checkout %s: %w", s.checkout, err)
	}
	return nil
}

type packApplyOrigin struct {
	name, sourceID     string
	local, remote, ref string
}

func packApplySourceIdentity(source, root string) (name, sourceID string, err error) {
	origin, err := parsePackApplyOrigin(source, root)
	return origin.name, origin.sourceID, err
}

func parsePackApplyOrigin(source, root string) (packApplyOrigin, error) {
	var origin packApplyOrigin
	if source == "" || strings.HasPrefix(source, "-") || strings.ContainsAny(source, "\x00\r\n") {
		return origin, errors.New("packs apply: expected a Git repository URL or an explicit local folder")
	}
	if isLocalSource(source) {
		path := localPath(source)
		if path == "" {
			return origin, errors.New("packs apply: expected a local folder after file://")
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return origin, fmt.Errorf("resolve pack folder %s: %w", path, err)
		}
		origin.local = abs
		origin.name = derivePackName(abs)
		origin.sourceID = fmt.Sprintf("%x", sha256.Sum256([]byte("local\x00"+filepath.ToSlash(abs))))
	} else {
		remote, ref := splitSourceRef(source)
		if _, secret := sourcePassword(source); secret && sourceHasPath(source) {
			return origin, errors.New("packs apply: remove credentials from the Git source and use a Git credential helper or SSH")
		}
		if _, secret := sourcePassword(remote); secret {
			return origin, errors.New("packs apply: remove credentials from the Git source and use a Git credential helper or SSH")
		}
		if _, _, hasFolder := splitSourceFolder(remote); hasFolder || strings.Contains(ref, "//") {
			return origin, errors.New("packs apply: a folder inside a Git repository (//) is not read yet; clone the repository and pass the folder as ./path")
		}
		if strings.HasPrefix(ref, "-") || !validPackApplyRemote(remote) {
			return origin, errors.New("packs apply: expected a Git repository URL (HTTPS or SSH) or an explicit local folder beginning with ./")
		}
		origin.remote, origin.ref = gitSourceURL(remote), ref
		origin.name = derivePackName(remote)
		origin.sourceID = fmt.Sprintf("%x", sha256.Sum256([]byte("git\x00"+origin.remote+"\x00"+ref)))
	}
	if err := validatePackName(origin.name); err != nil {
		return packApplyOrigin{}, err
	}
	if !filepath.IsLocal(origin.name) {
		return packApplyOrigin{}, errors.New("packs apply: the source name is not a local file name")
	}
	return origin, nil
}

func validPackApplyRemote(source string) bool {
	if strings.HasPrefix(source, "git@") {
		return isSCPLikeSource(source)
	}
	if strings.Contains(source, "::") && !strings.Contains(source, "://") {
		return false
	}
	u, err := url.Parse(gitSourceURL(source))
	return err == nil && (u.Scheme == "https" || u.Scheme == "ssh") && u.Hostname() != "" &&
		strings.Trim(u.Path, "/") != "" && !u.ForceQuery && u.RawQuery == "" && u.Fragment == ""
}

func loadPackApplySource(ctx context.Context, source, root string) (_ packApplySource, resultErr error) {
	var loaded packApplySource
	if err := ctx.Err(); err != nil {
		return loaded, err
	}
	origin, err := parsePackApplyOrigin(source, root)
	if err != nil {
		return loaded, err
	}
	loaded.name, loaded.sourceID = origin.name, origin.sourceID
	folder := origin.local
	if origin.local != "" {
		folder, err = realAbs(folder)
		if err != nil {
			return packApplySource{}, fmt.Errorf("open pack folder %s: %w", origin.local, err)
		}
		info, err := os.Stat(folder)
		if err != nil {
			return packApplySource{}, fmt.Errorf("%s: %w", folder, err)
		}
		if !info.IsDir() {
			return packApplySource{}, fmt.Errorf("%s: not a pack folder", folder)
		}
	} else {
		if _, ok := bareLocalFolder(source); ok {
			return packApplySource{}, errors.New("packs apply: prefix the local folder with ./")
		}
		loaded.checkout, err = os.MkdirTemp("", "agnostic-pack-apply-")
		if err != nil {
			return packApplySource{}, fmt.Errorf("create temporary pack checkout: %w", err)
		}
		defer func() {
			if resultErr != nil {
				resultErr = errors.Join(resultErr, loaded.close())
			}
		}()
		folder = filepath.Join(loaded.checkout, "source")
		if err := clonePackApplySource(ctx, origin, folder); err != nil {
			return packApplySource{}, err
		}
	}
	if err := checkClonedPackLinks(origin.name, folder); err != nil {
		return packApplySource{}, err
	}
	loaded.bundle, err = spec.LoadLayered([]spec.Layer{{
		Name: layerNamePackPrefix + origin.name, Root: folder, Sources: defaultLayerSources(), RuleRoot: root, ReadRoot: folder,
	}})
	if err != nil {
		return packApplySource{}, err
	}
	if err := ctx.Err(); err != nil {
		return packApplySource{}, err
	}
	return loaded, nil
}

func clonePackApplySource(ctx context.Context, origin packApplyOrigin, dest string) error {
	clone := []string{
		"-c", "core.hooksPath=" + os.DevNull, "-c", "init.templateDir=",
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always",
		"clone", "--depth", "1", "--no-checkout", "--no-recurse-submodules",
	}
	if origin.ref != "" {
		clone = append(clone, "--branch", origin.ref)
	}
	clone = append(clone, "--", origin.remote, dest)
	env := packApplyGitEnv()
	if err := runPackApplyGit(ctx, "clone", filepath.Dir(dest), env, clone...); err != nil {
		return err
	}
	// This checkout interprets the pack's attributes without user or system filters.
	env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_COUNT=0")
	if err := runPackApplyGit(ctx, "checkout", dest, env,
		"-c", "core.hooksPath="+os.DevNull, "-c", "submodule.recurse=false", "checkout", "--detach", "HEAD"); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(dest, ".git")); err != nil {
		return fmt.Errorf("strip Git metadata from temporary pack checkout: %w", err)
	}
	return nil
}

func packApplyGitEnv() []string {
	return slices.DeleteFunc(gitquery.IsolatedEnv(os.Environ()), func(value string) bool {
		key, _, _ := strings.Cut(value, "=")
		switch strings.ToUpper(key) {
		case "GIT_CONFIG_PARAMETERS", "GIT_ALLOW_PROTOCOL", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES":
			return true
		}
		return strings.HasPrefix(strings.ToUpper(key), "GIT_TRACE")
	})
}

func runPackApplyGit(ctx context.Context, operation, dir string, env []string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", gitquery.Args(args...)...)
	cmd.Dir, cmd.Env = dir, env
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &plainError{msg: "packs apply: git " + operation + " failed; check the repository and ref", err: err}
	}
	return nil
}

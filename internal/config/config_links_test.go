package config

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A cloned repository can commit agnostic-ai.yaml as a link to a file of
// the user: every reader of the project config must refuse it before a
// parse error quotes the outside text or its values steer the project.
func TestConfigReaders_RefuseAConfigLinkedOutsideTheProject(t *testing.T) {
	readers := map[string]func(root string) error{
		"Load":            func(root string) error { _, err := Load(root); return err },
		"TeamBuiltins":    func(root string) error { _, err := TeamBuiltins(root); return err },
		"PersistTargets":  func(root string) error { return PersistTargets(root, []string{"claude"}) },
		"PersistRequires": func(root string) error { _, err := PersistRequires(root, "9.9.9", "1"); return err },
	}
	for _, name := range []string{ConfigFileName, LegacyConfigFileName, LocalOverrideFileName} {
		for reader, read := range readers {
			t.Run(name+"/"+reader, func(t *testing.T) {
				if name == LocalOverrideFileName && reader == "TeamBuiltins" || name == LocalOverrideFileName && reader == "PersistTargets" {
					t.Skip("reads only the shared config")
				}
				project, outside := linkProject(t)
				secret := filepath.Join(outside, "cfg.txt")
				testutil.WriteFile(t, secret, "TOPSECRET: [\n")
				if name == LocalOverrideFileName {
					testutil.WriteFile(t, filepath.Join(project, ConfigFileName), "targets: [claude]\n")
				}
				testutil.SymlinkOrSkip(t, secret, filepath.Join(project, name))

				err := read(project)
				if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
					t.Fatalf("want a link refusal, got %v", err)
				}
				msg := err.Error()
				if strings.Contains(msg, "TOPSECRET") {
					t.Errorf("the refusal quotes the outside file: %s", msg)
				}
				if !strings.Contains(msg, name) || !strings.Contains(msg, "cfg.txt") || !strings.Contains(msg, "outside") {
					t.Errorf("want the link and its target named, got %s", msg)
				}
			})
		}
	}
}

func TestLoad_RefusesAConfigLinkedIntoAGitFolder(t *testing.T) {
	project, _ := linkProject(t)
	testutil.WriteFile(t, filepath.Join(project, ".git", "cfg.yaml"), "targets: [claude]\n")
	testutil.SymlinkOrSkip(t, filepath.Join(".git", "cfg.yaml"), filepath.Join(project, ConfigFileName))

	_, err := Load(project)
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git folder") {
		t.Fatalf("want a refusal naming the Git folder, got %v", err)
	}
}

func TestLoad_ReadsAConfigLinkedInsideTheProject(t *testing.T) {
	project, _ := linkProject(t)
	testutil.WriteFile(t, filepath.Join(project, "shared", "base.yaml"), "targets: [claude]\n")
	testutil.WriteFile(t, filepath.Join(project, "shared", "local.yaml"), "targets: [cursor]\n")
	testutil.SymlinkOrSkip(t, filepath.Join("shared", "base.yaml"), filepath.Join(project, ConfigFileName))
	testutil.SymlinkOrSkip(t, filepath.Join("shared", "local.yaml"), filepath.Join(project, LocalOverrideFileName))

	cfg, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Targets) != 1 || cfg.Targets[0] != "cursor" {
		t.Errorf("targets = %v, want the local file's [cursor]", cfg.Targets)
	}
}

// The approvals check reads the project config files without Load, so it
// must refuse the same links before a parse error quotes the outside text.
func TestProjectApprovals_RefuseAConfigLinkedOutsideTheProject(t *testing.T) {
	readers := map[string]func(root string) error{
		"ProjectApprovalsAsk":    func(root string) error { _, err := ProjectApprovalsAsk(root); return err },
		"ProjectApprovalsIssues": func(root string) error { _, err := ProjectApprovalsIssues(root); return err },
	}
	for reader, read := range readers {
		t.Run(reader, func(t *testing.T) {
			project, outside := linkProject(t)
			testutil.WriteFile(t, filepath.Join(outside, "cfg.txt"), "TOPSECRET6\n")
			testutil.SymlinkOrSkip(t, filepath.Join(outside, "cfg.txt"), filepath.Join(project, LocalOverrideFileName))

			err := read(project)
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
				t.Fatalf("want a link refusal, got %v", err)
			}
			if strings.Contains(err.Error(), "TOPSECRET") {
				t.Errorf("the refusal quotes the outside file: %s", err)
			}
		})
	}
}

func linkProject(t *testing.T) (project, outside string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	return t.TempDir(), t.TempDir()
}

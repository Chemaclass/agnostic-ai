package cli

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestLoadUserConversations_UsesTheSharedSettingUntilTheLocalFileOverridesIt(t *testing.T) {
	source := t.TempDir()
	after, err := loadUserConversations(source)
	if err != nil || after != nil {
		t.Errorf("default threshold = %v, %v; want the scanner default", after, err)
	}
	writeFile(t, filepath.Join(source, config.ConfigFileName), "version: 1\nconversations:\n  stuckShellAfter: 45m\n")
	after, err = loadUserConversations(source)
	if err != nil || after == nil || *after != 45*time.Minute {
		t.Errorf("shared threshold = %v, %v; want 45m", after, err)
	}
	local := filepath.Join(source, "local", config.ConfigFileName)
	writeFile(t, local, "version: 1\nconversations: {}\n")
	after, err = loadUserConversations(source)
	if err != nil || after == nil || *after != 45*time.Minute {
		t.Errorf("empty local layer threshold = %v, %v; want 45m", after, err)
	}
	writeFile(t, local, "version: 1\nconversations:\n  stuckShellAfter: 0\n")
	after, err = loadUserConversations(source)
	if err != nil || after == nil || *after != 0 {
		t.Errorf("override threshold = %v, %v; want explicit zero", after, err)
	}
}

func TestLoadUserConversations_NamesTheInvalidFileAndSetting(t *testing.T) {
	for _, value := range []string{"-1m", "later", "10", "[1h]"} {
		t.Run(value, func(t *testing.T) {
			source := t.TempDir()
			file := filepath.Join(source, "local", config.ConfigFileName)
			writeFile(t, file, "version: 1\nconversations:\n  stuckShellAfter: "+value+"\n")
			_, err := loadUserConversations(source)
			if err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "stuckShellAfter") {
				t.Errorf("load with %s = %v", value, err)
			}
		})
	}
}

func TestServe_UsesHomeShellSettingsInBothScopes(t *testing.T) {
	for _, scope := range []string{"project", "global"} {
		for _, value := range []string{"0", "broken"} {
			t.Run(scope+"/"+value, func(t *testing.T) {
				source := t.TempDir()
				t.Setenv(envUserRoot, source)
				settings := filepath.Join(source, config.ConfigFileName)
				writeFile(t, settings, "version: 1\nconversations:\n  stuckShellAfter: "+value+"\n")
				args := []string{"--api-only", "--addr", "127.0.0.1:0", "--stop-with-stdin"}
				if scope == "global" {
					args = append(args, "--scope", "user")
				} else {
					project := t.TempDir()
					writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\n")
					args = append(args, "--dir", project)
				}
				cmd := newServeCmd()
				var out, warnings bytes.Buffer
				cmd.SetArgs(args)
				cmd.SetIn(strings.NewReader(""))
				cmd.SetOut(&out)
				cmd.SetErr(&warnings)
				if err := cmd.Execute(); err != nil || !strings.Contains(out.String(), "Serving agnostic-ai at http://127.0.0.1:") {
					t.Errorf("serve startup = %q, %v", out.String(), err)
				}
				if text := warnings.String(); value == "broken" {
					if !strings.Contains(text, settings) || !strings.Contains(text, "disabling the stuck shell warning and stop action") {
						t.Errorf("invalid threshold warning = %q", text)
					}
				} else if text != "" {
					t.Errorf("valid threshold warning = %q", text)
				}
			})
		}
	}
}

func TestLoadUserClaudeDirs_ExpandsHomeAndLetsTheLocalFileReplaceTheList(t *testing.T) {
	source, home := t.TempDir(), t.TempDir()
	dirs, err := loadUserClaudeDirs(source, home)
	if err != nil || dirs != nil {
		t.Fatalf("without the key = %v, %v; want nil, so the scan reads one folder as before", dirs, err)
	}
	writeFile(t, filepath.Join(source, config.ConfigFileName), "version: 1\nconversations:\n  claudeConfigDirs:\n    - ~/.claude\n    - ~/claude work/\n    - ~/.claude\n")
	dirs, err = loadUserClaudeDirs(source, home)
	want := []string{filepath.Join(home, ".claude"), filepath.Join(home, "claude work")}
	if err != nil || !slices.Equal(dirs, want) {
		t.Errorf("shared list = %q, %v; want %q, expanded, cleaned and listed once", dirs, err, want)
	}
	local := filepath.Join(source, "local", config.ConfigFileName)
	writeFile(t, local, "version: 1\nconversations:\n  stuckShellAfter: 45m\n")
	if dirs, err = loadUserClaudeDirs(source, home); err != nil || !slices.Equal(dirs, want) {
		t.Errorf("local file without the key = %q, %v; want the shared list", dirs, err)
	}
	other := filepath.Join(t.TempDir(), "personal")
	writeFile(t, local, "version: 1\nconversations:\n  claudeConfigDirs: ["+other+"]\n")
	if dirs, err = loadUserClaudeDirs(source, home); err != nil || !slices.Equal(dirs, []string{other}) {
		t.Errorf("local list = %q, %v; want it to replace the shared list", dirs, err)
	}
	writeFile(t, local, "version: 1\nconversations:\n  claudeConfigDirs: []\n")
	if dirs, err = loadUserClaudeDirs(source, home); err != nil || len(dirs) != 0 {
		t.Errorf("empty local list = %q, %v; want none, so the scan reads one folder as before", dirs, err)
	}
}

func TestLoadUserClaudeDirs_NamesTheFileAndKeyOfARelativeFolder(t *testing.T) {
	for _, value := range []string{"claude", "./.claude", `""`, "~other/.claude", "~", "[a]", "{a: b}"} {
		t.Run(value, func(t *testing.T) {
			source := t.TempDir()
			file := filepath.Join(source, config.ConfigFileName)
			writeFile(t, file, "version: 1\nconversations:\n  claudeConfigDirs:\n    - "+value+"\n")
			_, err := loadUserClaudeDirs(source, t.TempDir())
			if errs.CodeOf(err) != errs.CodeConfigDecode || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "conversations.claudeConfigDirs") {
				t.Errorf("load with %s = %v; want a config decode error naming %s and the key", value, err, file)
			}
		})
	}
}

func TestLoadUserClaudeDirs_KeepsTheShellSettingApart(t *testing.T) {
	source := t.TempDir()
	writeFile(t, filepath.Join(source, config.ConfigFileName), "version: 1\nconversations:\n  stuckShellAfter: 45m\n  claudeConfigDirs: [relative]\n")
	if after, err := loadUserConversations(source); err != nil || after == nil || *after != 45*time.Minute {
		t.Errorf("threshold beside a bad folder list = %v, %v; want 45m", after, err)
	}
	listed := filepath.Join(t.TempDir(), "claude")
	for _, threshold := range []string{"later", "[1h]"} {
		writeFile(t, filepath.Join(source, config.ConfigFileName), "version: 1\nconversations:\n  stuckShellAfter: "+threshold+"\n  claudeConfigDirs: ["+listed+"]\n")
		if dirs, err := loadUserClaudeDirs(source, t.TempDir()); err != nil || !slices.Equal(dirs, []string{listed}) {
			t.Errorf("folder list beside threshold %s = %q, %v; want it read", threshold, dirs, err)
		}
	}
	writeFile(t, filepath.Join(source, config.ConfigFileName), "version: 1\nconversations:\n  stuckShellAfter: 45m\n  claudeConfigDirs: ~/.claude-personal\n")
	if after, err := loadUserConversations(source); err != nil || after == nil || *after != 45*time.Minute {
		t.Errorf("threshold beside a folder that is no list = %v, %v; want 45m", after, err)
	}
}

func TestServedClaudeDirs_IgnoresTheKeyInAProjectConfig(t *testing.T) {
	t.Setenv(envUserRoot, t.TempDir())
	project := t.TempDir()
	writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\nconversations:\n  claudeConfigDirs: [~/.claude, ~/.claude-personal]\n")
	testutil.Chdir(t, project)
	var warnings bytes.Buffer
	if dirs := servedClaudeDirs(&warnings); dirs != nil || warnings.Len() != 0 {
		t.Errorf("dirs = %q, warnings %q; want none: only the home config lists folders", dirs, warnings.String())
	}
}

func TestServedClaudeDirs_WarnsAndReadsOneFolderWhenTheListIsInvalid(t *testing.T) {
	source := t.TempDir()
	t.Setenv(envUserRoot, source)
	settings := filepath.Join(source, config.ConfigFileName)
	writeFile(t, settings, "version: 1\nconversations:\n  claudeConfigDirs: [relative]\n")
	var warnings bytes.Buffer
	if dirs := servedClaudeDirs(&warnings); dirs != nil {
		t.Errorf("dirs = %q; want none on an invalid list", dirs)
	}
	if text := warnings.String(); !strings.Contains(text, settings) || !strings.Contains(text, "one Claude Code config folder") {
		t.Errorf("warning = %q", text)
	}
}

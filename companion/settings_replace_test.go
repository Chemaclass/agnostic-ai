package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveSettingsChange_KeepsBothConcurrentEditsAndUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "companion.json")
	if err := os.WriteFile(path, []byte(`{"future":{"keep":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, change := range []func(*settings){
		func(saved *settings) { saved.DimWhenIdle = true },
		func(saved *settings) { saved.SmallCompanion = true },
	} {
		go func() {
			<-start
			results <- saveSettingsChange(path, settings{}, change)
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	saved, fields, _, err := readSettingsFields(path)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.DimWhenIdle || !saved.SmallCompanion {
		t.Errorf("saved settings = %+v, want both edits", saved)
	}
	var future map[string]bool
	if err := json.Unmarshal(fields["future"], &future); err != nil || !future["keep"] {
		t.Errorf("future = %s, %v, want the original field", fields["future"], err)
	}
}

func TestWriteCompanionState_ReplacesWithPrivateMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), stateFile)
	if err := os.WriteFile(path, []byte(`{"pid":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	stale := path + ".tmp"
	if err := os.WriteFile(stale, []byte("old temp"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeCompanionState(path, companionState{PID: 2}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(stale); err != nil || string(data) != "old temp" {
		t.Errorf("old temp = %q, %v, want original bytes", data, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("state mode = %o, want 600", info.Mode().Perm())
	}
	data, err := readFileShared(path)
	if err != nil {
		t.Fatal(err)
	}
	var state companionState
	if err := json.Unmarshal(data, &state); err != nil || state.PID != 2 {
		t.Errorf("state = %+v, %v, want pid 2", state, err)
	}
}

func TestWriteSettings_CleansTemporaryFileOnRenameFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "companion.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	err := writeSettings(path, settings{DimWhenIdle: true})
	if link, ok := errors.AsType[*os.LinkError](err); !ok || link.New != path {
		t.Errorf("write error = %v, want a rename error for %s", err, path)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].IsDir() || entries[0].Name() != filepath.Base(path) {
		t.Errorf("directory entries = %v, want just the existing settings directory", entries)
	}
}

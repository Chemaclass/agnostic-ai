package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const testSettingsReaderPath = "AGNOSTIC_AI_TEST_SETTINGS_READER_PATH"
const testSettingsReaderContents = `{"shortcut":"Ctrl+Alt+K"}`

func TestReadFileShared_OpensWindowsDevicePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "companion.json")
	if len(filepath.VolumeName(path)) != 2 {
		t.Skip("the device-path fixture needs a temp directory on a drive letter")
	}
	if err := os.WriteFile(path, []byte(testSettingsReaderContents), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := readFileShared(`\\.\` + path)
	if err != nil || string(data) != testSettingsReaderContents {
		t.Errorf("read settings through the device path = %q, %v", data, err)
	}
}

func TestSaveSettingsChange_ReplacesFileHeldBySharedReader(t *testing.T) {
	if path := os.Getenv(testSettingsReaderPath); path != "" {
		holdSettingsReader(t, path)
		return
	}
	path := filepath.Join(t.TempDir(), "companion.json")
	if err := os.WriteFile(path, []byte(testSettingsReaderContents), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, executable, "-test.run=^TestSaveSettingsChange_ReplacesFileHeldBySharedReader$")
	child.Env = append(os.Environ(), testSettingsReaderPath+"="+path)
	child.Stderr = os.Stderr
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = child.Wait()
		}
	}()
	var ready [1]byte
	if _, err := io.ReadFull(output, ready[:]); err != nil || ready[0] != 'R' {
		t.Fatalf("shared reader did not open settings: %q, %v", ready, err)
	}
	if err := saveSettingsChange(path, settings{}, func(saved *settings) { saved.Shortcut = "Ctrl+Alt+J" }); err != nil {
		t.Errorf("save with a shared reader: %v", err)
	}
	if saved, err := readSettings(path); err != nil || saved.Shortcut != "Ctrl+Alt+J" {
		t.Errorf("saved shortcut = %q, %v, want Ctrl+Alt+J", saved.Shortcut, err)
	}
	if err := input.Close(); err != nil {
		t.Error(err)
	}
	result, err := io.ReadAll(output)
	if err != nil {
		t.Error(err)
	}
	waitErr := child.Wait()
	waited = true
	if waitErr != nil {
		t.Errorf("shared reader: %v\n%s", waitErr, result)
	}
}

func holdSettingsReader(t *testing.T, path string) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	file := os.NewFile(uintptr(handle), path)
	defer func() { _ = file.Close() }()
	if _, err := io.WriteString(os.Stdout, "R"); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatal(err)
	}
	if raw, err := io.ReadAll(file); err != nil || string(raw) != testSettingsReaderContents {
		t.Errorf("open settings = %q, %v, want %q", raw, err, testSettingsReaderContents)
	}
}

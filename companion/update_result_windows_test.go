package main

import (
	"encoding/json"
	"io"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/companion/internal/atomicfile"
)

func TestUpdateAttempt_ReplacesCurrentMetadataWhileAReaderIsOpen(t *testing.T) {
	dir := t.TempDir()
	first := startResultAttempt(t, dir, "0.97.0", updateAppInstall, false)
	reader, err := atomicfile.OpenShared(filepath.Join(dir, updateAttemptFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	second := startResultAttempt(t, dir, "0.98.0", updateAppInstall, false)
	if got, _ := readUpdateAttempt(dir); got != second {
		t.Errorf("current attempt = %+v, want %+v", got, second)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	var held updateAttempt
	if err := json.Unmarshal(data, &held); err != nil || held != first {
		t.Errorf("held attempt = %+v, %v, want %+v", held, err, first)
	}
}

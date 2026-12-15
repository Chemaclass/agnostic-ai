package importer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGooseSettingsLayers_WarnsAndKeepsLowerLayers(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("GOOSE_PATH_ROOT", home)
	log, importOut := newImportTestOutput()
	if layers := newImporterForTest(importOut).gooseSettingsLayers(root); len(layers) != 0 {
		t.Errorf("missing settings yielded %d layers", len(layers))
	}

	local := filepath.Join(root, ".config", "goose", "settings.local.json")
	project := filepath.Join(root, ".config", "goose", "settings.json")
	user := filepath.Join(home, ".config", "goose", "settings.json")
	writeFile(t, local, `{/* Goose settings use strict JSON. */ "enabledPlugins": ["team"]}`)
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, user, `{"disabledPlugins":["team"]}`)

	layers := newImporterForTest(importOut).gooseSettingsLayers(root)
	if len(layers) != 1 || gooseEnabled(layers, "team") {
		t.Errorf("settings layers = %+v, want the user layer to disable the team plugin", layers)
	}
	want := "skipping unreadable Goose settings " + local + "\nskipping unreadable Goose settings " + project + "\n"
	if got := log.String(); got != want {
		t.Errorf("warning = %q, want %q", got, want)
	}
}

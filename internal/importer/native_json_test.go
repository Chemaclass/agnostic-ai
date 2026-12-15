package importer

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestReadNativeJSON_DistinguishesMissingFileFromNull(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	doc, found, err := readNativeJSON[map[string]any](path, false)
	if doc != nil || found || err != nil {
		t.Errorf("missing file: got (%#v, %t, %v), want (nil, false, nil)", doc, found, err)
	}

	testutil.WriteFile(t, path, "null")
	doc, found, err = readNativeJSON[map[string]any](path, false)
	if doc != nil || !found || err != nil {
		t.Errorf("JSON null: got (%#v, %t, %v), want (nil, true, nil)", doc, found, err)
	}
}

func TestReadNativeJSON_DecodesWithOptionalComments(t *testing.T) {
	const commented = `{
		// Native settings
		"model": "model//name", /* keep the string */
	}`
	tests := []struct {
		name        string
		body        string
		jsonc       bool
		wantInvalid bool
	}{
		{name: "strict JSON", body: `{"model":"model//name"}`},
		{name: "allows comments", body: commented, jsonc: true},
		{name: "rejects comments in strict mode", body: commented, wantInvalid: true},
		{name: "rejects malformed JSONC", body: `{/* comment */"model":}`, jsonc: true, wantInvalid: true},
		{name: "rejects empty file", wantInvalid: true},
	}
	type settings struct {
		Model string `json:"model"`
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			testutil.WriteFile(t, path, tt.body)
			doc, found, err := readNativeJSON[settings](path, tt.jsonc)
			if !found {
				t.Error("found = false for an existing file")
			}
			if tt.wantInvalid {
				syntaxErr, ok := errors.AsType[*json.SyntaxError](err)
				if !ok {
					t.Errorf("error = %v, want wrapped *json.SyntaxError", err)
				} else if want := "parse " + path + ": " + syntaxErr.Error(); err.Error() != want {
					t.Errorf("error = %q, want %q", err, want)
				}
				return
			}
			if doc.Model != "model//name" || err != nil {
				t.Errorf("got (%+v, %v), want model %q and no error", doc, err, "model//name")
			}
		})
	}
}

func TestReadNativeJSON_WrapsReadErrors(t *testing.T) {
	dir := t.TempDir()
	_, found, err := readNativeJSON[map[string]any](dir, false)
	if found {
		t.Error("directory read returned found = true")
	}
	pathErr, ok := errors.AsType[*fs.PathError](err)
	if !ok {
		t.Errorf("error = %v, want wrapped *fs.PathError", err)
	} else if want := "read " + dir + ": " + pathErr.Error(); err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

func TestReadNativeJSONBytes_PreservesSourceForCustomDecoders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	const source = "{\r\n  \"z\": 9007199254740993,\r\n  \"a\": null\r\n}\r\n"
	testutil.WriteFile(t, path, source)

	data, found, err := readNativeJSONBytes(path, false)
	if err != nil || !found || string(data) != source {
		t.Errorf("raw read = (%q, %t, %v), want original bytes", data, found, err)
	}
}

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

var opencodeProjectConfigFiles = []string{
	opencodeMCPFile,
	"opencode.jsonc",
	".opencode/opencode.json",
	".opencode/opencode.jsonc",
}

type opencodeImportConfig struct {
	doc   map[string]any
	paths map[string]string
	root  string
}

func (cfg opencodeImportConfig) source(key string) string {
	if path := cfg.paths[key]; path != "" {
		return path
	}
	return filepath.Join(cfg.root, opencodeMCPFile)
}

func (im importer) readOpencodeProjectConfig(root string) (opencodeImportConfig, error) {
	out := opencodeImportConfig{doc: map[string]any{}, paths: map[string]string{}, root: root}
	for _, rel := range opencodeProjectConfigFiles {
		path := filepath.Join(root, rel)
		if err := im.files.CheckInsideRepository(root, path); err != nil {
			return out, err
		}
		raw, found, err := im.readNativeJSONBytes(path, false)
		if err != nil {
			return out, err
		}
		if !found {
			continue
		}
		plain, _ := adapters.StripJSONC(raw)
		decoder := json.NewDecoder(bytes.NewReader(plain))
		decoder.UseNumber()
		var doc map[string]any
		if err := decoder.Decode(&doc); err != nil {
			return out, fmt.Errorf("parse %s: %w", path, err)
		}
		if !json.Valid(plain) {
			return out, fmt.Errorf("parse %s: unexpected data after configuration object", path)
		}
		if servers, ok := doc[opencodeMCPKey].(map[string]any); ok {
			skipped, err := im.skipAppliedPackMCPs(path, opencodeMCPKey, raw)
			if err != nil {
				return out, err
			}
			for name := range skipped {
				delete(servers, name)
			}
		}
		for key := range doc {
			out.paths[key] = path
		}
		mergeOpencodeConfig(out.doc, doc)
	}
	yamlNumbers(out.doc)
	return out, nil
}

func mergeOpencodeConfig(dst, src map[string]any) {
	for key, value := range src {
		if object, ok := value.(map[string]any); ok {
			if prior, ok := dst[key].(map[string]any); ok {
				mergeOpencodeConfig(prior, object)
				continue
			}
		}
		dst[key] = value
	}
}

package importer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/opencode"
)

var opencodeProjectConfigFiles = opencode.ProjectConfigFiles()

type opencodeImportConfig struct {
	doc   map[string]any
	paths map[string]string
	root  string
}

func (cfg opencodeImportConfig) source(key string) string {
	if path := cfg.paths[key]; path != "" {
		return path
	}
	return filepath.Join(cfg.root, OpencodeMCPFile)
}

func (im Importer) ReadOpencodeProjectConfig(root string) (opencodeImportConfig, error) {
	out := opencodeImportConfig{doc: map[string]any{}, paths: map[string]string{}, root: root}
	for _, rel := range opencodeProjectConfigFiles {
		path := filepath.Join(root, rel)
		if err := im.Files.CheckInsideRepository(root, path); err != nil {
			return out, err
		}
		raw, found, err := im.ReadNativeJSONBytes(path, false)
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
		if servers, ok := doc[OpencodeMCPKey].(map[string]any); ok {
			skipped, err := im.skipAppliedPackMCPs(path, OpencodeMCPKey, raw)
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

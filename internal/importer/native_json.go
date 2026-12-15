package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

func readNativeJSONWithImporter[T any](im Importer, path string, jsonc bool) (T, bool, error) {
	return readNativeJSONWithLabel[T](im, path, path, jsonc)
}

func readNativeJSONWithLabel[T any](im Importer, path, label string, jsonc bool) (T, bool, error) {
	data, found, err := im.readNativeJSONBytesWithLabel(path, label, jsonc)
	var doc T
	if err != nil || !found {
		return doc, found, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, true, fmt.Errorf("parse %s: %w", label, err)
	}
	return doc, true, nil
}

func (im Importer) ReadNativeJSONBytes(path string, jsonc bool) ([]byte, bool, error) {
	return im.readNativeJSONBytesWithLabel(path, path, jsonc)
}

func (im Importer) readNativeJSONBytesWithLabel(path, label string, jsonc bool) ([]byte, bool, error) {
	data, err := im.readRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", label, err)
	}
	if jsonc {
		data, _ = adapters.StripJSONC(data)
	}
	return data, true, nil
}

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

func readNativeJSON[T any](path string, jsonc bool) (T, bool, error) {
	data, found, err := readNativeJSONBytes(path, jsonc)
	var doc T
	if err != nil || !found {
		return doc, found, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, true, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc, true, nil
}

func readNativeJSONBytes(path string, jsonc bool) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	if jsonc {
		data, _ = adapters.StripJSONC(data)
	}
	return data, true, nil
}

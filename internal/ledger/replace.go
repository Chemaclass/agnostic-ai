package ledger

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

func ReplaceStateFileWithAccess(root string, state SyncStateFile, access projectfs.Access) error {
	p := StateFilePath(root)
	if err := access.CheckBookkeepingPath(root, p); err != nil {
		return err
	}
	if err := adapters.RefuseWriteOutsideCopyWithWriter(p, access.Writer); err != nil {
		return err
	}
	if err := access.Writer.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("%s: %w", filepath.Dir(p), err)
	}
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", p, err)
	}
	// A rename replaces the file whole, so a stop mid-write never leaves
	// a state that reads as nothing pending.
	if err := access.Writer.Replace(p, data, 0o644); err != nil {
		return fmt.Errorf("replace %w", err)
	}
	return nil
}

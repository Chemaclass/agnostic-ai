package config

import (
	"path/filepath"
	"reflect"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// outputsIntoPreviewCopy points each absolute output path of a config
// loaded in a preview copy that names a place in the project at the same
// place in the copy, so the preview writes where the real run writes.
func (c *Config) outputsIntoPreviewCopy(root string, access projectfs.Access) {
	if _, ok := access.PreviewPath(root); !ok {
		return
	}
	for name, o := range c.Outputs {
		for _, f := range reflect.ValueOf(&o).Elem().Fields() {
			if f.Kind() != reflect.String || !filepath.IsAbs(f.String()) {
				continue
			}
			if copied, ok := access.PreviewCopy(f.String()); ok {
				f.SetString(copied)
			}
		}
		c.Outputs[name] = o
	}
}

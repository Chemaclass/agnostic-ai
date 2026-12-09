package filetxn

import "os"

type Change struct {
	Path    string               `json:"path"`
	Action  string               `json:"action"`
	Diff    string               `json:"diff"`
	Before  Snapshot             `json:"-"`
	After   []byte               `json:"-"`
	Remove  bool                 `json:"-"`
	Mode    os.FileMode          `json:"-"`
	Prepare func(*os.File) error `json:"-"`
}

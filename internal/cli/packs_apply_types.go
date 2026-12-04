package cli

import (
	"encoding/json"
	"io/fs"
)

type packApplyMCP struct {
	target    string
	path      string
	container string
	name      string
	value     json.RawMessage
	table     []byte
}

type packApplySkill struct {
	target string
	path   string
	files  []packApplyAsset
}

type packApplyAsset struct {
	path string
	data []byte
	mode fs.FileMode
}

type packApplySkip struct {
	target string
	path   string
	name   string
	reason string
}

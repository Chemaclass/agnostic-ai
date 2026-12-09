package opencode

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
)

const handoffGrantGlob = "/**"

var handoffGrantFormat = emit.HandoffGrantFormat{
	UnsafeCharacters: "*?",
	SharedConfig:     true,
	NativeEntry:      handoffNativeEntry,
	HasEntry:         hasHandoffEntry,
	UserGrants:       userHandoffGrants,
	OwnsConfig:       ownsHandoffConfig,
}

func handoffNativeEntry(dir string) string {
	return fmt.Sprintf("%q: \"allow\"", dir+handoffGrantGlob)
}

func hasHandoffEntry(data []byte, dir string) bool {
	directories, err := readHandoffExternalDirectories(data)
	if err != nil {
		return false
	}
	_, present := directories[dir+handoffGrantGlob]
	return present
}

func userHandoffGrants(sess *emit.Session, path string, data []byte, except string) []string {
	directories, err := readHandoffExternalDirectories(data)
	if err != nil {
		return nil
	}
	claimed := sess.PriorClaimedEntries(path, []string{permissionKey, externalDirectoryKey})
	var dirs []string
	for pattern, action := range directories {
		dir, ok := strings.CutSuffix(pattern, handoffGrantGlob)
		if !ok || !strings.HasSuffix(dir, emit.HandoffStoreSuffix) || dir == except {
			continue
		}
		if string(action) == `"allow"` && slices.Contains(claimed, pattern) {
			continue
		}
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	return dirs
}

func ownsHandoffConfig(sess *emit.Session, path string, _ []byte) bool {
	claimed := sess.PriorClaimedEntries(path, []string{permissionKey, externalDirectoryKey})
	return slices.ContainsFunc(claimed, func(pattern string) bool {
		return strings.HasSuffix(pattern, emit.HandoffStoreSuffix+handoffGrantGlob)
	})
}

func readHandoffExternalDirectories(data []byte) (map[string]json.RawMessage, error) {
	data, _ = emit.StripJSONC(data)
	var doc struct {
		Permission struct {
			ExternalDirectory map[string]json.RawMessage `json:"external_directory"`
		} `json:"permission"`
	}
	err := json.Unmarshal(data, &doc)
	return doc.Permission.ExternalDirectory, err
}

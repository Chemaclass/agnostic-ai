package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var userPermissionListDocNames = map[string]string{
	"claude":    "Claude Code",
	"codebuddy": "CodeBuddy Code",
	"qwen":      "Qwen Code",
}

func TestGlobalConfigDocs_NameEveryToolWithUserPermissionLists(t *testing.T) {
	docs := filepath.Join("..", "..", "docs", "site", "content", "docs")
	markers := map[string][]string{
		"global-configuration.md":           {"Settings `permissions` rule lists"},
		"global-configuration-reference.md": {"home `permissions.allow`", "user permission lists"},
		"spec-format/settings.md":           {"user lists (written", "`permissions` lists"},
	}
	for file, ms := range markers {
		data, err := os.ReadFile(filepath.Join(docs, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, m := range ms {
			found := false
			for _, l := range strings.Split(string(data), "\n") {
				if strings.Contains(l, m) {
					lines = append(lines, l)
					found = true
				}
			}
			if !found {
				t.Errorf("%s has no line with %q", file, m)
			}
		}
		text := strings.Join(lines, "\n")
		for target, g := range userTargets {
			if !g.settings.permissionLists {
				continue
			}
			name, ok := userPermissionListDocNames[target]
			if !ok {
				t.Fatalf("name target %q in userPermissionListDocNames", target)
			}
			if !strings.Contains(text, name) {
				t.Errorf("%s does not name %s", file, name)
			}
		}
	}
}

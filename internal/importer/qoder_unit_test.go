package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRewriteQoderAgentTools(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "comma string becomes a list",
			in:   "---\nname: a\ntools: Read, Grep, Bash\n---\n\nbody\n",
			want: "---\nname: a\ntools: [Read, Grep, Bash]\n---\n\nbody\n",
		},
		{
			name: "single tool",
			in:   "---\nname: a\ntools: Read\n---\n\nbody\n",
			want: "---\nname: a\ntools: [Read]\n---\n\nbody\n",
		},
		{
			name: "already a flow list is untouched",
			in:   "---\nname: a\ntools: [Read, Grep]\n---\n\nbody\n",
			want: "---\nname: a\ntools: [Read, Grep]\n---\n\nbody\n",
		},
		{
			name: "already a block sequence is untouched",
			in:   "---\nname: a\ntools:\n  - Read\n  - Grep\n---\n\nbody\n",
			want: "---\nname: a\ntools:\n  - Read\n  - Grep\n---\n\nbody\n",
		},
		{
			name: "no tools key is untouched",
			in:   "---\nname: a\ndescription: d\n---\n\nbody\n",
			want: "---\nname: a\ndescription: d\n---\n\nbody\n",
		},
		{
			name: "no frontmatter at all is untouched",
			in:   "plain body, no frontmatter\n",
			want: "plain body, no frontmatter\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rewriteQoderAgentTools(c.in); got != c.want {
				t.Errorf("rewriteQoderAgentTools(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestImportQoder_MCPSettingsBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name      string
		native    string
		wantError bool
	}{
		{name: "missing file"},
		{name: "settings without servers", native: `{"customSetting":true}`},
		{name: "non-object server", native: `{"mcpServers":{"invalid":false}}`},
		{name: "invalid JSON", native: `{"mcpServers":`, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			nativePath := filepath.Join(dir, QoderSettingsFile)
			if tc.native != "" {
				writeFile(t, nativePath, tc.native)
			}
			count, err := importQoderMCP(dir, dir)
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), nativePath) {
					t.Fatalf("expected parse error naming settings file, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Errorf("imported %d MCPs, want 0", count)
			}
			if _, err := os.Stat(filepath.Join(dir, "invalid.yaml")); !os.IsNotExist(err) {
				t.Errorf("non-object server produced a spec: %v", err)
			}
		})
	}
}

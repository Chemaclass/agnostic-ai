package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func TestImportAuditNestedActivationThroughSync(t *testing.T) {
	for _, tc := range []struct {
		target, dir, fields string
	}{
		{"continue", ".continue/rules", "globs: ['backend/src/**', 'backend/tests/**']"},
		{"continue", ".continue/rules", "globs: ['backend/src/**']"},
		{"continue", ".continue/rules", "globs: ['src/**']"},
		{"continue", ".continue/rules", "globs: []"},
		{"continue", ".continue/rules", "globs: 'src/**'\nregex: '^import'"},
		{"cline", ".clinerules", "paths: []"},
		{"qoder", ".qoder/rules", "paths: ['src/**']\ntrigger: manual"},
	} {
		t.Run(tc.target+tc.fields, func(t *testing.T) {
			root := testutil.TempCwd(t)
			if err := os.MkdirAll(filepath.Join(root, "backend"), 0o755); err != nil {
				t.Fatal(err)
			}
			native := filepath.Join(root, tc.dir, "backend/frontend.md")
			writeFile(t, native, "---\n"+tc.fields+"\n---\nGuide.\n")
			importFn := cmdImportFromContinue
			switch tc.target {
			case "cline":
				importFn = cmdImportFromCline
			case "qoder":
				importFn = func(root string, src config.Sources) error {
					return importFromQoder(root, &config.Config{Sources: src})
				}
			}
			if err := importFn(root, rootSources()); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(native); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: ["+tc.target+"]\non-unsupported: error\nsources:\n  rules: rules\n")
			cmd := NewRootCmd("test")
			cmd.SetArgs([]string{"sync", "--all"})
			err := cmd.Execute()
			if err != nil {
				t.Fatal(err)
			}
			got, _ := textedit.SplitMdcFrontmatter([]byte(readFile(t, native)))
			want, _ := textedit.SplitMdcFrontmatter([]byte("---\n" + tc.fields + "\n---\n"))
			for key, value := range want {
				if !reflect.DeepEqual(got[key], value) {
					t.Errorf("%s = %#v, want %#v", key, got[key], value)
				}
			}
		})
	}
}

func TestImportAuditNativeFolderPlacementWithoutProjectDirectory(t *testing.T) {
	root := testutil.TempCwd(t)
	native := filepath.Join(root, ".continue/rules/backend/frontend.md")
	writeFile(t, native, "---\nglobs: ['src/**']\n---\nGuide.\n")
	if err := cmdImportFromContinue(root, rootSources()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(native); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [continue]\non-unsupported: error\nsources:\n  rules: rules\n")
	execCLI(t, "sync")
	got, _ := textedit.SplitMdcFrontmatter([]byte(readFile(t, native)))
	if !reflect.DeepEqual(got["globs"], []any{"src/**"}) {
		t.Errorf("native activation = %#v, want src/**", got["globs"])
	}
	execCLI(t, "sync", "--check")
}

func TestImportAuditNativeFolderPlacementSurvivesLocalExtension(t *testing.T) {
	root := testutil.TempCwd(t)
	native := filepath.Join(root, ".continue/rules/backend/frontend.md")
	writeFile(t, native, "---\nglobs: ['src/**']\n---\nGuide.\n")
	if err := cmdImportFromContinue(root, rootSources()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(native); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, ".agnostic-ai/local/rules/backend/frontend.md"), "---\nname: frontend\n---\nLocal guide.\n")
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [continue]\non-unsupported: error\nsources:\n  rules: rules\n")
	execCLI(t, "sync")
	got, body := textedit.SplitMdcFrontmatter([]byte(readFile(t, native)))
	if !reflect.DeepEqual(got["globs"], []any{"src/**"}) || !strings.Contains(body, "Local guide.") {
		t.Errorf("native placement or activation lost: %#v, %s", got, body)
	}
	execCLI(t, "sync", "--check")
}

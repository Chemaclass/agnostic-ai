package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrintImportNextSteps_OmitsDetectedTargetWithoutAnImporter(t *testing.T) {
	name, markers := unimportableDetectedTarget(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, markers[0]), 0o755); err != nil {
		t.Fatal(err)
	}
	buf, importOut := newImportTestOutput()
	newImporterForTest(importOut).PrintImportNextSteps(dir, "claude")
	if strings.Contains(buf.String(), "import "+name) {
		t.Errorf("hint suggests `import %s`, which has no importer:\n%s", name, buf.String())
	}
}

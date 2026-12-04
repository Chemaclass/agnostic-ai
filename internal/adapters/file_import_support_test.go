package adapters

import "testing"

type declaringFileImportAdapter struct{ Adapter }

func (declaringFileImportAdapter) Name() string              { return "file-import-test" }
func (declaringFileImportAdapter) SupportsFileImports() bool { return true }

func TestFileImportSupport_UsesRegisteredAdapterDeclaration(t *testing.T) {
	a := declaringFileImportAdapter{registry["claude"]}
	if SupportsFileImports(a.Name()) {
		t.Errorf("unregistered adapter %s reported file import support", a.Name())
	}
	registry[a.Name()] = a
	t.Cleanup(func() { delete(registry, a.Name()) })

	if !SupportsFileImports(a.Name()) {
		t.Errorf("registered adapter %s did not advertise file import support", a.Name())
	}
}

func TestFileImportSupportSnapshot(t *testing.T) {
	assertAdapterFlagSnapshot(t, "file_import_support.txt", SupportsFileImports)
}

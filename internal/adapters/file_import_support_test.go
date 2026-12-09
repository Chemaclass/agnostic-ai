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
	registerTestDeclarations(t, a)

	if !SupportsFileImports(a.Name()) {
		t.Errorf("registered adapter %s did not advertise file import support", a.Name())
	}
}

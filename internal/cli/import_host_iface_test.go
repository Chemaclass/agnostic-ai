package cli

import (
	"reflect"
	"testing"
)

func TestImportHost_HasAtMostTwelveMethods(t *testing.T) {
	if count := reflect.TypeFor[ImportHost]().NumMethod(); count > 12 {
		t.Errorf("import host has %d methods, want at most 12", count)
	}
}

func TestImportHost_MissingHostNamesTheMethod(t *testing.T) {
	defer func() {
		if got := recover(); got != "import host: LoadProject called without a host" {
			t.Errorf("LoadProject panic = %v, want the missing host error", got)
		}
	}()
	var im Importer
	_, _, _ = im.HostForImport().LoadProject(".", ImportProjectLoad{})
}

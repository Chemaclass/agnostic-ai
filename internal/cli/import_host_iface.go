package cli

import (
	"io"
	"io/fs"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type importProjectLoad struct {
	files          projectfs.Access
	load           func([]spec.Layer) (spec.Bundle, error)
	out            importRunOutput
	warnings       io.Writer
	previewSources bool
}

type importSpecs interface {
	LoadProject(root string, options importProjectLoad) (*config.Config, spec.Bundle, error)
	Layers(root string, cfg *config.Config, warnings io.Writer, withPreviewBuiltins bool) ([]spec.Layer, error)
	UserLayer(root string, warnings io.Writer) (spec.Layer, bool)
}

type importRenderer interface {
	PriorLedger() adapters.PriorLedger
	ToolClaims(files projectfs.Access, adapter adapters.Adapter, b spec.Bundle, cfg *config.Config) ([]adapters.CapturedFile, error)
	EntryPoints(files projectfs.Access, cfg *config.Config, b spec.Bundle, targets []string, body string) ([]importEntryPoint, error)
	ToolFiles(files projectfs.Access, adapter adapters.Adapter, b spec.Bundle, cfg *config.Config) ([]adapters.CapturedFile, error)
	KeepLocalOutOfCommitted(cfg *config.Config, b spec.Bundle, files projectfs.Access) spec.Bundle
}

type importGuard interface {
	HoldPriorState(root string, prev ledger.SyncStateFile) (release func())
	AppliedPacks(project string, modes map[string]fs.FileMode, out importRunOutput) (importAppliedPacksView, error)
	CheckLockPath(root string) error
}

type importHost interface {
	importSpecs
	importRenderer
	importGuard
	Preview() (importHost, func() error)
}

type importAppliedPacksView interface {
	SkipMCPs(path, container string, data []byte) (map[string]bool, error)
	SkipSkill(path string) (bool, error)
	Close()
}

type importEntryPoint struct {
	Path    string
	Content string
}

func importHostOrMissing(host importHost) importHost {
	if host == nil {
		return missingImportHost{}
	}
	return host
}

type missingImportHost struct{}

func (missingImportHost) LoadProject(string, importProjectLoad) (*config.Config, spec.Bundle, error) {
	panic("import host: LoadProject called without a host")
}

func (missingImportHost) Layers(string, *config.Config, io.Writer, bool) ([]spec.Layer, error) {
	panic("import host: Layers called without a host")
}

func (missingImportHost) UserLayer(string, io.Writer) (spec.Layer, bool) {
	panic("import host: UserLayer called without a host")
}

func (missingImportHost) EntryPoints(projectfs.Access, *config.Config, spec.Bundle, []string, string) ([]importEntryPoint, error) {
	panic("import host: EntryPoints called without a host")
}

func (missingImportHost) PriorLedger() adapters.PriorLedger {
	panic("import host: PriorLedger called without a host")
}

func (missingImportHost) ToolClaims(projectfs.Access, adapters.Adapter, spec.Bundle, *config.Config) ([]adapters.CapturedFile, error) {
	panic("import host: ToolClaims called without a host")
}

func (missingImportHost) ToolFiles(projectfs.Access, adapters.Adapter, spec.Bundle, *config.Config) ([]adapters.CapturedFile, error) {
	panic("import host: ToolFiles called without a host")
}

func (missingImportHost) KeepLocalOutOfCommitted(*config.Config, spec.Bundle, projectfs.Access) spec.Bundle {
	panic("import host: KeepLocalOutOfCommitted called without a host")
}

func (missingImportHost) HoldPriorState(string, ledger.SyncStateFile) func() {
	panic("import host: HoldPriorState called without a host")
}

func (missingImportHost) AppliedPacks(string, map[string]fs.FileMode, importRunOutput) (importAppliedPacksView, error) {
	panic("import host: AppliedPacks called without a host")
}

func (missingImportHost) CheckLockPath(string) error {
	panic("import host: CheckLockPath called without a host")
}

func (missingImportHost) Preview() (importHost, func() error) {
	panic("import host: Preview called without a host")
}

package cli

import (
	"io"
	"io/fs"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type cliImportHost struct {
	requirements requirementOptions
	builtins     *builtinLayerResolver
}

var _ importer.Host = (*cliImportHost)(nil)

// namesDataStream is projectfs.NamesDataStream, which tests replace to run
// the Windows refusal on any system.
var namesDataStream = projectfs.NamesDataStream

// cliImportFiles is the file access an import run starts from.
func cliImportFiles() projectfs.Access {
	return projectfs.Access{}.WithDataStream(namesDataStream)
}

func newCLIImporter(out importer.Output) importer.Importer {
	return newCLIImporterWithAccess(out, projectfs.Access{}, nil)
}

func newCLIImporterWithAccess(out importer.Output, files projectfs.Access, builtins *builtinLayerResolver) importer.Importer {
	return importer.Importer{Files: files.WithDataStream(namesDataStream), Run: &importer.ImportRun{Host: &cliImportHost{builtins: builtins}, Out: out}}
}

func importPreviewBuiltins(access importer.ImportPreviewAccess) *builtinLayerResolver {
	host, ok := access.Importer().HostForImport().(*cliImportHost)
	if !ok {
		return nil
	}
	return host.builtins
}

func (h *cliImportHost) LoadProject(root string, options importer.ImportProjectLoad) (*config.Config, spec.Bundle, error) {
	if options.PreviewSources && options.Files.Git == nil && h.builtins == nil {
		options.Load = nil
		options.Files = projectfs.Access{}
	}
	if options.Load == nil {
		options.Load = loadSpecLayers
	}
	return loadProjectWarningWithAccess(root, options.Load, options.Out.Err, h.requirements, options.Out, options.Files, h.builtins, options.Warnings)
}

func (h *cliImportHost) Layers(root string, cfg *config.Config, warnings io.Writer, withPreviewBuiltins bool) ([]spec.Layer, error) {
	var builtins *builtinLayerResolver
	if withPreviewBuiltins {
		builtins = h.builtins
	}
	return resolveLayersWithBuiltins(root, cfg, builtins, warnings)
}

func (*cliImportHost) UserLayer(root string, warnings io.Writer) (spec.Layer, bool) {
	return resolveProjectUserLayer(root, warnings)
}

func (*cliImportHost) EntryPoints(files projectfs.Access, cfg *config.Config, b spec.Bundle, targets []string, body string) ([]importer.EntryPoint, error) {
	sess := newProjectSessionWithAccess(files, adapters.DiscardNotes)
	rendered, err := renderEntryPointFilesWithSession(sess, cfg, b, targets, body, adapters.DiscardNotes)
	if err != nil {
		return nil, err
	}
	var entries []importer.EntryPoint
	for _, f := range rendered {
		entries = append(entries, importer.EntryPoint{Path: f.Path, Content: f.Content})
	}
	return entries, nil
}

func (*cliImportHost) PriorLedger() adapters.PriorLedger {
	return projectLedger{}
}

func (*cliImportHost) ToolClaims(files projectfs.Access, adapter adapters.Adapter, b spec.Bundle, cfg *config.Config) ([]adapters.CapturedFile, error) {
	sess := newProjectPredictingSession()
	sess.SetProjectFileAccess(files)
	sess.StartWritesOnlyCapture()
	// A dry merge starts empty, so it captures emitted claims without reopening the native file.
	err := emitAdapter(sess, adapter, b, cfg, true)
	return sess.StopCapture(), err
}

func (*cliImportHost) ToolFiles(files projectfs.Access, adapter adapters.Adapter, b spec.Bundle, cfg *config.Config) ([]adapters.CapturedFile, error) {
	sess := newProjectPredictingSession()
	sess.SetProjectFileAccess(files)
	return captureAdapterFiles(sess, adapter, b, cfg)
}

func (*cliImportHost) KeepLocalOutOfCommitted(cfg *config.Config, b spec.Bundle, files projectfs.Access) spec.Bundle {
	return keepLocalOutOfCommittedWithAccess(cfg, b, files)
}

func (*cliImportHost) HoldPriorState(root string, prev ledger.SyncStateFile) func() {
	return holdPriorState(root, prev)
}

func (*cliImportHost) AppliedPacks(project string, modes map[string]fs.FileMode, out importer.Output) (importer.AppliedPacks, error) {
	packs, err := openImportAppliedPacks(project, modes, out)
	if packs == nil || err != nil {
		return nil, err
	}
	return packs, nil
}

func (*cliImportHost) CheckLockPath(root string) error {
	return checkProjectLockPath(root)
}

func (h *cliImportHost) Preview() (importer.Host, func() error) {
	preview := &cliImportHost{requirements: h.requirements, builtins: newPreviewBuiltinLayerResolver()}
	return preview, preview.builtins.Close
}

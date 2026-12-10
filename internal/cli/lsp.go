package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/lsp"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func newLSPCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lsp",
		Short: "Start the agnostic-ai Language Server (LSP) on stdio.",
		Long: "Runs a Language Server Protocol server on stdin/stdout. " +
			"Configure your editor to launch `agnostic-ai lsp` as the language " +
			"server for agnostic-ai Markdown and YAML sources. " +
			"The server pushes lint diagnostics whenever a file is opened or saved.",
		Example: `  # Neovim (init.lua)
  vim.lsp.start({
    name = "agnostic-ai",
    cmd = { "agnostic-ai", "lsp" },
    root_dir = vim.fn.getcwd(),
    filetypes = { "markdown", "yaml" },
  })

  # VS Code: install the agnostic-ai extension.
  # Set agnostic-ai.binaryPath when the CLI is not on PATH.`,
		// Stray arguments are accepted and ignored: an editor client set
		// up with one must keep getting diagnostics.
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return newLSPServer(cmd.InOrStdin(), os.Stdout, cmd.Root().Version).Run()
		},
	}
	// Language clients append --stdio to pick the transport, as
	// vscode-languageclient does. The server speaks nothing else.
	cmd.Flags().Bool("stdio", false, "Use stdin and stdout, the only transport. Accepted for language clients that pass it.")
	_ = cmd.Flags().MarkHidden("stdio")
	return cmd
}

// newLSPServer returns the server the command runs. A root the client
// names is linted as it is. When the client names none, the root is the
// working directory, and the project is the nearest one at or above it.
func newLSPServer(in io.Reader, out io.Writer, version string) *lsp.Server {
	var srv *lsp.Server
	srv = lsp.New(in, out, func(root string) (map[string][]lsp.Diagnostic, error) {
		return lspLint(root, !srv.ClientNamedRoot())
	})
	srv.Version = version
	return srv
}

// lspLinter lints the project at root.
func lspLinter(root string) (map[string][]lsp.Diagnostic, error) {
	return lspLint(root, false)
}

// A load failure leaves the lint results incomplete, even with source diagnostics.
func lspLint(root string, searchAbove bool) (map[string][]lsp.Diagnostic, error) {
	// The editor session outlives one run, so each lint reads the current Git layout.
	gitquery.Reset()
	var err error
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve diagnostics project root: %w", err)
	}
	if searchAbove {
		root = lspProjectRoot(root)
	}
	cfg, err := config.Load(root)
	if err != nil {
		return lspLoadFailure(root, err)
	}
	layers, err := resolveLayers(root, cfg)
	if err != nil {
		return lspLoadFailure(root, err)
	}
	b, err := spec.LoadLayered(layers)
	if err != nil {
		return lspLoadFailure(root, err)
	}
	b.ResolveMCPCommandCandidates(root)
	b.ApplyModelTiers(cfg.Models)
	findings := collectLintFindings(cfg.Targets, projectKindSupport(cfg), b)
	findings = append(findings, lintCursorHookEvents(cfg, b.Hooks, cfg.Targets)...)
	findings = append(findings, lintModels(cfg.Models, filepath.Join(root, config.ConfigFileName), cfg.Targets, targetsSupportingKind, b)...)
	refusalTargets := cfg.Targets
	if len(cfg.Gitignore.Commit) > 0 && len(b.LocalEntries([]string{"settings"})) > 0 &&
		!slices.Contains(cfg.Gitignore.CommitKinds("claude"), "settings") {
		// Indirect ownership needs a render in the project directory.
		refusalTargets = slices.DeleteFunc(slices.Clone(refusalTargets), func(target string) bool { return target == "claude" })
	}
	findings = append(findings, lintTargetRefusals(cfg, refusalTargets, b, filepath.Join(root, config.ConfigFileName))...)
	findings = withoutBuiltinFindings(findings, b)

	out := map[string][]lsp.Diagnostic{}
	for _, f := range findings {
		abs, err := filepath.Abs(f.Path)
		if err != nil {
			abs = f.Path
		}
		out[abs] = append(out[abs], lintFindingToDiagnostic(f))
	}
	return out, nil
}

// lspProjectRoot returns root when it holds a project config, and else
// the project enclosingProject finds above it, so a server started in a
// folder inside a project still lints it. That search stops at the Git
// root and skips the user source root, so a nested checkout with no
// config never lints the repository around it. With no project above,
// root comes back and loading reports the missing config there.
func lspProjectRoot(root string) string {
	if _, _, err := config.ResolveConfigPath(root); err == nil {
		return root
	}
	if dir, ok := enclosingProject(root); ok {
		return dir
	}
	return root
}

func lintFindingToDiagnostic(f lintFinding) lsp.Diagnostic {
	sev := lsp.SeverityWarning
	if f.Severity == lintError {
		sev = lsp.SeverityError
	}
	msg := f.Message
	if !strings.Contains(msg, f.Code) {
		msg = fmt.Sprintf("[%s] %s", f.Code, msg)
	}
	// The range covers one whole line, so the editor always has
	// something to underline: the line the finding names, else the first.
	line := max(0, f.Line-1)
	return lsp.Diagnostic{
		Range:    lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line + 1}},
		Severity: sev,
		Code:     f.Code,
		Source:   "agnostic-ai",
		Message:  msg,
	}
}

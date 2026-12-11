package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/authority"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/overview"
)

func newViewCmd() *cobra.Command {
	return newViewCmdWithBrowser(openBrowser)
}

func newViewCmdWithBrowser(browser func(string) error) *cobra.Command {
	return newViewCmdWithBrowserAndProbe(browser, probeViewServer)
}

type viewServer struct {
	OK        bool   `json:"ok"`
	Root      string `json:"root"`
	UserLevel bool   `json:"global"`
	UI        bool   `json:"ui"`
	Version   string `json:"version,omitempty"`
	// ProjectRoot is set by a user-level server started in a project.
	ProjectRoot string `json:"projectRoot,omitempty"`
}

const (
	viewProbeTimeout     = 400 * time.Millisecond
	viewBusyProbeTimeout = 5 * time.Second
)

// probeViewServer treats absent, unhealthy, and unrelated services alike.
// The listen error remains the source of truth when the port is occupied.
func probeViewServer(addr string, timeout time.Duration) *viewServer {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get("http://" + addr + authority.HealthPath)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var server viewServer
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4096)).Decode(&server); err != nil || !server.OK || server.Root == "" {
		return nil
	}
	return &server
}

func newViewCmdWithBrowserAndProbe(browser func(string) error, probe func(string, time.Duration) *viewServer) *cobra.Command {
	return newViewCmdWithPorts(browser, probe, viewPortCandidates(), time.Now)
}

// viewPortScan bounds how far view looks past the default port for a
// running server or a free port.
const viewPortScan = 10

func viewPortCandidates() []string {
	host, port, _ := net.SplitHostPort(defaultServeAddr)
	first, _ := strconv.Atoi(port)
	candidates := make([]string, viewPortScan)
	for i := range candidates {
		candidates[i] = net.JoinHostPort(host, strconv.Itoa(first+i))
	}
	return candidates
}

// serveView blocks while the server runs; a listen error means the port
// was taken between the probe and the bind.
func serveView(cmd *cobra.Command, browser func(string) error, addr, root string, userLevel, unlock bool) error {
	serve := newServeCmdWithBrowser(browser)
	// serve runs as a command of its own, outside the root, so it takes
	// the root's version along for /api/health.
	serve.Version = cmd.Root().Version
	serve.SetContext(cmd.Context())
	serve.SetOut(cmd.OutOrStdout())
	serve.SetErr(cmd.ErrOrStderr())
	serve.SilenceErrors = true
	serve.SilenceUsage = true
	args := []string{"--open", "--addr", addr}
	if !unlock {
		// The companion reads the address, then asks the server for its own unlock file.
		args = append(args, "--no-unlock")
	}
	if userLevel {
		args = append(args, "--scope", specScopeUser)
	} else {
		args = append(args, "--dir", root)
	}
	serve.SetArgs(args)
	return serve.Execute()
}

func newViewCmdWithPorts(browser func(string) error, probe func(string, time.Duration) *viewServer, ports []string, now func() time.Time) *cobra.Command {
	var dir, addr string
	var asJSON, userLevel bool
	cmd := &cobra.Command{
		Use:     "view",
		Aliases: []string{"ui"},
		Short:   "Open your configuration in the local web interface (alias: ui).",
		Long: "Opens the bundled web interface for the project in the current directory " +
			"or a parent directory. Outside a project, reads the user-level configuration. " +
			"Use --json to print the overview/v1 document without starting a server. " +
			"When the default port serves another project or scope, opens on the next free " +
			"loopback port up to 127.0.0.1:4319 and prints it; a later run for the same " +
			"configuration reuses that server. The interface reloads configuration on every " +
			"request. Stops on Ctrl-C. To serve without opening a browser, run " +
			"`agnostic-ai serve`.",
		Example: `  # Open the project, or user configuration outside a project
  agnostic-ai view

  # Print the overview document of another project
  agnostic-ai view --dir ../service --json

  # Open the user-level configuration
  agnostic-ai view --scope user`,
		Args: cobra.NoArgs,
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if userLevel && cmd.Flags().Changed("dir") {
				return errs.Coded(errs.CodeFlagConflict, "--scope user and --dir cannot be combined")
			}
			if err := checkProjectDirFlag(cmd, dir); err != nil {
				return err
			}
			return validateServeAddr(addr)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			open := browser
			companion := userLevel && os.Getenv("AGNOSTIC_AI_COMPANION_VIEW") == "1"
			if companion {
				// Commands launched later from the dashboard open their own browser normally.
				_ = os.Unsetenv("AGNOSTIC_AI_COMPANION_VIEW")
				out := cmd.OutOrStdout()
				cmd.SetOut(io.Discard)
				open = func(url string) error {
					_, err := fmt.Fprintln(out, url)
					return err
				}
			}
			// --scope project is also the default value, so only a typed
			// one rules out the user-level fallback.
			wantProject := !userLevel && cmd.Flags().Changed(scopeFlagName)
			root, useUser, err := findViewSource(dir, userLevel, cmd.Flags().Changed("dir"), wantProject)
			if err != nil {
				return err
			}
			// The project is read from inside it, so a missing config is
			// reported "in ."; with --dir that is not the folder the user
			// named.
			named := func(err error) error {
				if !cmd.Flags().Changed("dir") {
					return err
				}
				return missingConfigInViewDir(err, dir, root)
			}
			if asJSON {
				in, err := loadOverviewInputs(root, useUser, requirementsFor(cmd), outputFor(cmd))
				if err != nil {
					return named(err)
				}
				return writeIndentedJSON(cmd, overview.Build(in))
			}
			src, err := openAuthoritySourceWithRequirements(root, useUser, requirementsFor(cmd), outputFor(cmd))
			if err != nil {
				return err
			}
			_, _, err = src.load()
			src.close()
			if err != nil {
				return named(err)
			}
			wantRoot := root
			if useUser {
				wantRoot, err = userSourceRoot(os.Getenv)
				if err != nil {
					return err
				}
			}
			candidates := ports
			explicit := cmd.Flags().Changed("addr")
			if explicit {
				candidates = []string{addr}
			}
			mismatch := func(addr string, running *viewServer) error {
				if !sameProjectRoot(running.Root, wantRoot) || running.UserLevel != useUser {
					return fmt.Errorf("%s serves %s (global: %t); use --addr for another project or scope", addr, running.Root, running.UserLevel)
				}
				if companion && running.Version != cmd.Root().Version {
					return fmt.Errorf("%s serves agnostic-ai %s; use --addr for version %s", addr, running.Version, cmd.Root().Version)
				}
				if !running.UI {
					return fmt.Errorf("%s serves %s without the web interface; stop that server or use --addr", addr, running.Root)
				}
				return nil
			}
			reuse := func(addr string) error {
				url := "http://" + addr + "/"
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Using agnostic-ai at %s\n", url)
				target := url
				// The running server writes a new unlock file; an older one opens the page locked.
				if useUser && !companion {
					if file, err := offerSession(cmd.Context(), addr); err == nil {
						target = file
					}
				}
				if err := open(target); err != nil {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "! could not open a browser: %v\n", err)
				}
				return nil
			}
			return reuseOrStartViewServer(candidates, explicit, probe, now, mismatch, reuse, func(candidate string) error {
				return serveView(cmd, open, candidate, root, useUser, !companion)
			})
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Project directory to read.")
	cmd.Flags().StringVar(&addr, "addr", defaultServeAddr, "Loopback address to listen on; when set, view never moves to another port.")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the overview as JSON without opening the web interface.")
	addScopeFlag(cmd, &userLevel, "Read the user-level configuration in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai).")
	return cmd
}

func reuseOrStartViewServer(candidates []string, explicit bool, probe func(string, time.Duration) *viewServer, now func() time.Time, mismatch func(string, *viewServer) error, reuse, start func(string) error) error {
	var free []string
	for _, candidate := range candidates {
		running := probe(candidate, viewProbeTimeout)
		if running == nil {
			free = append(free, candidate)
			continue
		}
		err := mismatch(candidate, running)
		if err == nil {
			return reuse(candidate)
		}
		if explicit {
			return err
		}
	}
	// A failed bind means something listens, possibly a server still
	// starting. Rechecks spend one shared budget by the time they
	// take; once it runs out each still gets the short timeout.
	budget := viewBusyProbeTimeout
	var bindErr error
	for _, candidate := range free {
		err := start(candidate)
		var listenErr *net.OpError
		if !errors.As(err, &listenErr) || listenErr.Op != "listen" {
			return err
		}
		bindErr = err
		started := now()
		running := probe(candidate, max(budget, viewProbeTimeout))
		budget -= now().Sub(started)
		if running != nil {
			taken := mismatch(candidate, running)
			if taken == nil {
				return reuse(candidate)
			}
			if explicit {
				return taken
			}
		}
		if explicit {
			return err
		}
	}
	first, last := candidates[0], candidates[len(candidates)-1]
	if bindErr != nil {
		return fmt.Errorf("no port from %s to %s could be opened; use --addr to choose one: %w", first, last, bindErr)
	}
	return fmt.Errorf("every port from %s to %s serves another configuration; use --addr to choose one", first, last)
}

func sameProjectRoot(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return canonicalDir(a) == canonicalDir(b)
	}
	return os.SameFile(infoA, infoB)
}

// resolveViewSource picks the project at or above dir, or the
// user-level configuration when there is none.
func resolveViewSource(dir string, userLevel, explicitDir bool) (string, bool, error) {
	return findViewSource(dir, userLevel, explicitDir, false)
}

// findViewSource is resolveViewSource for a caller that may refuse the
// user-level fallback: with wantProject, no project above dir is the
// missing config it is.
func findViewSource(dir string, userLevel, explicitDir, wantProject bool) (string, bool, error) {
	if userLevel {
		return "", true, nil
	}
	// An empty --dir, as from an unset variable, resolves to the working
	// directory, as it does for serve.
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", false, fmt.Errorf("resolve project directory %s: %w", dir, err)
	}
	info, err := os.Stat(root)
	if explicitDir {
		if err := dirFlagError(dir, info, err); err != nil {
			return "", false, err
		}
	}
	if err != nil {
		return "", false, fmt.Errorf("project directory %s: %w", root, err)
	}
	if !info.IsDir() {
		return "", false, fmt.Errorf("project directory %s is not a directory", root)
	}
	if explicitDir {
		return root, false, nil
	}
	project, user, err := viewSourceAbove(root)
	switch {
	case err != nil:
		return "", false, err
	case project != "":
		return project, false, nil
	case !wantProject:
		return "", true, nil
	case user != "":
		// The folder may hold a config file, so the error says whose it
		// is and not that none exists.
		return "", false, &fixedError{
			err: errs.Coded(errs.CodeConfigMissing, "read config: %s is in the user configuration at %s, not in a project", dir, user),
			fix: "Run `agnostic-ai view --scope user` for the user configuration, or pass --dir with a project folder.",
		}
	}
	return "", false, errs.Coded(errs.CodeConfigMissing, "read config: %w", &config.MissingError{Root: dir})
}

// viewSourceAbove walks up from root, itself included, and returns the
// first folder that decides what view reads: a project, or a root of
// the user configuration, which is its source folder or the local layer
// below it. Both are empty when the walk meets neither.
func viewSourceAbove(root string) (project, user string, err error) {
	root = canonicalDir(root)
	var userRoots []os.FileInfo
	if source, err := userSourceRoot(os.Getenv); err == nil {
		for _, path := range userConfigPaths(source) {
			if info, err := os.Stat(filepath.Dir(path)); err == nil {
				userRoots = append(userRoots, info)
			}
		}
	}
	for candidate := root; ; candidate = filepath.Dir(candidate) {
		for _, userRoot := range userRoots {
			if info, err := os.Stat(candidate); err == nil && os.SameFile(info, userRoot) {
				return "", candidate, nil
			}
		}
		for _, name := range []string{config.ConfigFileName, config.LegacyConfigFileName, config.LocalOverrideFileName} {
			path := filepath.Join(candidate, name)
			if _, err := os.Lstat(path); err == nil {
				return candidate, "", nil
			} else if !os.IsNotExist(err) {
				return "", "", fmt.Errorf("inspect %s: %w", path, err)
			}
		}
		if filepath.Dir(candidate) == candidate {
			return "", "", nil
		}
	}
}

// missingConfigInViewDir rewrites the missing config error of the
// project at root, read from inside it, to name dir as the user passed
// it to --dir. The next step follows what view itself would read from
// that folder: the project above it, or the user configuration, and not
// init, which would start a second project inside either. Any other
// error is returned as is.
func missingConfigInViewDir(err error, dir, root string) error {
	var missing *config.MissingError
	if errs.CodeOf(err) != errs.CodeConfigMissing || !errors.As(err, &missing) || filepath.Clean(missing.Root) != "." {
		return err
	}
	named := errs.Coded(errs.CodeConfigMissing, "read config: %w", &config.MissingError{Root: dir})
	project, user, werr := viewSourceAbove(root)
	switch {
	case werr != nil:
		return named
	case user != "":
		return &fixedError{err: named, fix: fmt.Sprintf("%s is in the user configuration at %s; run `agnostic-ai view --scope user`.", dir, user)}
	case project == "" || project == canonicalDir(root):
		return named
	}
	// A folder that holds only the local override would fail the same way.
	if _, _, cerr := config.ResolveConfigPath(project); cerr != nil {
		return named
	}
	return &fixedError{err: named, fix: fmt.Sprintf("%s is inside the agnostic-ai project at %s; pass --dir %s.", dir, project, project)}
}

func loadOverviewInputs(dir string, userLevel bool, options requirementOptions, outputs ...runOutput) (overview.Inputs, error) {
	if userLevel {
		return userOverviewInputsWithRequirements(true, options, outputs...)
	}
	src, err := openAuthoritySource(dir, false)
	if err != nil {
		return overview.Inputs{}, err
	}
	defer src.close()
	return overviewInputsWithRequirements(".", true, options, outputs...)
}

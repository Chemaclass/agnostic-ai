package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/authority"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	webui "github.com/chemaclass/agnostic-ai/ui"
)

// defaultServeAddr keeps the server on the loopback interface.
const defaultServeAddr = "127.0.0.1:4310"

func newServeCmd() *cobra.Command {
	return newServeCmdWithBrowser(openBrowser)
}

func newServeCmdWithBrowser(browser func(string) error) *cobra.Command {
	var (
		addr, dir, uiDir, switchBack            string
		open, userLevel, noInstalled, apiOnly   bool
		stopWithStdin, cloudSessions, noUnlock  bool
		requireCompanionSecret, openCodeCatalog bool
		allowedOrigins                          []string
	)
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the local web interface and its JSON API.",
		Long: "Serves the bundled web interface and its API under /api. Use --ui for a " +
			"development client or --api-only to serve just the API. Specs load on every request. " +
			"Project built-in changes preview and apply source and generated files, with undo " +
			"for the last change in this server session. User-level built-ins and settings edits save source choices " +
			"without syncing generated files. Does not look for a server that already runs: use " +
			"agnostic-ai view to open the interface or reuse a running server. Stops on Ctrl-C.",
		Example: `  # Open the bundled interface
  agnostic-ai serve --open

  # API only, on the default port
  agnostic-ai serve --api-only

  # Override the bundled interface during development
  agnostic-ai serve --ui ui/dist --open

  # The user-level configuration
  agnostic-ai serve --scope user

  # Also list Claude Code cloud sessions and Codex cloud threads
  agnostic-ai serve --scope user --cloud-sessions`,
		Args: cobra.NoArgs,
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if apiOnly && (cmd.Flags().Changed("ui") || open) {
				return errs.Coded(errs.CodeFlagConflict, "--api-only cannot be combined with --ui or --open")
			}
			if err := validateServeAddr(addr); err != nil {
				return err
			}
			if err := validateSwitchBack(switchBack); err != nil {
				return err
			}
			if err := normalizeAllowedOrigins(allowedOrigins); err != nil {
				return err
			}
			if userLevel && cmd.Flags().Changed("dir") {
				return errs.Coded(errs.CodeFlagConflict, "--scope user and --dir cannot be combined")
			}
			// A project server lists the conversations started in the
			// project, and a cloud session names no folder.
			if cloudSessions && !userLevel {
				return errs.Coded(errs.CodeFlagConflict, "--cloud-sessions needs --scope user: cloud sessions belong to no project folder")
			}
			if err := checkProjectDirFlag(cmd, dir); err != nil {
				return err
			}
			var err error
			uiDir, err = resolveServeUIDir(uiDir)
			return err
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			companion := takeCompanionSecret()
			// Only a companion older than this agnostic-ai starts a server
			// this way without a secret; its sends would all be refused.
			if apiOnly && stopWithStdin && cloudSessions && companion == "" && !requireCompanionSecret {
				return errors.New("This companion is older than agnostic-ai. Run: agnostic-ai companion install") //nolint:staticcheck // shown to the user as a full sentence
			}
			if requireCompanionSecret && companion == "" {
				return fmt.Errorf("--require-companion-secret needs a secret of at least %d characters in %s", minCompanionSecret, companionSecretEnv)
			}
			stuckShellAfter := servedShellThreshold(cmd.ErrOrStderr())
			launch, _ := os.Getwd()
			src, err := openAuthoritySource(dir, userLevel, outputFor(cmd))
			if err != nil {
				return err
			}
			defer src.close()
			// A folder with no project answers every view with this error,
			// so say it before listening. This only looks for the file:
			// reading it is left to each request, so a config error still
			// starts and the page reports it. So does a config name that
			// exists but does not resolve, such as a dangling link, which
			// init cannot repair.
			if !userLevel {
				if _, _, err := config.ResolveConfigPath(src.root); errs.CodeOf(err) == errs.CodeConfigMissing && noConfigEntry(src.root) {
					return missingServeConfig(err, launch)
				}
			}
			peer := switchPeerFor(".", userLevel)
			opts := authority.HandlerOptions{Root: src.root, UIDir: uiDir, ConfigFiles: src.configFiles, UserLevel: userLevel, Version: cmd.Root().Version, AllowedOrigins: allowedOrigins}
			if userLevel && peer != nil {
				opts.ProjectRoot = peer.root
			}
			opts.Requires = servedRequiresOf(src.root, userLevel)
			if !apiOnly && uiDir == "" {
				opts.UIFiles = webui.Files()
			}
			if !userLevel && !noInstalled {
				opts.Installed = func(target string, cfg *config.Config, b spec.Bundle) (authority.InstalledState, error) {
					return installedState(target, cfg, b, src.root)
				}
			}
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				if !cmd.HasParent() {
					// view runs serve outside the root command, matches on
					// this text and words its own port errors.
					return fmt.Errorf("listen on %s: %w", addr, err)
				}
				view := "agnostic-ai view"
				if userLevel {
					view += " --scope " + specScopeUser
				} else if cmd.Flags().Changed("dir") {
					view += " --dir " + shellQuote(dir)
				}
				return serveListenError(addr, err, src, view)
			}
			url := "http://" + ln.Addr().String() + "/"
			out := cmd.OutOrStdout()
			_, _ = fmt.Fprintf(out, "Serving agnostic-ai at %s\n", url)
			// --quiet keeps the address: a caller that asked for port 0 reads it.
			if outputFor(cmd).verbosity >= levelDefault {
				_, _ = fmt.Fprintf(out, "API: %sapi/views/authority (schema at %sapi/views/authority/schema)\n", url, url)
				if apiOnly {
					_, _ = fmt.Fprintln(out, "API-only mode; no web interface is served.")
				}
				_, _ = fmt.Fprintln(out, "Press Ctrl-C to stop.")
			}
			// A user-level page gets the key that lets it loosen approvals
			// through a file only this account can read. A later view run
			// asks for one, so a server that opened none still has a key.
			var session *webSession
			if userLevel && !apiOnly && unlockFilesPrivate {
				if session, err = newWebSession(ln.Addr().String()); err != nil {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "! the page opens locked: %v\n", err)
				}
				defer session.close()
			}
			if open {
				target := url
				if session != nil && !noUnlock {
					if file, err := session.offer(); err == nil {
						target = file
					} else {
						_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "! the page opens locked: %v\n", err)
					}
				}
				if err := browser(target); err != nil {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "! could not open a browser: %v\n", err)
				}
			}
			if peer != nil {
				peer.back = ln.Addr().String()
			}
			switches := newSwitchHandler(peer, viewPortCandidates(), probeViewServer, peerStarter)
			switches.back = switchBack
			defer switches.close()
			ctx := cmd.Context()
			if stopWithStdin {
				ctx = endedWith(ctx, cmd.InOrStdin())
			}
			if stopWithStdin && userLevel && companion != "" {
				// Only a companion starts a user-level server this way, and
				// only one that passed its secret can answer a held request.
				if source, err := userSourceRoot(); err == nil {
					live, stopLive := context.WithCancel(ctx)
					wait := keepCompanionLive(live, source)
					defer wait()
					defer stopLive()
				}
			}
			if ctx == nil {
				ctx = context.Background()
			}
			ctx, stop := signal.NotifyContext(ctx, serveSignals(signal.Ignored)...)
			defer stop()
			var catalog *openCodeCatalogCache
			if openCodeCatalog {
				catalog = newOpenCodeCatalogCache(ctx)
			}
			return serveUntilStopped(ctx, ln, newServeMux(src.load, opts, serveMuxOptions{output: outputFor(cmd), compareInstalled: !noInstalled, switches: switches, cloudSessions: cloudSessions, openCodeCatalog: catalog, stuckShellAfter: stuckShellAfter, companion: companion, session: session}))
		},
	}
	cmd.Flags().StringSliceVar(&allowedOrigins, "allow-origin", nil, "Additional exact browser origin allowed to call the API.")
	cmd.Flags().StringVar(&addr, "addr", defaultServeAddr, "Address to listen on.")
	cmd.Flags().StringVar(&dir, "dir", ".", "Project directory to read.")
	cmd.Flags().StringVar(&uiDir, "ui", "", "Override the bundled web interface with this directory.")
	cmd.Flags().BoolVar(&apiOnly, "api-only", false, "Serve the JSON API without the web interface.")
	cmd.Flags().BoolVar(&open, "open", false, "Open the served URL in a browser.")
	addScopeFlag(cmd, &userLevel, "Serve the user-level configuration sync --scope user uses, in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai).")
	cmd.Flags().BoolVar(&noInstalled, "no-installed", false, "Skip comparing the generated files with disk.")
	cmd.Flags().StringVar(&switchBack, "switch-back", "", "Loopback address of the server that started this one; its way back tries it first.")
	_ = cmd.Flags().MarkHidden("switch-back")
	cmd.Flags().BoolVar(&stopWithStdin, "stop-with-stdin", false, "Stop when standard input closes: a program that started this server ends it by closing the pipe, or by ending itself.")
	_ = cmd.Flags().MarkHidden("stop-with-stdin")
	cmd.Flags().BoolVar(&noUnlock, "no-unlock", false, "With --open, open the plain address, without the unlock file that lets the page loosen approvals.")
	_ = cmd.Flags().MarkHidden("no-unlock")
	// The companion always passes this, so an older agnostic-ai that would
	// ignore the secret and leave its routes open rejects the flag instead.
	cmd.Flags().BoolVar(&requireCompanionSecret, "require-companion-secret", false, "Refuse to start without the companion's secret in the environment.")
	_ = cmd.Flags().MarkHidden("require-companion-secret")
	cmd.Flags().BoolVar(&openCodeCatalog, "opencode-catalog", false, "List saved OpenCode sessions in Conversations using the installed OpenCode ACP agent.")
	cmd.Flags().BoolVar(&cloudSessions, "cloud-sessions", false, "Also list Claude Code cloud sessions and Codex cloud threads: reads each tool's own sign-in on this machine and asks its cloud at most once a minute. Needs --scope user.")
	return cmd
}

// validateSwitchBack checks the address of the server that started this
// one. Empty means no server did.
func validateSwitchBack(addr string) error {
	if addr == "" {
		return nil
	}
	if err := validateAddrFlag("--switch-back", addr); err != nil {
		return err
	}
	if _, port, _ := net.SplitHostPort(addr); strings.TrimLeft(port, "0") == "" {
		return errs.Coded(errs.CodeFlagConflict, "--switch-back %s needs a port other than 0", addr)
	}
	return nil
}

// normalizeAllowedOrigins rewrites each --allow-origin value in place to
// the form the API compares a request's origin with.
func normalizeAllowedOrigins(origins []string) error {
	for i, origin := range origins {
		parsed, err := authority.ParseOrigin(origin)
		if err != nil {
			return errs.Coded(errs.CodeFlagConflict, "--allow-origin: %w", err)
		}
		origins[i] = parsed
	}
	return nil
}

// resolveServeUIDir returns the absolute path of the --ui directory, or
// "" when the flag is unset.
func resolveServeUIDir(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve --ui %s: %w", dir, err)
	}
	info, err := os.Stat(abs)
	msg := "--ui " + dir + " is not a directory"
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return "", flagPathError(err, msg)
	case err != nil:
		return "", fmt.Errorf("--ui %s: %w", dir, err)
	case !info.IsDir():
		return "", flagPathError(syscall.ENOTDIR, msg)
	}
	return abs, nil
}

// serveMuxOptions are the parts of a served configuration that only
// serve itself turns on.
type serveMuxOptions struct {
	output runOutput
	// compareInstalled compares the generated files with disk in the
	// overview.
	compareInstalled bool
	// switches mounts the switch to the other configuration.
	switches *switchHandler
	// cloudSessions also lists Claude Code cloud sessions and Codex cloud
	// threads. Without it nothing reads the sign-in or leaves this machine.
	cloudSessions   bool
	openCodeCatalog *openCodeCatalogCache
	stuckShellAfter *time.Duration
	// companion is the secret of the companion that started the server.
	companion companionSecret
	// session is the web session key of a page this server opened.
	session *webSession
}

// newServeMux routes the API and the client. More specific patterns win
// over "/", so a view mounted here bypasses the authority handler.
//
// The overview runs the read-only checks (lint, drift, doctor) in the
// working directory, which serve has changed into for the project. For
// --scope user it runs the user lint and compares the files sync --scope user
// would write with disk, from any directory.
func newServeMux(load authority.Loader, opts authority.HandlerOptions, muxOpts serveMuxOptions) http.Handler {
	switches := muxOpts.switches
	mux := http.NewServeMux()
	conversationsHandler := newConversationsHandler(opts.Root, opts.UserLevel)
	conversationsHandler.openCode = muxOpts.openCodeCatalog
	conversationsHandler.stuckShellAfter = muxOpts.stuckShellAfter
	conversationsHandler.companion = muxOpts.companion
	opts.ScanningSince = conversationsHandler.scanner.ScanningSince
	mux.Handle("/", authority.NewHandler(load, opts))
	views := newOverviewHandler(".", muxOpts.compareInstalled, muxOpts.output.orDefault())
	if opts.UserLevel {
		views = newUserOverviewHandler(muxOpts.compareInstalled, muxOpts.output.orDefault())
	}
	mux.Handle(overview.OverviewPath, views)
	editRoot := "."
	if opts.UserLevel {
		editRoot = opts.Root
	}
	edits := newEditHandler(editRoot, opts.UserLevel)
	edits.output = muxOpts.output
	mux.Handle(editBuiltinPath, edits)
	mux.Handle(editTargetsPath, edits)
	mux.Handle(editValuePath, edits)
	mux.Handle(editFieldPath, edits)
	mux.Handle(editPermissionsPath, edits)
	mux.Handle(editProtectedPath, edits)
	mux.Handle(editMCPPath, edits)
	mux.Handle(editHookPath, edits)
	changes := newBuiltinChangeHandler(opts.Root, opts.UserLevel)
	mux.Handle(builtinStatusPath, changes)
	mux.Handle(builtinStatusPath+"/", changes)
	mux.Handle(contextViewPath, newContextHandler(".", opts.UserLevel, muxOpts.output.orDefault()))
	if muxOpts.cloudSessions {
		conversationsHandler.scanner.Cloud = conversations.NewClaudeCloud()
		conversationsHandler.scanner.CodexCloud = conversations.NewCodexCloud()
	}
	for _, path := range conversationPaths {
		mux.Handle(path, conversationsHandler)
	}
	approvalsRoutes := approvalsHandler{reader: conversationsHandler.approvals, secret: muxOpts.companion}
	mux.Handle(approvalsViewPath, approvalsRoutes)
	mux.Handle(approvalsAskPath, approvalsRoutes)
	mux.Handle(approvalsDecidePath, approvalsRoutes)
	settings := newSettingsHandler(opts.UserLevel, conversationsHandler.approvals, func() string { return conversationsHandler.scanner.MarksPath }, muxOpts.companion, opts.Version)
	settings.session = muxOpts.session
	conversationsHandler.proven, conversationsHandler.canProve = settings.proven, settings.canProve
	edits.proven = settings.proven
	sessions := sessionHandler{session: muxOpts.session}
	mux.Handle(sessionUnlockPath, sessions)
	mux.Handle(sessionOfferPath, sessions)
	mux.Handle(settingsViewPath, settings)
	mux.Handle(settingsWritePath, settings)
	mux.Handle(settingsSyncPath, settings)
	mux.Handle(sourceViewPath, newSourceHandler(opts.UserLevel, muxOpts.output.orDefault()))
	var peer *switchPeer
	if switches != nil {
		peer = switches.peer
	}
	mux.Handle(editSpecMovePath, newSpecMoveHandler(editRoot, opts.UserLevel, peer, muxOpts.output.orDefault()))
	if switches != nil {
		mux.Handle(switchPath, switches)
		if switches.peer != nil && switches.peer.userLevel {
			mux.Handle(userCreatePath, newUserCreateHandler(switches.peer.root))
		}
	}
	guarded := authority.CORS(bufferAPIBody(serializeAPI(mux)), opts.AllowedOrigins...)
	if muxOpts.session == nil {
		return guarded
	}
	return unlockHop(guarded)
}

// serializeAPI runs one API request at a time. Rendering adapters in
// capture mode swaps package-level warning state, so two views rendering
// at once would interleave it. Health and the switch render nothing, and
// the switch may wait seconds for a server to start.
func serializeAPI(next http.Handler) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Conversations read only the coding tools' own stores and lock
		// their own scanner, so a slow scan does not hold up the overview.
		// An answer to a held request renders nothing either, and must not
		// wait behind a sync started from the settings.
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != authority.HealthPath && r.URL.Path != switchPath &&
			r.URL.Path != approvalsDecidePath && !slices.Contains(conversationPaths, r.URL.Path) {
			mu.Lock()
			defer mu.Unlock()
		}
		next.ServeHTTP(w, r)
	})
}

// endedWith returns a context that also ends when in reaches its end:
// the program at the other side of the pipe closed it or is gone.
func endedWith(ctx context.Context, in io.Reader) context.Context {
	ctx, end := context.WithCancel(ctx)
	go func() {
		_, _ = io.Copy(io.Discard, in)
		end()
	}()
	return ctx
}

// serveSignals stops serve on hangup too, unless the hangup was ignored
// at start, as under nohup: naming it would handle it again.
func serveSignals(ignored func(os.Signal) bool) []os.Signal {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	return signals
}

func serveUntilStopped(ctx context.Context, ln net.Listener, handler http.Handler) error {
	srv := newServeServer(handler)
	srv.RegisterOnShutdown(trackFreshConns(srv).close)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		return fmt.Errorf("stop the server: %w", err)
	}
	return nil
}

func newServeServer(handler http.Handler) *http.Server {
	return &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
}

// openBrowser opens url with the platform's default handler.
func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

// noConfigEntry reports whether root has neither config name, as a file
// or as a link to anything.
func noConfigEntry(root string) bool {
	for _, name := range []string{config.ConfigFileName, config.LegacyConfigFileName} {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	return true
}

// missingServeConfig names the folder --dir entered and the next step
// for it. The error is worded after serve returns to the launch folder,
// where "." and the usual fix would describe the wrong place.
func missingServeConfig(err error, launch string) error {
	dir, werr := os.Getwd()
	if werr != nil || sameProjectRoot(dir, launch) {
		return err
	}
	fix := "Run `agnostic-ai init` in " + dir + " to scaffold a config."
	if project, ok := enclosingProject(dir); ok {
		fix = "that folder is inside the agnostic-ai project at " + project + "; pass --dir " + project + "."
	}
	return &fixedError{err: errs.Coded(errs.CodeConfigMissing, "read config: %w", &config.MissingError{Root: dir}), fix: fix}
}

// wordedError says msg and keeps err for errors.Is and errors.As.
type wordedError struct {
	msg string
	err error
}

func (e *wordedError) Error() string { return e.msg }
func (e *wordedError) Unwrap() error { return e.err }

// serveListenError words a taken address with a next step and keeps the
// listen error underneath. view is the command that opens what this run
// asked for; a server that already shows it is named by its address,
// which view may not scan.
func serveListenError(addr string, err error, want *authoritySource, view string) error {
	// 10048 is WSAEADDRINUSE, which Windows reports for a taken address.
	inUse := errors.Is(err, syscall.EADDRINUSE) || (runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(10048)))
	if !inUse {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	host, _, _ := net.SplitHostPort(addr)
	another := "pass --addr " + net.JoinHostPort(host, "<port>")
	holder, next := "", another+", or run "+view+" to reuse a running server"
	if running := takenAddrServer(addr); running != nil {
		holder = " by an agnostic-ai server for " + running.Root
		if running.UI && running.UserLevel == want.userLevel && sameProjectRoot(running.Root, want.root) {
			next = "open http://" + addr + "/, or " + another + " to start another"
		}
	}
	return &wordedError{err: err, msg: addr + " is already in use" + holder + "; " + next}
}

// takenAddrServer asks the server on addr what it serves. Whatever
// holds the port is unknown, so the request stays on addr: a redirect is
// not followed, and its target cannot answer for the port. The answer is
// printed, so anything but a one-line absolute path counts as no answer.
func takenAddrServer(addr string) *viewServer {
	client := &http.Client{Timeout: viewProbeTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get("http://" + addr + authority.HealthPath)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	var server viewServer
	if resp.StatusCode != http.StatusOK || json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4096)).Decode(&server) != nil || !server.OK {
		return nil
	}
	if !filepath.IsAbs(server.Root) || strings.ContainsFunc(server.Root, func(r rune) bool { return !strconv.IsPrint(r) }) {
		return nil
	}
	return &server
}

func validateServeAddr(addr string) error {
	return validateAddrFlag("--addr", addr)
}

// lookupServePort resolves a port service name. Tests replace it, since
// what a name resolves to depends on the machine.
var lookupServePort = net.LookupPort

// validateAddrFlag checks a loopback host:port given to flag and words
// what is wrong without Go's parser text.
func validateAddrFlag(flag, addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return errs.Coded(errs.CodeFlagConflict, "%s needs host:port, for example %s", flag, defaultServeAddr)
	}
	// The listener takes what this takes, so this refuses only what it
	// would refuse, without binding: an empty port and 0 ask for any
	// free port, and a service name is looked up without the host.
	// number is the port the listener would use. The example below is
	// built from it, never from the typed text, which may hold a
	// character a resolver ignores.
	number := 0
	if port != "" && strings.Trim(port, "0123456789") == "" {
		n, err := strconv.ParseUint(port, 10, 64)
		if err != nil || n > 65535 {
			return errs.Coded(errs.CodeFlagConflict, "%s: port %s is out of range (1 to 65535)", flag, port)
		}
		number = int(n)
	} else if port != "" {
		n, err := lookupServePort("tcp", port)
		if err != nil {
			return errs.Coded(errs.CodeFlagConflict, "%s: unknown port %s; use a number from 1 to 65535", flag, printableArg(port))
		}
		number = n
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return errs.Coded(errs.CodeFlagConflict, "%s %s must use a loopback IP, for example %s", flag, printableArg(addr), net.JoinHostPort("127.0.0.1", strconv.Itoa(number)))
	}
	return nil
}

// printableArg returns s as typed, or quoted when it holds a character
// a terminal would act on instead of print.
func printableArg(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return !strconv.IsPrint(r) }) {
		return strconv.Quote(s)
	}
	return s
}

// Read bodies before serializing work that touches process-wide adapter state.
func bufferAPIBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Body != nil && r.Body != http.NoBody {
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
				writeEditJSON(w, http.StatusRequestEntityTooLarge, editError{Error: "The request is over the 1 MB limit."})
				return
			}
			if err != nil {
				http.Error(w, "request body is invalid or exceeds the limit", http.StatusBadRequest)
				return
			}
			_ = r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(data))
		}
		next.ServeHTTP(w, r)
	})
}

// freshConns are connections that have not sent a request yet.
// Shutdown waits up to 5 seconds for them, and clients such as browsers
// and Go's transport open them ahead of a request that may never come.
// Closing them after shutdown begins drops no request: the server skips
// the handler for a request it reads once shutdown has begun.
type freshConns struct {
	mu      sync.Mutex
	conns   map[net.Conn]struct{}
	closing bool
}

func trackFreshConns(srv *http.Server) *freshConns {
	f := &freshConns{conns: map[net.Conn]struct{}{}}
	srv.ConnState = func(c net.Conn, state http.ConnState) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case state != http.StateNew:
			delete(f.conns, c)
		case f.closing:
			_ = c.Close()
		default:
			f.conns[c] = struct{}{}
		}
	}
	return f
}

func (f *freshConns) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closing = true
	for c := range f.conns {
		_ = c.Close()
	}
}

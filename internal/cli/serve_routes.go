package cli

import (
	"net/http"
	"strings"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/authority"
	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/overview"
)

type serveRoute struct {
	method     string
	path       string
	handler    http.Handler
	serialized bool
}

func newServeRoutes(load authority.Loader, opts authority.HandlerOptions, muxOpts serveMuxOptions) ([]serveRoute, http.Handler) {
	chats := newConversationsHandler(opts.Root, opts.UserLevel)
	chats.openCode = muxOpts.openCodeCatalog
	chats.stuckShellAfter = muxOpts.stuckShellAfter
	chats.companion = muxOpts.companion
	opts.ScanningSince = chats.scanner.ScanningSince
	if muxOpts.cloudSessions {
		chats.scanner.Cloud = conversations.NewClaudeCloud()
		chats.scanner.CodexCloud = conversations.NewCodexCloud()
	}

	authorityRoutes, fallback := authority.ServerRoutes(load, opts)
	var routes []serveRoute
	for _, route := range authorityRoutes {
		routes = append(routes, serveRoute{route.Method, route.Path, route.Handler, route.Serialized})
	}
	output := muxOpts.output.OrDefault(defaultOutput)
	views := newOverviewHandlerWithRequirements(".", muxOpts.compareInstalled, muxOpts.requirements, output)
	editRoot := "."
	if opts.UserLevel {
		views = newUserOverviewHandler(muxOpts.compareInstalled, muxOpts.requirements, output)
		editRoot = opts.Root
	}
	edits := newEditHandler(editRoot, opts.UserLevel)
	edits.output = muxOpts.output
	edits.requirements = muxOpts.requirements
	changes := newBuiltinChangeHandler(opts.Root, opts.UserLevel)
	approvals := approvalsHandler{reader: chats.approvals, secret: muxOpts.companion}
	settings := newSettingsHandler(opts.UserLevel, chats.approvals, func() string { return chats.scanner.MarksPath }, muxOpts.companion, opts.Version)
	settings.session = muxOpts.session
	chats.proven, chats.canProve = settings.proven, settings.canProve
	edits.proven = settings.proven
	sessions := sessionHandler{session: muxOpts.session}

	var switchTo, createUser http.Handler
	var peer *switchPeer
	if muxOpts.switches != nil {
		switchTo = muxOpts.switches
		peer = muxOpts.switches.peer
		if peer != nil && peer.userLevel {
			createUser = newUserCreateHandler(peer.root)
		}
	}
	moves := newSpecMoveHandler(editRoot, opts.UserLevel, peer, output)
	moves.requirements = muxOpts.requirements
	routes = append(routes,
		serveRoute{http.MethodGet, overview.OverviewPath, views, true},
		serveRoute{http.MethodGet, contextViewPath, newContextHandlerWithRequirements(".", opts.UserLevel, muxOpts.requirements, output), true},
		serveRoute{http.MethodGet, sourceViewPath, newSourceHandlerWithRequirements(opts.UserLevel, muxOpts.requirements, output), true},
		serveRoute{http.MethodPost, editSpecMovePath, moves, true},
		serveRoute{http.MethodPost, switchPath, switchTo, false},
		serveRoute{http.MethodPost, userCreatePath, createUser, true},
	)
	routes = append(routes, editRoutes(edits)...)
	routes = append(routes, builtinChangeRoutes(changes)...)
	routes = append(routes, conversationRoutes(chats)...)
	routes = append(routes, approvalRoutes(approvals)...)
	routes = append(routes, settingsRoutes(settings)...)
	routes = append(routes, sessionRoutes(sessions)...)
	return routes, fallback
}

func editRoutes(h *editHandler) []serveRoute {
	return []serveRoute{
		{http.MethodPost, editBuiltinPath, h.planRoute(h.serveBuiltinToggle), true},
		{http.MethodPost, editTargetsPath, h.planRoute(h.serveTargetsToggle), true},
		{http.MethodPost, editValuePath, h.planRoute(h.serveValue), true},
		{http.MethodPost, editFieldPath, h.planRoute(h.serveField), true},
		{http.MethodPost, editPermissionsPath, h.trustedRoute(h.servePermissions), true},
		{http.MethodPost, editProtectedPath, h.editRoute(h.serveProtected, false), true},
		{http.MethodPost, editMCPPath, h.editRoute(h.serveMCP, true), true},
		{http.MethodPost, editHookPath, h.editRoute(h.serveHook, true), true},
	}
}

func builtinChangeRoutes(h *builtinChangeHandler) []serveRoute {
	unknown := h.proposalRoute(unknownBuiltinChange, true)
	return []serveRoute{
		{http.MethodGet, builtinStatusPath, http.HandlerFunc(h.readStatus), true},
		{http.MethodPost, builtinStatusPath, unknown, true},
		{http.MethodPost, builtinPreviewPath, h.proposalRoute(h.preview, false), true},
		{http.MethodPost, builtinApplyPath, h.changeRoute(h.apply, true), true},
		{http.MethodPost, builtinUndoPath, h.changeRoute(h.restore, false), true},
		{http.MethodPost, builtinCancelPath, h.changeRoute(h.cancel, false), true},
		{"", builtinStatusPath + "/", unknown, true},
	}
}

func conversationRoutes(h *conversationsHandler) []serveRoute {
	return []serveRoute{
		{http.MethodGet, conversationsViewPath, http.HandlerFunc(h.view), false},
		{http.MethodPost, conversationOpenPath, http.HandlerFunc(h.open), false},
		{http.MethodPost, conversationMarkPath, http.HandlerFunc(h.mark), false},
		{http.MethodPost, conversationRenamePath, http.HandlerFunc(h.rename), false},
		{http.MethodPost, conversationDeletePath, http.HandlerFunc(h.delete), false},
		{http.MethodPost, conversationSendPath, http.HandlerFunc(h.send), false},
		{http.MethodPost, conversationStopShellPath, http.HandlerFunc(h.stopShell), false},
		{http.MethodPost, conversationStopSessionPath, http.HandlerFunc(h.stopSession), false},
		{http.MethodGet, mailboxThreadsPath, h.mailboxRoute(h.readMailboxThreads), false},
		{http.MethodGet, mailboxClaimsPath, h.mailboxRoute(h.readMailboxClaims), false},
		{http.MethodGet, mailboxSettingsPath, h.mailboxRoute(readMailboxSettings), false},
		{http.MethodPost, mailboxSettingsPath, h.mailboxPost(h.saveMailboxSettings, false), false},
		{http.MethodPost, mailboxSendPath, h.mailboxPost(h.sendMailboxMessage, false), false},
		{http.MethodPost, mailboxThreadPath, h.mailboxPost(h.changeMailboxThread, true), false},
		{http.MethodPost, mailboxStagePath, h.mailboxPost(h.stageMailboxMessage, true), false},
		{http.MethodPost, mailboxRefsPath, h.mailboxPost(h.readMailboxRefs, false), false},
		{http.MethodPost, mailboxClaimPath, h.mailboxPost(h.mailboxClaimRoute(false), true), false},
		{http.MethodPost, mailboxReleasePath, h.mailboxPost(h.mailboxClaimRoute(true), true), false},
		{http.MethodPost, mailboxDismissPath, h.mailboxPost(h.dismissMailboxConflict, true), false},
		{http.MethodPost, mailboxHandoffPath, h.mailboxPost(h.answerMailboxHandoff, true), false},
		{http.MethodPost, mailboxApprovePath, h.mailboxPost(approveMailboxMessage, true), false},
		{http.MethodPost, mailboxQueuePath, h.mailboxPost(queueMailboxMessage, true), false},
	}
}

func approvalRoutes(h approvalsHandler) []serveRoute {
	return []serveRoute{
		{http.MethodGet, approvalsViewPath, http.HandlerFunc(h.view), true},
		{http.MethodPost, approvalsAskPath, http.HandlerFunc(h.ask), true},
		{http.MethodPost, approvalsDecidePath, http.HandlerFunc(h.decide), false},
	}
}

func settingsRoutes(h *settingsHandler) []serveRoute {
	return []serveRoute{
		{http.MethodGet, settingsViewPath, h.userRoute(h.view), true},
		{http.MethodPost, settingsWritePath, h.userRoute(h.write), true},
		{http.MethodPost, settingsSyncPath, h.userRoute(h.sync), true},
	}
}

func sessionRoutes(h sessionHandler) []serveRoute {
	return []serveRoute{
		{http.MethodPost, sessionUnlockPath, h.sessionRoute(h.unlock), true},
		{http.MethodPost, sessionOfferPath, h.sessionRoute(h.offer), true},
	}
}

func registerServeRoutes(mux *http.ServeMux, routes []serveRoute) {
	byPath := make(map[string][]serveRoute, len(routes))
	for _, route := range routes {
		if route.handler == nil {
			continue
		}
		if route.method != "" {
			mux.Handle(route.method+" "+route.path, route.handler)
		}
		byPath[route.path] = append(byPath[route.path], route)
	}
	for path, group := range byPath {
		mux.Handle(path, pathFallback(group))
	}
}

func pathFallback(routes []serveRoute) http.Handler {
	fallback := routes[0].handler
	if len(routes) == 1 {
		return fallback
	}
	// Shared GET and POST paths reject unmatched methods through the POST guard.
	for _, route := range routes {
		if route.method == http.MethodPost {
			fallback = route.handler
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// With httpmuxgo121 enabled, method patterns do not match.
		for _, route := range routes {
			if route.method == r.Method {
				route.handler.ServeHTTP(w, r)
				return
			}
		}
		fallback.ServeHTTP(w, r)
	})
}

// Rendering adapters swaps process-wide warning state. Keep one lock around
// those requests, including unknown API paths and unsupported methods.
//
// The Git answers gitquery keeps are process-wide too, and a server outlives
// the repository state it first read: a pull, a git add or an edit of
// .gitignore after one request must show in the next. Each request under the
// lock starts by forgetting them, so no route that loads specs can miss it,
// and no other locked request is reading them while they are cleared. The
// routes that bypass the lock show no answer from them; the health route
// reads a cached layout through the config load, which the cache's own lock
// keeps safe, and only for the memory setting it does not report.
func serializeAPI(next http.Handler, routes []serveRoute) http.Handler {
	bypass := make(map[string]bool)
	for _, route := range routes {
		if !route.serialized {
			bypass[route.path] = true
		}
	}
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !bypass[r.URL.Path] {
			mu.Lock()
			defer mu.Unlock()
			gitquery.Reset()
		}
		next.ServeHTTP(w, r)
	})
}

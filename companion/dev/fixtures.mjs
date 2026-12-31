// @ts-check

// Lists for the companion preview, in the shape GET /api/inbox answers. Each
// conversation was written some minutes before `now`; a test passes a fixed now
// to the preview and fixes the page clock to the same time.

/** @typedef {import('../../ui/src/contract').Conversation} Conversation */
/** @typedef {NonNullable<Conversation['helpers']>[number]} ConversationHelper */
/**
 * The inbox preview also covers helper navigation and a finished helper from an older response.
 * @typedef {Omit<ConversationHelper, 'state'> & {
 *   state: ConversationHelper['state'] | 'finished',
 *   reach?: 'pane' | 'rows' | 'nested' | 'codex-threads',
 *   parentId?: string,
 *   parentName?: string,
 * }} PreviewHelper
 */
/**
 * @typedef {{
 *   id: string,
 *   digest: string,
 *   call: string,
 *   input: {command?: string, file_path?: string, old?: string, new?: string, patch?: string, background?: boolean, timeout?: number},
 *   cwd?: string,
 *   expires: string,
 * }} PendingRequest
 */
/**
 * The Companion inbox adds helper navigation and pending approvals to its rows.
 * @typedef {Omit<Conversation, 'helpers' | 'approvals'> & {
 *   helpers?: PreviewHelper[],
 *   approvals?: NonNullable<Conversation['approvals']> & {pending?: PendingRequest[]},
 * }} InboxConversation
 */
/**
 * @typedef {{
 *   label: string,
 *   conversations: (now: number) => InboxConversation[],
 *   mailbox?: (now: number) => unknown,
 *   mailboxClaims?: (now: number) => unknown,
 *   [key: string]: unknown,
 * }} PreviewFixture
 */
/**
 * @typedef {Partial<Pick<Conversation, 'app' | 'folder' | 'branch' | 'deleteUnsupported' | 'reply' | 'parent' | 'pinnedAt' | 'cloudResumeCommand' | 'live'>> & {
 *   minutesAgo?: number,
 *   shared?: string,
 * }} ConversationOptions
 */

const MINUTE = 60 * 1000
const LONG_WORKING_FOLDER = '/Users/you/Code/search-index-with-background-tokenization-and-document-normalization-and-retry-handling'

/** The states the server gives only a chat a running process holds. */
const LIVE_STATES = new Set(['blocked', 'working'])

/** The command that resumes a local chat, as internal/conversations writes it. */
const RESUME = { claude: 'claude --resume', codex: 'codex resume', cursor: 'cursor-agent --resume' }

/**
 * How the server reopens a chat (internal/conversations, Route): a link for a cloud one, the running tab for a live one, a new tab otherwise.
 * @param {keyof typeof RESUME} tool
 * @param {Conversation['app']} app
 * @param {string} id
 * @param {string} folder
 * @param {boolean} live
 * @returns {Conversation['open']}
 */
function openOf(tool, app, id, folder, live) {
  if (app === 'cloud') {
    return tool === 'codex'
      ? { kind: 'link', label: 'Open in Codex app', link: `codex://threads/${id}?hostId=durable` }
      : { kind: 'link', label: 'Open on claude.ai', link: 'https://claude.ai/code/session_' + id.replace(/^cse_/, '') }
  }
  const command = `cd '${folder}' && ${RESUME[tool]} ${id}`
  return live ? { kind: 'focus', label: 'Open in Terminal', command } : { kind: 'terminal', label: 'Resume in Terminal', command }
}

/**
 * @param {number} now
 * @param {keyof typeof RESUME} tool
 * @param {string} id
 * @param {string} title
 * @param {NonNullable<Conversation['state']>} state
 * @param {ConversationOptions} [options]
 * @returns {import('../../ui/src/contract').Conversation}
 */
function conversation(now, tool, id, title, state, { folder = '/Users/you/Code/agnostic-ai', app = 'cli', minutesAgo = 5, branch = 'main', deleteUnsupported, reply, parent, pinnedAt, cloudResumeCommand, shared, live = LIVE_STATES.has(state) || shared !== undefined } = {}) {
  const cloud = app === 'cloud'
  /** @type {Partial<Conversation>} */
  const details = {}
  if (deleteUnsupported) details.deleteUnsupported = deleteUnsupported
  if (reply) details.reply = reply
  if (parent) details.parent = parent
  if (pinnedAt) details.pinnedAt = pinnedAt
  if (live) details.live = true
  if (state === 'completed') details.completedAt = new Date(now).toISOString()
  // Like the server: a live Claude Code session in a terminal can be stopped.
  if (live && tool === 'claude' && app === 'cli') {
    details.stoppable = { pid: 4000 + id.length, procStart: 'Fri Nov 20 09:00:00 2026' }
  }
  if (shared) details.cloud = { id: shared, link: 'https://claude.ai/code/' + shared.replace(/^cse_/, 'session_') }
  if (cloudResumeCommand) details.cloudResumeCommand = cloudResumeCommand
  return {
    ...details,
    tool,
    app,
    id,
    title,
    folder: cloud ? '' : folder,
    branch,
    updatedAt: new Date(now - minutesAgo * MINUTE).toISOString(),
    state,
    open: openOf(tool, app, id, folder, live),
  }
}

/** @param {number} now @returns {InboxConversation[]} */
function mixed(now) {
  return [
    conversation(now, 'claude', 'waits-1', 'Approve the database migration', 'blocked', {
      folder: '/Users/you/Code/shop',
      minutesAgo: 2,
      reply: 'Should I run the migration on the staging copy first?',
    }),
    // Two rows say what their latest turn runs on, as the tool recorded it.
    { ...conversation(now, 'codex', 'reply-1', 'Draft the release notes', 'unread', { minutesAgo: 12, reply: 'The draft is ready in CHANGES.md, with one section per area.' }), model: 'gpt-6.2-sol', effort: 'ultra' },
    { ...conversation(now, 'claude', 'work-1', 'Refactor the search index', 'working', { minutesAgo: 0, reply: 'Moving the tokenizer into its own package.' }), model: 'claude-opus-5-5', effort: 'high' },
    conversation(now, 'cursor', 'active-1', 'Fix the login redirect', 'active', { folder: '/Users/you/Code/shop', minutesAgo: 180 }),
    conversation(now, 'claude', 'active-2', 'Plan the sync dry run', 'active', { minutesAgo: 300 }),
    conversation(now, 'claude', 'cloud-1', 'Write the onboarding guide', 'active', { app: 'cloud', minutesAgo: 60 }),
    conversation(now, 'codex', 'done-1', 'Bump the Go version', 'completed', { minutesAgo: 2 * 24 * 60 }),
    conversation(now, 'cursor', 'old-1', 'Sketch the pricing page', 'dormant', { folder: '/Users/you/Code/site', minutesAgo: 9 * 24 * 60 }),
  ]
}

/**
 * Archived chats: Claude Code sessions that can be deleted, archived by hand or quiet for days, and others that cannot.
 * @param {number} now
 * @returns {InboxConversation[]}
 */
function archived(now) {
  return [
    conversation(now, 'claude', 'active-3', 'Write the migration guide', 'active', { minutesAgo: 30 }),
    conversation(now, 'claude', 'done-2', 'Tidy the old branches', 'completed', { minutesAgo: 3 * 24 * 60 }),
    conversation(now, 'codex', 'done-3', 'Bump the Go version', 'completed', {
      minutesAgo: 2 * 24 * 60,
      deleteUnsupported: 'Deleting Codex threads from here is not supported: Codex deletes a thread even while it is open. Close it, then run this in a terminal: codex delete done-3',
    }),
    conversation(now, 'claude', 'old-2', 'Sketch the pricing page', 'dormant', { folder: '/Users/you/Code/site', minutesAgo: 9 * 24 * 60 }),
    conversation(now, 'cursor', 'old-3', 'Rename the config keys', 'dormant', {
      minutesAgo: 12 * 24 * 60,
      deleteUnsupported: 'Cursor keeps every chat in one shared database and has no command to delete one. Delete it in Cursor.',
    }),
  ]
}

/**
 * A local session that Remote Control also shows on claude.ai, beside a plain cloud row and a plain local one.
 * @param {number} now
 * @returns {InboxConversation[]}
 */
function shared(now) {
  return [
    conversation(now, 'claude', 'rc-1', 'Review the payment retries', 'blocked', { minutesAgo: 3, shared: 'cse_rc1' }),
    conversation(now, 'claude', 'cloud-3', 'Write the onboarding guide', 'active', { app: 'cloud', minutesAgo: 60, cloudResumeCommand: 'claude --teleport session_cloud-3' }),
    conversation(now, 'claude', 'local-3', 'Plan the sync dry run', 'active', { minutesAgo: 300 }),
  ]
}

/**
 * Four chats that need the person, three here and one in the cloud, two of them about the parser.
 * @param {number} now
 * @returns {InboxConversation[]}
 */
function needsYou(now) {
  return [
    conversation(now, 'claude', 'wait-2', 'Approve the schema change', 'blocked', { minutesAgo: 3, reply: 'Should I add the new column as nullable first?' }),
    conversation(now, 'codex', 'reply-2', 'Split the parser module', 'unread', { minutesAgo: 8 }),
    conversation(now, 'cursor', 'reply-3', 'Review the parser tests', 'unread', { folder: '/Users/you/Code/shop', minutesAgo: 20 }),
    conversation(now, 'claude', 'cloud-2', 'Write the support guide', 'unread', { app: 'cloud', minutesAgo: 40 }),
    conversation(now, 'claude', 'active-5', 'Plan the next release', 'active', { minutesAgo: 90 }),
  ]
}

/** @type {NonNullable<Conversation['state']>[]} */
const STATES = ['blocked', 'unread', 'working', 'active', 'active', 'completed', 'dormant']
/** @type {(keyof typeof RESUME)[]} */
const TOOLS = ['claude', 'codex', 'cursor']

/** @param {number} now @returns {InboxConversation[]} */
function many(now) {
  return Array.from({ length: 60 }, (_, at) =>
    conversation(now, TOOLS[at % TOOLS.length], 'many-' + at, `Conversation number ${at + 1}`, STATES[at % STATES.length], {
      folder: `/Users/you/Code/project-${at % 9}`,
      minutesAgo: at * 47,
    }),
  )
}

/** @param {number} now @returns {InboxConversation[]} */
function longNames(now) {
  return [
    conversation(now, 'claude', 'long-1', 'Investigate why the nightly integration run fails only on the second Tuesday of each month when the cache is cold and the network is slow', 'blocked', {
      folder: '/Users/you/Code/an-organisation-with-a-long-name/a-monorepo-with-an-even-longer-name/packages/the-service-that-has-the-longest-name-of-all',
    }),
    conversation(now, 'codex', 'long-2', 'Rewrite_the_configuration_loader_so_that_it_accepts_nested_environment_overrides_without_breaking', 'working'),
    conversation(now, 'cursor', 'long-3', '', 'active', { minutesAgo: 90 }),
  ]
}

/** @param {number} now @returns {InboxConversation[]} */
function duplicateProjects(now) {
  return [
    conversation(now, 'claude', 'api-1', 'Add rate limits', 'unread', { folder: '/Users/you/Code/shop/api' }),
    conversation(now, 'codex', 'api-2', 'Split the user routes', 'working', { folder: '/Users/you/Code/billing/api' }),
    conversation(now, 'cursor', 'api-3', 'Fix the health check', 'active', { folder: '/Users/you/Work/api', minutesAgo: 240 }),
  ]
}

/**
 * Conversations started from others: a child under its parent in Needs you and in Active, a waiting child
 * whose parent is in Active, a local child of a cloud parent, and a child whose parent is not in the list.
 * @param {number} now
 * @returns {InboxConversation[]}
 */
function nested(now) {
  /** @param {string} id @returns {NonNullable<Conversation['parent']>} */
  const from = (id) => ({ tool: 'claude', id })
  return [
    conversation(now, 'claude', 'nest-blocked', 'Check the docs links', 'blocked', { minutesAgo: 4, parent: from('nest-active') }),
    conversation(now, 'codex', 'nest-reply', 'Update the API docs', 'unread', { minutesAgo: 10, parent: from('nest-wait') }),
    conversation(now, 'claude', 'nest-wait', 'Approve the API change', 'blocked', { minutesAgo: 30, reply: 'Should the old field stay for one release?' }),
    conversation(now, 'cursor', 'nest-active-kid', 'Write the docs index', 'active', { minutesAgo: 60, parent: from('nest-active') }),
    conversation(now, 'claude', 'nest-active', 'Plan the docs site', 'active', { minutesAgo: 120 }),
    conversation(now, 'claude', 'nest-local', 'Try the API guide examples', 'active', { minutesAgo: 150, parent: from('nest-cloud') }),
    conversation(now, 'claude', 'nest-cloud', 'Draft the API guide', 'active', { app: 'cloud', minutesAgo: 200 }),
    conversation(now, 'codex', 'nest-orphan', 'Tidy the docs styles', 'active', { minutesAgo: 240, parent: from('gone-1') }),
  ]
}

/**
 * Chats that wait on the person, as the server says what for: a command, an edit and an MCP tool to approve,
 * a question, and a Codex cloud thread whose approval names no call. Two have working subagents.
 * @param {number} now
 * @returns {InboxConversation[]}
 */
function approvals(now) {
  /** @type {(id: string, title: string, minutesAgo: number) => PreviewHelper} */
  const helper = (id, title, minutesAgo) => ({ tool: 'claude', id, title, kind: 'Explore', state: 'working', updatedAt: new Date(now - minutesAgo * MINUTE).toISOString() })
  /** @type {(tool?: string, detail?: string) => Pick<Conversation, 'activity' | 'live' | 'waiting'>} */
  const permission = (tool, detail) => ({ activity: 'waiting', live: true, waiting: { for: 'permission', ...(tool ? { tool } : {}), ...(detail ? { detail } : {}) } })
  return [
    {
      ...conversation(now, 'claude', 'approve-bash', 'Refactor PRs', 'blocked', { folder: '/Users/you/Code/shop', minutesAgo: 2, reply: 'The seed fix and the flag rename are still running.' }),
      ...permission('Bash', 'git push origin…'),
    },
    { ...conversation(now, 'claude', 'approve-edit', 'Webhooks v2 dashboard', 'blocked', { folder: '/Users/you/Code/kombo', minutesAgo: 30 }), ...permission('Edit', 'dashboard.tsx') },
    {
      ...conversation(now, 'claude', 'approve-mcp', 'Rider lifecycle gaps in Notion', 'blocked', { folder: '/Users/you/Code/glue', minutesAgo: 4, reply: 'Pulling the rider pages to compare stages.' }),
      ...permission('mcp__bfe9f18c-b8fd-43ae-b28d-268779cd446a__notion-fetch', 'Notion fetch'),
      workingSubagents: 2,
      helpers: [{ ...helper('agent-pages', 'Read the rider pages', 1), model: 'claude-sonnet-5-5', effort: 'low' }, helper('agent-stages', 'List the stages', 2)],
    },
    {
      ...conversation(now, 'claude', 'question', 'SFTP write: discussion', 'blocked', { folder: '/Users/you/Code/shop', minutesAgo: 6, reply: 'Should the upload overwrite existing files?' }),
      activity: 'waiting',
      live: true,
      waiting: { for: 'answer' },
      workingSubagents: 1,
      helpers: [helper('agent-sftp', 'Check the SFTP folder', 3)],
    },
    { ...conversation(now, 'codex', 'approve-cloud', 'Release notes draft', 'blocked', { app: 'cloud', minutesAgo: 12 }), ...permission() },
  ]
}

/**
 * Requests the approvals hook holds for the companion (issue #3906): a command and an edit to approve or deny, the
 * second with one more request behind it. Each names its folder; the command has a time limit.
 * @param {number} now
 * @returns {InboxConversation[]}
 */
function companionApprove(now) {
  const expires = new Date(now + 5 * MINUTE).toISOString()
  /** @type {(id: string, call: string, input: PendingRequest['input'], cwd: string) => PendingRequest} */
  const held = (id, call, input, cwd) => ({ id, digest: 'digest-' + id, call, input, cwd, expires })
  return [
    {
      ...conversation(now, 'claude', 'held-bash', 'Clean the build folder', 'blocked', { folder: '/Users/you/Code/shop', minutesAgo: 0 }),
      activity: 'waiting',
      live: true,
      waiting: { for: 'permission', tool: 'Bash', detail: 'rm -rf dist && npm run build' },
      approvals: { reason: 'Approvals are set to ask here', pending: [held('a1b2', 'Bash', { command: 'rm -rf dist && npm run build -- --mode production', timeout: 600000 }, '/Users/you/Code/shop')] },
    },
    {
      ...conversation(now, 'claude', 'held-edit', 'Webhooks v2 dashboard', 'blocked', { folder: '/Users/you/Code/kombo', minutesAgo: 1 }),
      activity: 'waiting',
      live: true,
      waiting: { for: 'permission', tool: 'Edit', detail: 'dashboard.tsx' },
      approvals: {
        pending: [
          held('c3d4', 'Edit', { file_path: '/Users/you/Code/kombo/src/dashboard.tsx', old: 'const retries = 3', new: 'const retries = 5' }, '/Users/you/Code/kombo'),
          held('e5f6', 'Bash', { command: 'npm test' }, '/Users/you/Code/kombo'),
        ],
      },
    },
    {
      ...conversation(now, 'codex', 'held-patch', 'Rename the config keys', 'blocked', { folder: '/Users/you/Code/kombo', minutesAgo: 2 }),
      activity: 'waiting',
      live: true,
      waiting: { for: 'permission', tool: 'apply_patch', detail: 'config.go' },
      approvals: { pending: [held('a7b8', 'apply_patch', { patch: '*** Begin Patch\n*** Update File: config.go\n@@\n-Retries int\n+MaxRetries int\n*** End Patch' }, '/Users/you/Code/kombo')] },
    },
  ]
}

/**
 * Rows as the server shapes them while approvals answer prompts (issue #3700): a chat whose requests the hook
 * approved, so it works on with no row under Needs you, a request the gate left to the person with its rule, and a
 * tool approvals do not reach.
 * @param {number} now
 * @returns {InboxConversation[]}
 */
function autoApprovals(now) {
  /** @type {(detail: string, reason: string) => Pick<Conversation, 'activity' | 'live' | 'waiting' | 'approvals'>} */
  const permission = (detail, reason) => ({ activity: 'waiting', live: true, waiting: { for: 'permission', tool: 'Bash', detail }, approvals: { reason } })
  /** @type {(minutesAgo: number, detail?: string) => import('../../ui/src/contract').ApprovedCall} */
  const approved = (minutesAgo, detail) => ({ time: new Date(now - minutesAgo * MINUTE).toISOString(), call: 'Bash', detail })
  return [
    {
      ...conversation(now, 'claude', 'auto-push', 'Ship the parser fix', 'blocked', { minutesAgo: 1 }),
      ...permission('git push origin main', 'Always asks: publishing'),
      approvals: { approved: 2, reason: 'Always asks: publishing', recent: [approved(2, 'go test ./...'), approved(4, 'go vet ./...')] },
    },
    {
      ...conversation(now, 'claude', 'auto-tests', 'Fix the flaky login test', 'working', { minutesAgo: 0, reply: 'Running the suite again.' }),
      activity: 'working',
      approvals: { approved: 3, recent: [approved(0, 'go test ./internal/auth/...'), approved(1, 'make lint'), approved(3)] },
    },
    { ...conversation(now, 'cursor', 'auto-cursor', 'Rename the config keys', 'blocked', { folder: '/Users/you/Code/shop', minutesAgo: 6 }), ...permission('npm run build', 'Approvals not supported for Cursor') },
  ]
}

/** @param {number} now @returns {InboxConversation[]} */
function stuckShells(now) {
  /** @type {(pid: number, minutes: number, command: string, processCount: number) => import('../../ui/src/contract').StuckShell} */
  const makeShell = (pid, minutes, command, processCount) => {
    const since = new Date(now - minutes * MINUTE).toISOString()
    return { pid, procStart: since, since, command, processCount }
  }
  return [
    {
      ...conversation(now, 'claude', 'shell-blocked', 'Preview the reporting changes', 'blocked'),
      waiting: { for: 'shell' },
      stuckShells: [{ ...makeShell(531, 15 * 60, 'bash scripts/run-preview.bash', 3), helperId: 'faramir', helperName: 'Faramir' }],
    },
    {
      ...conversation(now, 'claude', 'shells-working', 'Refactor the search index', 'working'),
      stuckShells: [makeShell(840, 90, 'npm run dev', 3), { ...makeShell(910, 45, 'npm run watch', 2), helperId: 'sweeper', helperName: 'Sweeper' }],
    },
    {
      ...conversation(now, 'claude', 'shells-owned', 'Rebuild the monthly reports', 'working'),
      stuckShells: [1, 2].map((report) => ({
        ...makeShell(600 + report, 20 + report, `node bin/build-reports.mjs --month 2026-10 --out reports/report${report}`, 1),
        helperId: 'checker',
        helperName: 'Check the reporting changes',
      })),
    },
  ]
}

/**
 * Every reason a row can sit under Needs you, and two shells whose commands share their first 250 characters.
 * @param {number} now
 * @returns {InboxConversation[]}
 */
function needsReasons(now) {
  /** @param {number} minutes */
  const since = (minutes) => new Date(now - minutes * MINUTE).toISOString()
  /** @type {(pid: number, minutes: number, command: string, processCount?: number) => import('../../ui/src/contract').StuckShell} */
  const shellOf = (pid, minutes, command, processCount = 2) => ({ pid, procStart: since(minutes), since: since(minutes), command, processCount })
  const shared = 'npm run preview -- --watch src/reports --config preview.config.json --port-range 4300-4399 --open-browser false ' +
    '--log-level info --cache-dir .cache/preview --public-dir public --env-file .env.preview --strict-port false --clear-screen false --base /reports/'
  return [
    {
      ...conversation(now, 'claude', 'shell-twins', 'Preview the reports page', 'blocked', { minutesAgo: 2 }),
      waiting: { for: 'shell' },
      withheld: ['reply'],
      stuckShells: [shellOf(14476, 44, shared), shellOf(38983, 32, shared + ' --host 127.0.0.1')],
    },
    {
      ...conversation(now, 'claude', 'shell-hidden', 'Deploy the staging stack', 'blocked', { minutesAgo: 3 }),
      waiting: { for: 'shell' },
      stuckShells: [shellOf(14477, 50, ''), shellOf(38984, 40, '', 1)],
    },
    { ...conversation(now, 'claude', 'reason-answer', 'Pick a chart library', 'blocked', { minutesAgo: 4, reply: 'Should I use the bar or the line chart?' }), waiting: { for: 'answer' } },
    { ...conversation(now, 'codex', 'reason-quiet', 'Migrate the billing tables', 'blocked', { minutesAgo: 7 }), activity: 'waiting', quietSince: since(7) },
    conversation(now, 'claude', 'reason-wait', 'Check the release notes', 'blocked', { minutesAgo: 8 }),
    { ...conversation(now, 'claude', 'reason-hidden', 'Rotate the API keys', 'unread', { minutesAgo: 9 }), unread: true, withheld: ['reply'] },
    { ...conversation(now, 'codex', 'reason-reply', 'Tidy the old branches', 'unread', { minutesAgo: 10, reply: 'Removed 12 merged branches.' }), unread: true },
  ]
}

/**
 * Each fixture is a list plus the ways its calls fail:
 * listProblem (the list cannot be read), cloudNote, marksNote, note (from the companion itself) with its noteCommand,
 * markProblem, renameProblem, deleteProblem, deleteNote (deleted, with something left to tidy),
 * openProblem (a conversation that did not open) with its openCommand,
 * sendProblem (the send call fails), unsent (nothing was typed and the conversation was not switched to),
 * slowQueries (queries that contain the word wait that many milliseconds),
 * searchPages (a search answers {size} matches per page, each after {ms} milliseconds),
 * rereadMs (a mark answers that many milliseconds later, once the list read after it arrives),
 * marksIgnored (a mark is kept, but the list read after it shows the chat where it was),
 * knownClosed and appArchived (ids known to be closed or archived by their tools),
 * heldOpens (opens of these conversation ids wait until POST /dev/release-opens),
 * openPending (the server did not answer an open in time, so nobody knows yet whether it opened),
 * lateOpenProblem (such an open fails later, with openCommand, once POST /dev/settle-late-opens),
 * clipboard (the copied text; three lines when unset) and clipboardMarkdown (it came as HTML that goes as Markdown),
 * approvalsMode (the loosest approvals mode the home config sets, until Supervised).
 */
/** @satisfies {NonNullable<Conversation['parent']>} */
const MAILBOX_SOURCE = { tool: 'claude', id: '84fc6d21-820c-4c88-9729-ff8ee40de1f3' }
/** @satisfies {NonNullable<Conversation['parent']>} */
const MAILBOX_TARGET = { tool: 'codex', id: '0199a2b4-5c1e-7d30-9f2a-3b6c8d1e4f50' }
/** @satisfies {NonNullable<Conversation['parent']>} */
const MAILBOX_THIRD = { tool: 'codex', id: 'e50eac57-0dcd-4089-bd24-6c95d4171790' }

/** @param {number} now @returns {InboxConversation[]} */
function mailboxSessions(now) {
  return [
    conversation(now, MAILBOX_SOURCE.tool, MAILBOX_SOURCE.id, 'Review the parser', 'unread'),
    conversation(now, MAILBOX_TARGET.tool, MAILBOX_TARGET.id, 'Draft the tests', 'working'),
  ]
}

const reviewRefs = {
  worktree: '/Users/you/Code/agnostic-ai',
  commit: '1'.repeat(40),
  base: '2'.repeat(40),
  branch: 'feat/mailbox',
  paths: ['internal/mailbox/store.go', 'internal/mailbox/store_test.go'],
  uncommitted: 2,
}

/**
 * @param {number} now
 * @param {{count: number, status: string, state: string, id: string}} thread
 */
function mailboxThread(now, { count, status, state, id }) {
  const at = new Date(now).toISOString()
  return {
    schemaVersion: 'mailbox/v1', id, status, cap: 8, between: [MAILBOX_SOURCE, MAILBOX_TARGET], refusals: [], events: [],
    messages: Array.from({ length: count }, (_, i) => ({
      n: i + 1, type: 'question', from: { ...MAILBOX_SOURCE, by: 'human' }, to: MAILBOX_TARGET,
      body: 'Parser question ' + (i + 1), state, at, queuedAt: at,
    })),
  }
}

const CPU_USAGE = { cpuRefreshSeconds: 5, cpuTotalPercent: 620, cpuCores: 10 }

/** @param {number} now @returns {InboxConversation[]} */
function cpuSessions(now) {
  const workingSince = new Date(now - MINUTE).toISOString()
  /** @type {(row: InboxConversation, cpuPercent: number, cpuAgentPercent: number) => InboxConversation} */
  const working = (row, cpuPercent, cpuAgentPercent) => ({ ...row, activity: 'working', workingSince, cpuPercent, cpuAgentPercent })
  return [
    ...mixed(now).map(/** @returns {InboxConversation} */ row => row.id === 'work-1' ? {
      ...working(row, 180, 12),
      helpers: [{ tool: 'claude', id: 'cpu-helper', title: 'Find tokenizer call sites', state: 'working', updatedAt: row.updatedAt }],
    } : row),
    working(conversation(now, 'claude', 'cpu-build', 'Build the desktop bundle', 'working'), 280, 20),
    working(conversation(now, 'claude', 'cpu-test', 'Run the full test suite', 'working'), 160, 8),
  ]
}

/** @param {number} input @param {number} cacheRead @param {number} cacheWrite @param {number} output */
const tokenCounts = (input, cacheRead, cacheWrite, output) => ({ input, cacheRead, cacheWrite, output })

/**
 * Like the server: Claude Code and Codex rows that ran a turn today carry their tokens; Cursor and cloud rows do not.
 * @type {Record<string, NonNullable<Conversation['tokensToday']>>}
 */
const TOKENS_TODAY = {
  'work-1': tokenCounts(5000, 11_200_000, 1_100_000, 95_000),
  'reply-1': tokenCounts(42_000, 2_300_000, 0, 18_500),
  'active-2': tokenCounts(900, 310_000, 45_000, 4_100),
}

/** @param {number} now @returns {InboxConversation[]} */
function tokenSessions(now) {
  return mixed(now).map((row) => TOKENS_TODAY[row.id] ? { ...row, tokensToday: TOKENS_TODAY[row.id] } : row)
}

const TOKENS_TOTAL = {
  tokensTodayTotal: Object.values(TOKENS_TODAY).reduce((total, counts) => tokenCounts(
    total.input + counts.input, total.cacheRead + counts.cacheRead, total.cacheWrite + counts.cacheWrite, total.output + counts.output,
  ), tokenCounts(0, 0, 0, 0)),
  tokensSince: '2026-11-07T00:00:00Z',
}

/** @param {number} now */
const workClaim = (now) => [{
  owner: { tool: 'claude', id: 'work-1' }, worktree: '/Users/you/Code/agnostic-ai', paths: ['src/index.go'],
  since: new Date(now).toISOString(), by: 'human',
}]

/** @type {Record<string, PreviewFixture>} */
export const FIXTURES = {
  mailbox: { label: 'Mailbox sessions', conversations: mailboxSessions, mailboxTypingRefused: true },
  'mailbox-handoff': {
    label: 'Sessions for a handoff',
    handoffResume: {
      worktree: reviewRefs.worktree, project: reviewRefs.worktree + '/app', branch: reviewRefs.branch, head: reviewRefs.commit,
      note: reviewRefs.worktree + '/app/.agnostic-ai/local/handoffs/feat-mailbox.md', noteKind: 'manual',
    },
    conversations: (now) => [
      ...mailboxSessions(now),
      conversation(now, MAILBOX_THIRD.tool, MAILBOX_THIRD.id, 'Handle the conflict', 'active'),
    ],
  },
  'mailbox-receivers': {
    label: 'Mailbox receivers in each group, and two tools sharing an ID',
    conversations: (now) => [
      ...mailboxSessions(now),
      conversation(now, MAILBOX_THIRD.tool, MAILBOX_THIRD.id, 'Handle the conflict', 'dormant', { minutesAgo: 3 * 24 * 60 }),
      conversation(now, 'claude', MAILBOX_TARGET.id, 'Draft the docs', 'active', { minutesAgo: 30 }),
      conversation(now, 'claude', 'f1e2d3c4-0000-4000-8000-000000000001', 'Ask in the cloud', 'active', { app: 'cloud' }),
    ],
  },
  'mailbox-alone': {
    label: 'One local session and nobody to message',
    conversations: (now) => [mailboxSessions(now)[0]],
  },
  'mailbox-stale-claim': {
    label: 'File claim with a missing session',
    conversations: mailboxSessions,
    mailboxClaims: (now) => [{
      owner: MAILBOX_THIRD, worktree: '/Users/you/Code/agnostic-ai', paths: ['internal/mailbox/handoff.go'],
      since: new Date(now).toISOString(), by: 'human',
    }],
  },
  'mailbox-claims': {
    label: 'Two sessions with file claims, one made by an agent',
    conversations: mailboxSessions,
    mailboxClaims: (now) => [
      { owner: MAILBOX_SOURCE, worktree: '/Users/you/Code/agnostic-ai', paths: ['internal/mailbox/claims.go'], since: new Date(now).toISOString(), by: 'human' },
      { owner: MAILBOX_SOURCE, worktree: '/Users/you/Code/agnostic-ai', paths: ['internal/mailbox/store.go'], since: new Date(now).toISOString(), by: 'human' },
      { owner: MAILBOX_TARGET, worktree: '/Users/you/Code/agnostic-ai', paths: ['companion/frontend/panel.js'], since: new Date(now).toISOString(), by: 'agent' },
    ],
  },
  'mailbox-claim-conflict': {
    label: 'One session asked for a path another claims',
    conversations: mailboxSessions,
    mailboxClaims: (now) => [
      { owner: MAILBOX_TARGET, worktree: '/Users/you/Code/agnostic-ai', paths: ['internal/mailbox/handoff.go'], since: new Date(now).toISOString(), by: 'agent' },
    ],
    claimConflicts: () => [
      { id: 'c-fixture-1', worktree: '/Users/you/Code/agnostic-ai', path: 'internal/mailbox/handoff.go', requester: MAILBOX_SOURCE, holder: MAILBOX_TARGET },
    ],
  },
  'mailbox-orphan-handoff-conflict': {
    label: 'A refused handoff between two sessions that left the list',
    conversations: mailboxSessions,
    mailbox: (now) => {
      const at = new Date(now).toISOString()
      const from = { tool: 'claude', id: '5b0c2f1e-3d4a-4e5b-8c6d-7e8f9a0b1c2d' }
      const to = { tool: 'codex', id: '0199a2b4-0000-7000-8000-00000000c0de' }
      return [{
        schemaVersion: 'mailbox/v1', id: 'th_20261107_00000009', status: 'open', cap: 8, between: [from, to],
        messages: [{
          n: 1, type: 'handoff', from: { ...from, by: 'human' }, to, body: 'Take the parser.',
          gives: { worktree: '/Users/you/Code/agnostic-ai', paths: ['internal/parser.go'] },
          handoff: 'offered', state: 'delivered', at, queuedAt: at, deliveredAt: at,
        }],
        events: [{ at, by: 'human', action: 'send', n: 1 }],
      }]
    },
    claimConflicts: () => [{
      id: 'c-fixture-orphan', worktree: '/Users/you/Code/agnostic-ai', path: 'internal/parser.go',
      requester: { tool: 'codex', id: '0199a2b4-0000-7000-8000-00000000c0de' },
      sender: { tool: 'claude', id: '5b0c2f1e-3d4a-4e5b-8c6d-7e8f9a0b1c2d' }, thread: 'th_20261107_00000009', n: 1,
    }],
  },
  'mailbox-many-stale-claims': {
    label: '250 file claims of a missing session, more than one release takes',
    conversations: mailboxSessions,
    mailboxClaims: (now) => Array.from({ length: 250 }, (_, i) => ({
      owner: MAILBOX_THIRD, worktree: '/Users/you/Code/agnostic-ai', paths: [`internal/generated/file-${i}.go`], since: new Date(now).toISOString(), by: 'agent',
    })),
  },
  'mailbox-stale-claims': {
    label: 'Two file claims with missing sessions',
    conversations: mailboxSessions,
    mailboxClaims: (now) => ['internal/mailbox/handoff.go', 'internal/mailbox/claims.go'].map((path) => ({
      owner: MAILBOX_THIRD, worktree: '/Users/you/Code/agnostic-ai', paths: [path], since: new Date(now).toISOString(), by: 'human',
    })),
  },
  'mailbox-review': {
    label: 'Review request with a default base', conversations: mailboxSessions, reviewRefs,
  },
  'mailbox-review-no-base': {
    label: 'Review request with no default base', conversations: mailboxSessions, reviewRefs, mailboxNoDefaultBase: true,
  },
  'mailbox-cap': {
    label: 'A mailbox thread at its cap', conversations: mailboxSessions,
    mailbox: (now) => [mailboxThread(now, { count: 8, status: 'open', state: 'staged', id: 'th_20261107_00000001' })],
  },
  'mailbox-queue-order': {
    label: 'Two waiting messages, with the first queued again', conversations: mailboxSessions,
    mailbox: (now) => {
      const thread = mailboxThread(now, { count: 2, status: 'open', state: 'waiting', id: 'th_20261107_00000001' })
      Object.assign(thread.messages[1], {
        type: 'finding', from: { ...MAILBOX_TARGET, by: 'human' }, to: MAILBOX_SOURCE,
        queuedAt: new Date(now - 60_000).toISOString(), body: 'A finding for the parser session.',
      })
      return [thread]
    },
  },
  'mailbox-statuses': {
    label: 'Mailbox thread states', conversations: mailboxSessions,
    mailbox: (now) => [
      mailboxThread(now, { count: 1, status: 'open', state: 'waiting', id: 'th_20261107_00000001' }),
      mailboxThread(now, { count: 1, status: 'paused', state: 'waiting', id: 'th_20261107_00000002' }),
      mailboxThread(now, { count: 1, status: 'closing', state: 'waiting', id: 'th_20261107_00000003' }),
      mailboxThread(now, { count: 1, status: 'closed', state: 'cancelled', id: 'th_20261107_00000004' }),
    ],
  },
  'mailbox-delivery': {
    label: 'Held, delivered, rejected and staged messages', conversations: mailboxSessions,
    mailbox: (now) => {
      const at = new Date(now).toISOString()
      /** @type {(n: number, state: string, by: string, body: string) => unknown} */
      const message = (n, state, by, body) => ({
        n, type: 'question', from: { ...MAILBOX_SOURCE, by }, to: MAILBOX_TARGET, body, state, at,
        ...(state === 'held' ? {} : { queuedAt: at }), ...(state === 'delivered' ? { deliveredAt: at } : {}),
      })
      return [{
        schemaVersion: 'mailbox/v1', id: 'th_20261107_00000005', status: 'open', cap: 8,
        between: [MAILBOX_SOURCE, MAILBOX_TARGET], events: [],
        messages: [
          message(1, 'delivered', 'human', 'Did the parser tests pass?'),
          message(2, 'staged', 'human', 'Run them again with the race flag.'),
          message(3, 'rejected', 'agent', 'Merge it now.'),
          message(4, 'held', 'agent', 'May I rebase the branch?'),
          message(5, 'held', 'agent', 'Should I drop the old fixtures?'),
        ],
        refusals: [{ at, from: MAILBOX_SOURCE, type: 'question', guard: 'rejected', reason: 'You rejected this message.' }],
      }]
    },
  },
  'mailbox-agent': {
    label: 'Messages agents sent, one held and a handoff the agent accepted', conversations: mailboxSessions,
    mailbox: (now) => {
      const at = new Date(now).toISOString()
      const agent = { ...MAILBOX_TARGET, by: 'agent' }
      return [{
        schemaVersion: 'mailbox/v1', id: 'th_20261107_00000006', status: 'open', cap: 8,
        between: [MAILBOX_SOURCE, MAILBOX_TARGET],
        models: { [`${MAILBOX_TARGET.tool}:${MAILBOX_TARGET.id}`]: { name: 'gpt-5.5', statedBy: 'agent' } },
        messages: [
          { n: 1, type: 'finding', from: agent, to: MAILBOX_SOURCE, body: 'The claims file shares the store lock.', state: 'delivered', at, queuedAt: at, deliveredAt: at },
          {
            n: 2, type: 'handoff', from: { ...MAILBOX_SOURCE, by: 'agent' }, to: MAILBOX_TARGET, body: 'Take the claims tests.',
            gives: { worktree: '/Users/you/Code/agnostic-ai', paths: ['internal/mailbox/claims_test.go'] },
            handoff: 'accepted', acceptedAt: at, acceptedBy: MAILBOX_TARGET, state: 'delivered', at, queuedAt: at, deliveredAt: at,
          },
          { n: 3, type: 'question', from: agent, to: MAILBOX_SOURCE, body: 'May I rename the claims helper?', state: 'held', at },
        ],
        events: [
          { at, by: 'agent', action: 'send', n: 1 },
          { at, by: 'agent', action: 'send', n: 2 },
          { at, by: 'agent', action: 'accept', n: 2 },
          { at, by: 'agent', action: 'send', n: 3 },
        ],
      }]
    },
  },
  'mailbox-warning': {
    label: 'An unreadable mailbox thread', conversations: mailboxSessions,
    mailboxWarning: 'One mailbox thread could not be read.',
  },

  mixed: { label: 'Mixed waiting and working', conversations: mixed },
  'version-main': { label: 'Build of main after a release', conversations: mixed, update: { state: 'unavailable', current: '0.106.0', devBuild: 'dev-4804ee2' } },
  'version-dev': { label: 'Development build', conversations: mixed, update: { state: 'unavailable' } },
  'update-available': { label: 'A newer release for the disk image app', conversations: mixed, update: { state: 'available', version: '0.97.0', current: '0.96.0' } },
  'update-copy': {
    label: 'A newer release a terminal install updates with a command',
    conversations: mixed,
    update: { state: 'available', version: '0.97.0', current: '0.96.0', manual: true, command: 'agnostic-ai upgrade' },
  },
  'update-npm-copy': {
    label: 'A newer release for an npm install with a known prefix',
    conversations: mixed,
    update: { state: 'available', version: '0.97.0', current: '0.96.0', terminal: true, manual: true, command: "'/tmp/npm prefix A/lib/node_modules/@agnostic-ai/darwin-arm64/agnostic-ai' upgrade" },
  },
  'update-npm-copy-windows': {
    label: 'A verified npm install on Windows',
    conversations: mixed,
    update: { state: 'available', version: '0.97.0', current: '0.96.0', terminal: true, manual: true, command: String.raw`& 'C:\npm prefix A\agnostic-ai.exe' upgrade`, commandShell: 'PowerShell' },
  },
  'update-npm-manual': {
    label: 'A newer release for an npm install with an unknown prefix',
    conversations: mixed,
    update: { state: 'available', version: '0.97.0', current: '0.96.0', terminal: true, manual: true },
  },
  'update-npm-check-again': {
    label: 'An npm update that could have moved its CLI',
    conversations: mixed,
    update: { state: 'failed', version: '0.97.0', current: '0.96.0', terminal: true, manual: true, reason: 'the CLI was upgraded, but the companion update failed', log: '/Users/you/Library/Application Support/agnostic-ai/companion-update.log' },
  },
  'update-failed-terminal': {
    label: 'A terminal install whose package manager could not run',
    conversations: mixed,
    update: { state: 'failed', version: '0.97.0', current: '0.96.0', reason: 'the package manager could not run from the companion', log: '/Users/you/Library/Application Support/agnostic-ai/companion-update.log', command: 'agnostic-ai upgrade' },
  },
  'update-older-cli': {
    label: 'A separate command line tool older than the disk image app',
    conversations: mixed,
    update: { state: 'idle', current: '0.96.0', olderCLI: { path: '/opt/homebrew/bin/agnostic-ai', version: '0.95.0', command: "'/opt/homebrew/bin/agnostic-ai' upgrade" } },
  },
  'update-failed': {
    label: 'An update that failed its checksum',
    conversations: mixed,
    update: { state: 'failed', version: '0.97.0', current: '0.96.0', reason: 'the download did not match its checksum', log: '/Users/you/Library/Application Support/agnostic-ai/companion-update.log' },
  },
  empty: { label: 'Empty inbox', conversations: () => [] },
  many: { label: 'Many sessions', conversations: many },
  'long-names': { label: 'Long names', conversations: longNames },
  'duplicate-projects': { label: 'Duplicate project names', conversations: duplicateProjects },
  'cloud-failure': {
    label: 'Cloud failure',
    conversations: (now) => mixed(now).filter((row) => row.app !== 'cloud'),
    cloudNote: 'Claude Code cloud sessions could not be read: the sign-in expired.',
  },
  'rename-failure': {
    label: 'Rename failure',
    conversations: mixed,
    renameProblem: 'agnostic-ai could not save the name: the marks file is read-only.',
  },
  'needs-you': { label: 'Four chats that need you, one in the cloud', conversations: needsYou },
  'stuck-shells': { label: 'Forgotten shells on waiting and working Claude Code chats', conversations: stuckShells },
  'needs-reasons': { label: 'Each reason a row needs you, with two shells that share a long command start', conversations: needsReasons },
  nested: { label: 'Chats started from other chats', conversations: nested },
  approvals: { label: 'Chats waiting for an approval or an answer', conversations: approvals },
  'companion-approve': { label: 'Requests held for Approve and Deny in the companion', conversations: companionApprove },
  'cpu-usage': { label: 'CPU use across three working sessions', conversations: cpuSessions, cpu: CPU_USAGE },
  'cpu-usage-claims': {
    label: 'CPU use while file claims are visible',
    conversations: cpuSessions,
    cpu: CPU_USAGE,
    mailboxClaims: workClaim,
  },
  'tokens-today': { label: 'Tokens used today on three sessions, with no CPU reading', conversations: tokenSessions, tokens: TOKENS_TOTAL },
  'tokens-today-claims': {
    label: 'Tokens used today on a working row that also shows CPU, a working time and a file claim',
    conversations: (now) => tokenSessions(now).map((row) => row.id === 'work-1'
      ? { ...row, activity: 'working', workingSince: new Date(now - MINUTE).toISOString(), cpuPercent: 180, cpuAgentPercent: 12 }
      : row),
    cpu: CPU_USAGE,
    tokens: TOKENS_TOTAL,
    mailboxClaims: workClaim,
  },
  'working-times': {
    label: 'Working sessions with and without a known turn start',
    conversations: (now) => [
      {
        ...conversation(now, 'claude', 'timed-chat', 'Refactor the search index', 'working', { minutesAgo: 0, folder: LONG_WORKING_FOLDER }),
        activity: 'working',
        workingSince: new Date(now - MINUTE / 2).toISOString(),
        helpers: [{
          tool: 'claude', id: 'timed-helper', title: 'Find tokenizer call sites', kind: 'Explore', state: 'working',
          updatedAt: new Date(now).toISOString(), workingSince: new Date(now - MINUTE / 4).toISOString(),
        }],
      },
      {
        ...conversation(now, 'codex', 'untimed-chat', 'Review the search index', 'working'),
        activity: 'working',
      },
    ],
    mailboxClaims: (now) => [{
      owner: { tool: 'claude', id: 'timed-chat' }, worktree: LONG_WORKING_FOLDER, paths: ['src/index.go'],
      since: new Date(now).toISOString(), by: 'human',
    }],
  },
  'edits-override': { label: 'Supervised by default with an Auto-accept edits project override', conversations: autoApprovals, homeMode: 'ask', approvalsMode: 'edits' },
  'approval-override': { label: 'Supervised by default with an Auto-approve project override', conversations: autoApprovals, homeMode: 'ask', approvalsMode: 'yolo' },
  'auto-approvals': { label: 'Approvals in yolo: approved for you, always asks, and a tool approvals do not reach', conversations: autoApprovals, approvalsMode: 'yolo' },
  shared: { label: 'A local chat also open on claude.ai', conversations: shared },
  workers: {
    label: 'Native sub-agents: three working, two while waiting, unknown',
    conversations: (now) => [
      { ...conversation(now, 'claude', 'workers-1', 'Build the companion', 'working'), activity: 'working', workingSubagents: 3 },
      { ...conversation(now, 'codex', 'workers-2', 'Review the implementation', 'blocked'), workingSubagents: 2 },
      { ...conversation(now, 'claude', 'workers-idle', 'Idle parent with a worker', 'working'), activity: 'idle', workingSubagents: 1 },
      { ...conversation(now, 'codex', 'workers-wait-read', 'Waiting parent already read', 'working'), activity: 'waiting', workingSubagents: 1 },
      { ...conversation(now, 'codex', 'workers-codex-done', 'Codex parent after its turn', 'working'), workingSubagents: 1 },
      conversation(now, 'claude', 'workers-unknown', 'Activity not available', 'working'),
    ],
  },
  helpers: {
    label: 'Working subagents under their chat, Claude Code and Codex; a chat whose subagents all finished shows none',
    conversations: (now) => {
      /** @type {(tool: PreviewHelper['tool'], id: string, title: string, minutesAgo: number, kind?: string, state?: PreviewHelper['state']) => PreviewHelper} */
      const helper = (tool, id, title, minutesAgo, kind, state = 'working') => ({ tool, id, title, ...(kind ? { kind } : {}), state, updatedAt: new Date(now - minutesAgo * MINUTE).toISOString() })
      return [
        {
          ...conversation(now, 'claude', 'helpers-1', 'Rename chats', 'working', { minutesAgo: 0, reply: 'All four Codex reviews are running.' }),
          workingSubagents: 4,
          helpers: [
            helper('codex', 'run-3511', 'Review #3511: local app chats', 2),
            { ...helper('claude', 'agent-explore', 'Find rename call sites', 1, 'Explore'), reply: 'Twelve call sites so far, most in internal/cli.' },
            helper('claude', 'agent-size', 'Size budget check', 1, 'general-purpose'),
            helper('codex', 'run-3512', 'Review #3512: rename in each app', 4),
            helper('claude', 'agent-plan', 'Helper rows design', 6, 'Plan'),
            helper('codex', 'run-3513', 'Review #3513: working orbits', 9),
            helper('claude', 'agent-old', '', 30, 'general-purpose'),
          ],
        },
        {
          // The server sends only working subagents; a finished one that still came is not shown.
          ...conversation(now, 'codex', 'helpers-2', 'Plan the migration', 'active', { minutesAgo: 20 }),
          workingSubagents: 0,
          helpers: [helper('codex', 'sub-1', 'Aquinas', 25, 'explorer', 'finished')],
        },
      ]
    },
  },
  'helper-waiting': {
    label: 'A subagent that ended its turn and waits on its own background shell, beside one that works',
    conversations: (now) => {
      /** @type {(id: string, title: string, minutesAgo: number, state: PreviewHelper['state'], extra?: Pick<PreviewHelper, 'kind' | 'reply'>) => PreviewHelper} */
      const helper = (id, title, minutesAgo, state, extra = {}) => ({ tool: 'claude', id, title, state, updatedAt: new Date(now - minutesAgo * MINUTE).toISOString(), ...extra })
      return [
        {
          ...conversation(now, 'claude', 'waiting-1', 'Fix the outside link', 'working', { minutesAgo: 0 }),
          // The waiting subagent is listed and not counted as working.
          workingSubagents: 1,
          helpers: [
            helper('agent-review', 'Review the diff', 1, 'working', { kind: 'reviewer' }),
            helper('agent-gate', 'Run the full gate', 4, 'waiting', { kind: 'general-purpose', reply: 'The full gate is running.' }),
          ],
        },
        {
          // Nothing works here: the chat's turn ended and its only subagent waits.
          ...conversation(now, 'claude', 'waiting-2', 'Cut the release', 'active', { minutesAgo: 3 }),
          workingSubagents: 0,
          helpers: [helper('agent-ci', 'Watch the CI run', 3, 'waiting', { kind: 'general-purpose' })],
        },
      ]
    },
  },
  'subagent-tree': {
    label: 'Teammates and subagents as a tree: a pane teammate, a teammate with three levels under it, and a lost parent',
    conversations: (now) => {
      /** @type {(id: string, title: string, minutesAgo: number, extra?: Pick<PreviewHelper, 'kind' | 'reach' | 'parentId' | 'parentName'>) => PreviewHelper} */
      const helper = (id, title, minutesAgo, extra = {}) => ({ tool: 'claude', id, title, state: 'working', updatedAt: new Date(now - minutesAgo * MINUTE).toISOString(), ...extra })
      return [
        {
          ...conversation(now, 'claude', 'tree-1', 'Ship the subagent tree', 'working', { minutesAgo: 0 }),
          workingSubagents: 6,
          helpers: [
            helper('echo@session-tree', 'echo', 1, { kind: 'general-purpose', reach: 'pane' }),
            helper('areviewer-1', 'Review the diff', 2, { kind: 'reviewer', reach: 'rows' }),
            helper('agrep-1', 'Find call sites', 3, { kind: 'Explore', parentId: 'areviewer-1', reach: 'nested', parentName: 'reviewer' }),
            helper('aread-1', 'Read the open path', 4, { kind: 'Explore', parentId: 'agrep-1', reach: 'nested', parentName: 'Find call sites' }),
            helper('acheck-1', 'Check one file', 5, { parentId: 'aread-1', reach: 'nested', parentName: 'Read the open path' }),
            helper('alost-1', 'Started by a finished subagent', 6, { parentId: 'agone', reach: 'nested', parentName: 'gone' }),
          ],
        },
      ]
    },
  },
  'needs-you-mark-failure': {
    label: 'Mark all as read failure',
    conversations: needsYou,
    markProblem: 'agnostic-ai could not save the mark: the marks file is read-only.',
  },
  pins: {
    label: 'Pinned local and cloud chats, including one from an older page',
    weekPages: true,
    conversations: (now) => [
      { ...conversation(now, 'codex', 'pin-waits', 'Fix the Windows smoke job', 'unread', { pinnedAt: new Date(now - MINUTE).toISOString() }), unread: true },
      conversation(now, 'claude', 'pin-child', 'Check the release notes', 'active', { parent: { tool: 'claude', id: 'pin-release' } }),
      conversation(now, 'claude', 'pin-new', 'Draft the next release', 'active'),
      conversation(now, 'claude', 'pin-online', 'Review the hosted rollout', 'active', { app: 'cloud', pinnedAt: new Date(now - 2 * MINUTE).toISOString() }),
      conversation(now, 'claude', 'pin-release', 'Cut the 1.0 release', 'dormant', { minutesAgo: 35 * 24 * 60, pinnedAt: new Date(now - 3 * MINUTE).toISOString() }),
      conversation(now, 'claude', 'pin-later-page', 'Read the old archive', 'dormant', { minutesAgo: 21 * 24 * 60 }),
    ],
  },
  'mark-failure': {
    label: 'Archive and hide failure',
    conversations: mixed,
    markProblem: 'agnostic-ai could not save the mark: the marks file is read-only.',
  },
  archived: { label: 'Archived chats to delete', conversations: archived },
  completions: {
    label: 'Completed chats in a terminal and the cloud, and one archived in its app',
    conversations: (now) => [
      conversation(now, 'claude', 'recent-complete', 'Check the new config', 'completed'),
      conversation(now, 'claude', 'closed-complete', 'Finish the install', 'completed'),
      conversation(now, 'claude', 'cloud-complete', 'Draft the release guide', 'completed', { app: 'cloud', minutesAgo: 3 * 24 * 60 }),
      { ...conversation(now, 'claude', 'app-archive', 'Review next week', 'dormant', { app: 'cloud' }), completedAt: new Date(now).toISOString() },
    ],
    knownClosed: ['closed-complete'],
    appArchived: ['app-archive'],
  },
  'archived-shared': {
    label: 'An archived chat that was also on claude.ai, so its menu offers both the page and delete',
    conversations: (now) => [...archived(now), conversation(now, 'claude', 'done-rc', 'Ship the retry queue', 'completed', { minutesAgo: 2 * 24 * 60, shared: 'cse_done', live: false })],
  },
  'one-terminal': {
    label: 'One chat runs in a Ghostty tab, so pick mode starts on it',
    conversations: (now) => mixed(now).map(/** @returns {InboxConversation} */ (row) => (row.id === 'active-2' ? { ...row, live: true, open: { ...row.open, kind: 'focus', label: 'Switch to Ghostty' } } : row)),
  },
  'one-terminal-markdown': {
    label: 'A copied web page and one chat in a Ghostty tab, so the send shortcut sends Markdown straight there',
    conversations: (now) => FIXTURES['one-terminal'].conversations(now),
    clipboard: 'Release notes\nFixed two bugs in the parser.\nSee the migration guide.',
    clipboardMarkdown: true,
  },
  'two-terminals': {
    label: 'Two chats run in Ghostty tabs, so the send shortcut asks which',
    conversations: (now) =>
      mixed(now).map(/** @returns {InboxConversation} */ (row) => (row.id === 'active-2' || row.id === 'work-1' ? { ...row, live: true, open: { ...row.open, kind: 'focus', label: 'Switch to Ghostty' } } : row)),
  },
  'prompt-chats': {
    label: 'Three idle Ghostty chats ready for a prompt, one working and one waiting for approval',
    conversations: (now) => {
      const ready = [
        conversation(now, 'codex', 'notes', 'Draft the release notes', 'unread', { live: true }),
        conversation(now, 'claude', 'sync', 'Plan the sync dry run', 'active', { live: true }),
        conversation(now, 'codex', 'login', 'Fix the login redirect', 'active', { live: true, folder: '/Users/you/Code/shop' }),
      ]
      return [
        ...ready.map(/** @returns {InboxConversation} */ (row) => ({
          ...row,
          promptReady: true,
          activity: row.tool === 'claude' ? 'idle' : undefined,
          open: { ...row.open, label: 'Switch to Ghostty' },
        })),
        ...mixed(now).filter((row) => row.state === 'blocked' || row.state === 'working')
          .map(row => ({ ...row, promptReady: row.state === 'working' })),
      ]
    },
  },
  'empty-clipboard': { label: 'Nothing copied, so pick mode does not open', conversations: mixed, clipboard: '' },
  'markdown-clipboard': {
    label: 'A copied web page that goes as Markdown',
    conversations: mixed,
    clipboard: 'Release notes\nFixed two bugs in the parser.\nSee the migration guide.',
    clipboardMarkdown: true,
  },
  'long-clipboard': {
    label: 'A long copied page to send',
    conversations: mixed,
    clipboard: Array.from({ length: 40 }, (_, at) => `Line ${at + 1} of the copied page, with enough words to wrap the banner.`).join('\n'),
  },
  'delete-failure': {
    label: 'Delete failure',
    conversations: archived,
    deleteProblem:
      'Deleted 1 of 4 locations, then stopped: permission denied. Still on disk: /Users/you/.claude/file-history/done-2, /Users/you/.claude/projects/-Users-you-Code-agnostic-ai/done-2.jsonl. Its marks were kept.',
  },
  'delete-note': {
    label: 'Deleted, with something left to tidy',
    conversations: archived,
    deleteNote: 'Its marks could not be removed: the marks file is read-only.',
  },
  'send-failure': {
    label: 'Send failure',
    conversations: mixed,
    sendProblem: 'agnostic-ai serve did not answer in time.',
  },
  'switch-failure': {
    label: 'Send that neither typed nor switched',
    conversations: mixed,
    unsent: 'Cursor runs in an app that cannot be brought forward. The text is on the clipboard: paste it with Cmd+V.',
  },
  'open-failure': {
    label: 'Open failure',
    conversations: mixed,
    openProblem: 'Codex runs in an app that cannot be brought forward. Open it from the Codex app.',
  },
  'resume-failure': {
    label: 'Resume failure with a command',
    conversations: mixed,
    openProblem: 'macOS blocked opening Terminal. Allow Agnostic Companion to control Terminal in System Settings, or run this command yourself.',
    openCommand: "cd '/Users/you/Code/agnostic-ai' && claude --resume active-2",
  },
  'list-failure': {
    label: 'List cannot be read',
    conversations: mixed,
    listProblem: 'agnostic-ai serve stopped before it listened: address already in use. Trying again.',
  },
  'long-list-failure': {
    label: 'List cannot be read, with a long error',
    conversations: mixed,
    listProblem: Array.from(
      { length: 8 },
      (_, at) => `could not read /Users/you/Library/Application Support/agnostic-ai/conversations/claude/projects/-Users-you-Code-agnostic-ai-worktrees-companion-panel-keyboard-notices/3f9c2a7e-5b1d-4c8e-9a6f-2d7b8e1c4f0${at}.jsonl: permission denied`,
    ).join('\n'),
  },
  'version-note': {
    label: 'Version mismatch',
    conversations: mixed,
    update: { state: 'unavailable', current: '0.80.0' },
    note: 'This companion was built for agnostic-ai 0.80.0 and 0.81.0 is installed. Run this in a terminal to update the companion.',
    noteCommand: 'agnostic-ai companion install',
  },
  'version-note-prerelease': {
    label: 'Version mismatch between two pre-releases',
    conversations: mixed,
    update: { state: 'unavailable', current: '0.104.0-rc.10' },
    note: 'This companion was built for agnostic-ai 0.104.0-rc.10 and 0.104.0-rc.11 is installed. Run this in a terminal to update the companion.',
    noteCommand: 'agnostic-ai companion install',
  },
  'slow-search': {
    label: 'Slow search for "release"',
    conversations: mixed,
    slowQueries: { release: 1500 },
  },
  'paged-search': {
    label: 'Search answers two matches per page, each 0.6 seconds later',
    conversations: mixed,
    // The list has read only these; the others are older than the weeks it reads.
    loaded: ['work-1', 'waits-1'],
    searchPages: { size: 2, ms: 600 },
  },
  'paged-search-loaded': {
    label: 'The same paged search, with every match already in the list',
    conversations: mixed,
    searchPages: { size: 2, ms: 600 },
  },
  'slow-reread': {
    label: 'A mark answers 2.5 seconds later, with the list read after it',
    conversations: mixed,
    rereadMs: 2500,
  },
  'marks-ignored': {
    label: 'The list read after a mark still shows the chat where it was',
    conversations: mixed,
    marksIgnored: true,
  },
  'slow-open': {
    label: 'Open the server is slow to answer',
    conversations: mixed,
    openPending: true,
  },
  'late-open-failure': {
    label: 'Open that fails after the server was slow to answer, once /dev/settle-late-opens',
    conversations: archived,
    openPending: true,
    lateOpenProblem: 'macOS blocked opening Terminal. Allow Agnostic Companion to control Terminal in System Settings, or run this command yourself.',
    openCommand: "cd '/Users/you/Code/agnostic-ai' && claude --resume done-2",
  },
  'held-late-open-failure': {
    label: 'Open of "Tidy the old branches" held until /dev/release-opens, then still opening, then failing',
    conversations: archived,
    openPending: true,
    heldOpens: ['done-2'],
    lateOpenProblem: 'macOS blocked opening Terminal. Allow Agnostic Companion to control Terminal in System Settings, or run this command yourself.',
    openCommand: "cd '/Users/you/Code/agnostic-ai' && claude --resume done-2",
  },
  'held-open-failure': {
    label: 'Open failure for "Plan the sync dry run", held until /dev/release-opens',
    conversations: mixed,
    openProblem: 'macOS blocked opening Terminal. Allow Agnostic Companion to control Terminal in System Settings, or run this command yourself.',
    openCommand: "cd '/Users/you/Code/agnostic-ai' && claude --resume active-2",
    heldOpens: ['active-2'],
  },
  'closed-unread': {
    label: 'A terminal chat that closed with an unread reply, under a folded Archived, and one resumed by hand with one',
    conversations: (now) => [
      { ...conversation(now, 'claude', 'active-6', 'Write the migration guide', 'active', { minutesAgo: 30, live: true }), unread: true },
      { ...conversation(now, 'claude', 'closed-1', 'Port the billing job', 'dormant', { minutesAgo: 9 * 24 * 60, reply: 'The job now runs on the new queue.' }), unread: true },
      conversation(now, 'claude', 'old-4', 'Sketch the pricing page', 'dormant', { folder: '/Users/you/Code/site', minutesAgo: 12 * 24 * 60 }),
    ],
  },
}

/**
 * A conversation that arrives while the list shows, for refresh tests.
 * @param {number} now
 */
export function arrival(now) {
  return conversation(now, 'claude', 'arrived-1', 'Answer the review comments', 'unread', { minutesAgo: 0 })
}

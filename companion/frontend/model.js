// What the list shows, worked out from the rows the shell sends. No DOM here.

export { claimConflictOf, runsOnOf, shortModelOf } from './session-list.mjs'
import { approvalLabelsOf, attentionRows, compactAge, GROUP_ORDER, groupOf, groupRows, HELPER_WAITING_LABEL, HELPERS_SHOWN, keyOf, listedHelpersOf, needsPersonOf, needsReason, pinnedOf, PLAIN_KINDS, quietAgeOf, runsOnOf, stateGroupOf, TOOL_LABELS } from './session-list.mjs'

export { HELPERS_SHOWN, keyOf, needsPersonOf, pinnedOf, listedHelpersOf }

const GROUP_TITLES = {
  pinned: 'Pinned',
  'needs-you': 'Needs you',
  working: 'Working',
  active: 'Active',
  archived: 'Archived',
}

const groupHeader = (id) => ({ id, title: GROUP_TITLES[id], startsFolded: id === 'archived' })

export const GROUPS = GROUP_ORDER.map(groupHeader)

/** Where conversations run, as the switch beside the search offers them. */
export const PLACES = [
  { id: 'all', label: 'All', title: 'Every conversation' },
  { id: 'local', label: 'Local', title: 'Conversations on this machine' },
  { id: 'cloud', label: 'Cloud', title: 'Conversations that run in a tool\'s cloud' },
]

/** The apps whose conversations live online, not on this machine: a tool's cloud and plain chats. */
const ONLINE_APPS = new Set(['cloud', 'chat'])

/** Whether a conversation runs in `place`. */
const IN_PLACE = {
  all: () => true,
  local: (conversation) => !ONLINE_APPS.has(conversation.app),
  cloud: (conversation) => ONLINE_APPS.has(conversation.app) || conversation.cloud !== undefined,
}

/**
 * The view narrowed to one place: its rows, how many of them need the
 * person and, in a search, how many match. `all` is the view as it came,
 * with the server's own counts, which also cover weeks the list has not read.
 */
export function viewIn(view, place) {
  if (place === 'all') return view
  const conversations = view.conversations.filter(IN_PLACE[place])
  const narrowed = { ...view, conversations, needsYou: conversations.filter(needsPersonOf).length }
  if (view.matches !== undefined) narrowed.matches = conversations.length
  return narrowed
}

const TYPED_SHELL = /^\s*<bash-input>([\s\S]*?)(?:<\/bash-input>\s*)?$/
const asShown = (text = '') => text.replace(TYPED_SHELL, '! $1')

/** Whether a row shows every word of a search, read from the fields the server reads: searchText in internal/conversations/text.go. */
export function matchesSearch({ title, folder, branch, prompt, reply, tool, app }, query) {
  const text = [asShown(title), folder, branch, asShown(prompt), reply, TOOL_LABELS[tool], app].join('\n').toLowerCase()
  return query.toLowerCase().split(/\s+/).every((word) => text.includes(word))
}

/** A pull request or a branch: the server looks for it in whole messages, by rules of its own (internal/conversations/work_search.go). */
const WORK_SEARCH = /^(?:https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/pull\/[1-9]\d*(?:[/?#]\S*)?|[\w.-]+\/[\w.-]+#[1-9]\d*|branch:\S+)$/i

/** The loaded rows that answer a search the server is still asked. They carry no reason and no count: those come with its answer. */
export function searchedIn({ matches, ...view }, query) {
  const conversations = view.conversations.filter((conversation) => !WORK_SEARCH.test(query) && matchesSearch(conversation, query))
    .map(({ searchMatch, ...conversation }) => conversation)
  return { ...view, conversations, needsYou: conversations.filter(needsPersonOf).length }
}

/** The agent's latest reply as the server sent it, or '' when it sent none. */
export function replyOf(conversation) {
  return typeof conversation.reply === 'string' ? conversation.reply.trim() : ''
}

/** The title a row shows; a chat whose tool gave none, or whose title may hold a credential, gets a neutral label. */
export function titleOf(conversation) {
  return conversation.title === '' ? 'Untitled conversation' : conversation.title
}

/** A typed name as one line, or undefined when nothing but spaces was typed. The server makes the other checks. */
export function nameOf(typed) {
  const name = typed.split(/\s+/).filter((word) => word !== '').join(' ')
  return name === '' ? undefined : name
}

/**
 * What Enter does with a typed name: `{ keep: true }` when it is the title the row already shows,
 * which may be cut short, so nothing is sent; `{ empty: true }` when nothing was typed; otherwise `{ title }`.
 */
export function renameOf(draft, shown) {
  const title = nameOf(draft)
  if (title === undefined) return { empty: true }
  if (title === shown) return { keep: true }
  return { title }
}

/** Whether a key press only confirms an input method's candidate, such as a Japanese conversion. */
export function confirmsCandidate(press) {
  return press.isComposing === true || press.keyCode === 229
}

export function escapeTarget({ quitConfirmOpen, updateConfirmOpen, deleteConfirmOpen, stopShellOpen, stopSessionOpen, rowMenuOpen, renaming, settingsOpen, picking, mailboxOpen, errorOpen, searching }) {
  if (quitConfirmOpen) return 'quit-confirm'
  if (updateConfirmOpen) return 'update-confirm'
  if (deleteConfirmOpen) return 'delete-confirm'
  if (stopShellOpen) return 'stop-shell'
  if (stopSessionOpen) return 'stop-session'
  if (rowMenuOpen) return 'row-menu'
  if (renaming) return 'rename'
  if (settingsOpen) return 'settings'
  if (picking) return 'pick'
  if (mailboxOpen) return 'mailbox'
  if (errorOpen) return 'error'
  if (searching) return 'search'
  return 'panel'
}

/** What pick mode says when the clipboard holds no text. */
export const NOTHING_TO_SEND = 'Nothing to send: copy some text first.'

/** What pick mode says when the clipboard could not be read. */
export function unreadableClipOf(error) {
  return `Could not read the copied text. ${error.message}`
}

/** The clipboard as pick mode uses it, or undefined when it holds no text to send, such as only an image or a file. */
export function pickableClip(clip) {
  return clip && clip.words > 0 && typeof clip.hash === 'string' && clip.hash !== '' ? clip : undefined
}

/** The pick banner's title: what a click or Enter does. Only the server knows whether copied HTML goes as Markdown, and its reply says so. */
export function pickTitleOf(clip) {
  const words = clip.words === 1 ? 'this word' : `these ${clip.words} words`
  return `Click a chat or press Enter to paste ${words} there`
}

/** The first words of the copied text, for the chip that flies into the picked row. */
export function chipTextOf(clip, words = 4) {
  const all = clip.preview.split(/\s+/).filter((word) => word !== '')
  return all.slice(0, words).join(' ') + (all.length > words ? '…' : '')
}

/** Whether a row can take the copied text. An archived chat cannot; the server decides the rest when it sends. */
export function takesText(conversation) {
  return stateGroupOf(conversation.state) !== 'archived'
}

/** The apps whose tabs the server can type into, as a live row's route names them: "Switch to Ghostty". */
const TYPABLE_ROUTES = new Set(['Switch to Terminal', 'Switch to Ghostty', 'Switch to iTerm', 'Switch to WezTerm', 'Switch to kitty', 'Switch to Konsole'])
/** The tools the server types into: they say when they wait for an answer. */
const TYPED_TOOLS = new Set(['claude', 'codex'])

/**
 * The rows the copied text can be typed into, in list order: live, in a Terminal, Ghostty, iTerm, WezTerm, kitty or Konsole tab, under
 * Needs you, Working or Active. Like the server, it leaves out a chat that waits for an answer, where typed text
 * could answer it, a Cursor chat, which does not say when it waits, and a working chat whose tool may drop typed text:
 * only Claude Code keeps it.
 * Other rows can still be picked; the server then switches to them to paste by hand.
 */
export function typableRows(conversations) {
  return conversations.filter((conversation) => {
    if (conversation.live !== true || conversation.open?.kind !== 'focus' || !TYPABLE_ROUTES.has(conversation.open.label) || !takesText(conversation)) return false
    if (!TYPED_TOOLS.has(conversation.tool) || conversation.state === 'blocked' || conversation.activity === 'waiting') return false
    const working = conversation.state === 'working' || conversation.activity === 'working'
    return !working || conversation.tool === 'claude'
  })
}

/**
 * The row the send shortcut sends to without asking: the only one the text can be typed into, else undefined.
 * With `shown`, the keys of the rows on screen, a row hidden in a folded group is not sent to.
 */
export function straightSendOf(conversations, shown) {
  const rows = typableRows(conversations)
  if (rows.length !== 1) return undefined
  return shown === undefined || shown.includes(keyOf(rows[0])) ? rows[0] : undefined
}

/** The pick banner's title during a straight send: "Sending to Plan the sync dry run". */
export function sendingTitleOf(conversation) {
  return `Sending to ${titleOf(conversation)}`
}

/** The view pick mode shows: only the rows that can take the text, so no Archived, counted again for the foot. */
export function pickViewOf(view) {
  const conversations = view.conversations.filter(takesText)
  const offered = { ...view, conversations, needsYou: conversations.filter(needsPersonOf).length }
  if (view.matches !== undefined) offered.matches = conversations.length
  return offered
}

/** The row pick mode selects among `keys`: the selected one while offered, else the first in `typable`, else the first. */
export function pickKeyOf(keys, typable, active) {
  if (keys.includes(active)) return active
  return keys.find((key) => typable.includes(key)) ?? keys[0]
}

/** Cmd+Shift+V, or Ctrl+Shift+V off a Mac: enters or leaves pick mode while the list is open. */
export function togglesPick(press, isMac) {
  const command = isMac ? press.metaKey === true && !press.ctrlKey : press.ctrlKey === true && !press.metaKey
  return command && press.shiftKey === true && !press.altKey && press.code === 'KeyV' && !press.repeat
}

export function startsShortcutHelp(event, { listFocused = false, editable = false, blocked = false, search = '' } = {}) {
  return event.key === '?' && !event.repeat && !event.metaKey && !event.ctrlKey && !event.altKey && !confirmsCandidate(event) && listFocused && !editable && !blocked && search === ''
}

export function shortcutHelpRowsOf(rows, isMac) {
  return rows.map((row) => ({ ...row, keys: row.id === 'paste' ? keycapsOf(isMac ? 'Cmd+Shift+V' : 'Ctrl+Shift+V', isMac) : row.keys }))
}

/** How many rows a key moves the list's selection. Home and End alone keep moving the caret in the search field. */
export function listStepOf(event, pageRows) {
  if (event.metaKey && event.key === 'ArrowDown') return Infinity
  if (event.metaKey && event.key === 'ArrowUp') return -Infinity
  if (event.ctrlKey && event.key === 'End') return Infinity
  if (event.ctrlKey && event.key === 'Home') return -Infinity
  if (event.key === 'PageDown') return pageRows()
  if (event.key === 'PageUp') return -pageRows()
  return { ArrowDown: 1, ArrowUp: -1 }[event.key]
}

/** F2 on the selected row starts a rename, as in a file manager. */
export function startsRename(event) {
  return event.key === 'F2' && !event.repeat && !event.metaKey && !event.ctrlKey && !event.altKey && !event.shiftKey
}

/** Kinds the server says it cannot rename yet. */
const NOT_RENAMABLE = { claude: ['chat', 'cowork'], codex: ['cloud'] }

/** Whether the list offers a rename: by a click on the name, F2 or the row menu. */
export function renames(conversation) {
  return !NOT_RENAMABLE[conversation.tool]?.includes(conversation.app)
}

/** What a failed open leaves on screen: the reason, and the command to resume by hand only when the server sent one. */
export function openFailureOf(reply) {
  if (reply.opened) return undefined
  return reply.command ? { message: reply.message, command: reply.command } : { message: reply.message }
}

/**
 * A late open's notice names the chat if known. `late` keeps it on screen when sending copied text.
 * The dismissed ID stops a reply already on its way from showing the notice again.
 */
export function lateOpenNoticeOf(reply, dismissed) {
  if (reply.id === dismissed) return undefined
  const message = reply.title ? reply.title + ': ' + reply.message : reply.message
  const shown = { message, late: true, id: reply.id }
  if (reply.guessed === true) return { ...shown, about: NOTICES.guessedTab }
  if (reply.command) shown.command = reply.command
  if (reply.reached === 'parent') return { ...shown, about: NOTICES.subagent }
  return shown
}

/**
 * What the notice card can be about. `label` names it for a screen reader. `tone` is `error` when something
 * the person asked for did not happen, and `info` when it happened and a detail is left to say.
 */
export const NOTICES = {
  notOpened: { label: 'Why it did not open', tone: 'error' },
  textChanged: { label: 'Why nothing was sent', tone: 'error' },
  notTyped: { label: 'Why nothing was typed', tone: 'error' },
  pasteByHand: { label: 'What to do with the copied text', tone: 'info' },
  cannotDelete: { label: 'Why it cannot be deleted', tone: 'error' },
  notDeleted: { label: 'Why it was not deleted', tone: 'error' },
  notTidied: { label: 'What was not tidied', tone: 'info' },
  shellNotStopped: { label: 'Why the shell could not be stopped', tone: 'error' },
  shellProcessesLeft: { label: 'Processes still running', tone: 'info' },
  sessionNotStopped: { label: 'Why the chat could not be stopped', tone: 'error' },
  subagent: { label: 'How to reach the subagent', tone: 'info' },
  guessedTab: { label: 'Possible Codex tab', tone: 'info' },
}

/** How a screen reader takes a message of this tone: an error at once, anything else when it is free. */
export function roleOfTone(tone) {
  return tone === 'error' ? 'alert' : 'status'
}

/** How the server ends its answer when it brought the conversation forward for a paste by hand; see pasteByHand in send.go. */
export const SWITCHED_TO_PASTE = 'Switched to it. Paste with Cmd+V.'

/**
 * The notice for a send that typed nothing, from what the server said. Switched to the conversation, the person
 * only has to paste. Any other answer is an error, and so is one this sentence no longer matches.
 */
export function unsentNoticeOf(message) {
  return typeof message === 'string' && message.endsWith(SWITCHED_TO_PASTE) ? NOTICES.pasteByHand : NOTICES.notTyped
}

export function grouped(conversations) {
  return groupRows(conversations).map(({ id, rows, under }) => ({ ...groupHeader(id), rows, under }))
}

/**
 * What the circle counts, from the rows the list shows under Needs you: the rows that wait for the person to act, the
 * unread replies, and the icon of the waits: a lock when one waits on a permission or a question, else a terminal.
 */
export function waitingOf(view) {
  const conflicted = (conversation) => conversation.claimConflicts?.length > 0
  const waits = view.conversations.filter((conversation) => conversation.state === 'blocked' || conflicted(conversation))
  const unread = view.conversations.filter((conversation) => conversation.state === 'unread' && !conflicted(conversation)).length
  const icon = waits.some((conversation) => conflicted(conversation) || conversation.waiting?.for !== 'shell') ? 'lock' : 'terminal'
  return { blocked: waits.length, unread, icon }
}

/** A circle click keeps the usual urgency order across pinned and other waiting chats. */
export function firstWaitingOf(view) {
  const { rows } = attentionRows((view?.conversations ?? []).filter(needsPersonOf))
  return rows.length > 0 ? keyOf(rows[0]) : undefined
}

/** What the circle tells a screen reader, such as "Conversations: 2 waiting for you, 4 unread". */
export function circleLabelOf({ blocked, unread }) {
  const counts = []
  if (blocked > 0) counts.push(`${blocked} waiting for you`)
  if (unread > 0) counts.push(`${unread} unread`)
  return 'Conversations: ' + (counts.length === 0 ? 'none needs you' : counts.join(', '))
}

/** What a nested row tells a screen reader about the row it sits under. */
export function startedFromOf(parent) {
  return 'Started from ' + titleOf(parent)
}

/**
 * Whether a row shown under Needs you, or one with an unread marker, may still be marked read: the latest
 * list holds it unchanged and still needing the person or still unread. A row that got a new message since it was drawn holds something
 * the person has not seen, so it stays. So does a row the latest list does not hold, or no list:
 * a new message can take a row out of a search, so what is missing may be what changed.
 */
export function stillWaits(view, shown) {
  const key = keyOf(shown)
  const current = view?.conversations.find((conversation) => keyOf(conversation) === key)
  return current !== undefined && (stateGroupOf(current.state) === 'needs-you' || unreadMarkOf(current)) && current.updatedAt === shown.updatedAt
}

/**
 * Whether a row shown under Active may still be marked complete: the latest list holds it unchanged and still active.
 * A row that got a reply or started working since it was drawn holds something the person has not seen, so it stays.
 */
export function stillActive(view, shown) {
  const key = keyOf(shown)
  const current = view?.conversations.find((conversation) => keyOf(conversation) === key)
  return current !== undefined && current.state === 'active' && current.updatedAt === shown.updatedAt
}

/**
 * A wait the server read from silence carries `quietSince`: "No activity for 7m" says how long nothing came,
 * not that the agent asked. Undefined for any other row. The row's tooltip says it; the meta line's age already shows it.
 */
export function quietNoteOf(conversation, now) {
  if (conversation.state !== 'blocked') return undefined
  return quietAgeOf(conversation.quietSince, now)?.text
}

/**
 * The pill a row shows in place of its reply while a tool call waits for the person's approval:
 * `{ icon: 'key', label: 'Approve edit', code: 'dashboard.tsx', text }`, `{ icon: 'key', label: 'Approve Notion fetch', text }`
 * for an MCP tool, `{ icon: 'key', label: 'Approve Bash', text }` when the detail was withheld, or the lock's "Needs permission"
 * when the server could not say which call waits. `text` is the pill read as one line.
 * Undefined for a question or a wait of unknown kind: the reply line shows as it is.
 */
export function approvalOf(conversation) {
  const approval = approvalLabelsOf(conversation.waiting)
  if (!approval) return undefined
  const { kind, ...copy } = approval
  return { icon: kind === 'unknown' ? 'lock' : 'key', ...copy }
}

/**
 * The request the approvals hook holds for the companion on this row, oldest first, as
 * `{ id, digest, blocks: [{ label, text }], more, inTerminal }`. `blocks` show the request as the hook read it, never
 * the session's own text: the command, the file and the text an edit replaces and writes, or a Codex patch. `more`
 * counts the other held requests. `inTerminal` is set on Codex, which shows its own prompt only once the hook lets go.
 * Undefined on a row that holds none or does not wait for a permission.
 */
export function pendingOf(conversation) {
  const held = conversation.approvals?.pending
  if (!Array.isArray(held) || held.length === 0 || conversation.waiting?.for !== 'permission') return undefined
  const [first] = held
  const input = first.input ?? {}
  const blocks = pendingBlocksOf(first.call, input, first.cwd)
  if (blocks.length === 0 || typeof first.id !== 'string' || typeof first.digest !== 'string') return undefined
  return { id: first.id, digest: first.digest, blocks, more: held.length - 1, inTerminal: conversation.tool === 'codex' }
}

const PENDING_VERBS = { Read: 'Read', Write: 'Write', Edit: 'Edit', MultiEdit: 'Edit' }

// Every request names the folder it runs in, where its relative paths start; one without it gets no buttons.
function pendingBlocksOf(call, input, cwd) {
  const block = (label, text) => (typeof text === 'string' && text !== '' ? [{ label, text }] : [])
  if (typeof cwd !== 'string' || cwd === '') return []
  const folder = block('In', cwd)
  if (call === 'Bash') {
    const options = shellOptionsOf(input)
    if (options === undefined || typeof input.command !== 'string' || input.command === '') return []
    return [...folder, ...block('Run', input.command), ...block('Options', options)]
  }
  if (call === 'apply_patch') return typeof input.patch === 'string' && input.patch !== '' ? [...folder, ...block('Patch', input.patch)] : []
  const verb = PENDING_VERBS[call]
  if (!verb || !input.file_path) return []
  if (input.old) return [...folder, ...block(verb, input.file_path), ...block('Replace', input.old), ...block('With', input.new)]
  return [...folder, ...block(verb, input.file_path), ...block(call === 'Write' ? 'Content' : 'New text', input.new)]
}

/** How a command runs, such as "In the background, time limit 120 s"; '' for the defaults, undefined for an option the panel cannot read. */
function shellOptionsOf(input) {
  const { background, timeout } = input
  if (background !== undefined && typeof background !== 'boolean') return undefined
  if (timeout !== undefined && !(Number.isSafeInteger(timeout) && timeout > 0)) return undefined
  const parts = []
  if (background) parts.push('In the background')
  if (timeout) parts.push(`time limit ${formatSeconds(timeout)}`)
  const text = parts.join(', ')
  return text.charAt(0).toUpperCase() + text.slice(1)
}

function formatSeconds(ms) {
  const seconds = ms / 1000
  return `${Number.isInteger(seconds) ? seconds : seconds.toFixed(1)} s`
}

/** What the panel says when an answer no longer reaches its request: the server answered 404 or 409. */
export const PENDING_CHANGED = 'This request changed. Check it again.'

/**
 * What a row says about the requests the approvals hook approved for it: "3 approved for you".
 * Undefined when it approved none. The server counts them from its decision log.
 */
export function approvedLabelOf(conversation) {
  const count = conversation.approvals?.approved ?? 0
  return count > 0 ? `${count} approved for you` : undefined
}

/**
 * Why a permission wait reached the person, such as "Always asks: publishing" or "Approvals not supported for
 * Cursor". The server words it from the always-ask rule or the reason approvals did not answer, never from
 * what the session wrote. Undefined on a row that does not wait for a permission.
 */
export function approvalReasonOf(conversation) {
  const reason = conversation.approvals?.reason
  if (typeof reason !== 'string' || reason === '' || conversation.waiting?.for !== 'permission') return undefined
  return reason
}

/**
 * The approved requests a row folds out, newest first: `{ text, time }`, where text is "Bash go test ./..."
 * or the call alone when its detail was left out.
 */
export function approvedCallsOf(conversation) {
  return (conversation.approvals?.recent ?? []).map((call) => ({
    text: call.detail ? `${call.call} ${call.detail}` : call.call,
    time: call.time,
  }))
}

/** The toggle that folds a row's approved requests out: "▸ 3 approved for you", "▾ …" while unfolded. */
export function approvedToggleOf(conversation, open) {
  const label = approvedLabelOf(conversation)
  return label === undefined ? undefined : `${open ? '▾' : '▸'} ${label}`
}

export function approvalsHeaderOf(view) {
  if (!view) return { mode: 'unknown', title: 'Permissions. Approval mode unavailable.' }
  switch (view.approvalsMode) {
    case 'yolo': return { mode: 'yolo', title: 'Permissions (Auto-approve). At least one tool or project approves calls automatically.' }
    case 'review': return { mode: 'review', title: "Permissions (Auto-review). At least one tool or project uses a reviewer." }
    case 'edits': return { mode: 'edits', title: 'Permissions (Auto-accept edits). At least one tool or project approves supported file edits automatically.' }
    default: return { mode: 'ask', title: 'Permissions (Supervised). Automatic approvals are off in agnostic-ai.' }
  }
}

/**
 * Why a row sits under Needs you, as `{ kind, text }`: a permission (the row draws its approval pill), a path conflict,
 * shells still running, a question, no activity, a wait of unknown kind, or a new reply. Undefined outside Needs you.
 * `nameOf` names the other session of a conflict. Shells that are kept or `stopped` no longer count as a wait.
 * @template {import('./session-list.mjs').SessionRef} Ref
 * @template Shell
 * @param {import('./session-list.mjs').NeedsYouRow<Ref, Shell>} conversation
 * @param {number} now
 * @param {(ref: Ref) => string | undefined} [nameOf]
 * @param {(shell: Shell) => boolean} [stopped]
 */
export function needsReasonOf(conversation, now, nameOf, stopped = () => false) {
  return needsReason(conversation, now, nameOf, shellAsks(stopped))
}

/**
 * The line above a row's stuck shells that says what the orange lines are. Undefined when the row has none, when its
 * Needs you reason already says it waits on them, or when every shell is kept or `stopped`, since those lines say so.
 */
export function shellsLeadOf(conversation, now, stopped = () => false) {
  const running = askingShellsOf(conversation, stopped).length
  if (running === 0 || needsReasonOf(conversation, now, undefined, stopped)?.kind === 'shell') return undefined
  return running > 1 ? `${running} shells are still running` : 'A shell is still running'
}

/**
 * The row's tooltip, one fact a line: how it opens, its folder, how long a silent chat has said nothing,
 * the agent's reply when an approval pill takes the reply line's place, and why approvals left the wait to the person.
 */
export function rowTooltipOf(conversation, now) {
  const lines = [conversation.open.label]
  if (conversation.folder) lines.push(conversation.folder)
  const runsOn = runsOnOf(conversation)
  if (runsOn) lines.push(runsOn.full)
  const quiet = quietNoteOf(conversation, now)
  if (quiet) lines.push(quiet)
  const reply = replyOf(conversation)
  if (reply && approvalOf(conversation)) lines.push(reply)
  const reason = approvalReasonOf(conversation)
  if (reason) lines.push(reason)
  if (unreadMarkOf(conversation)) lines.push(RESUMED_UNREAD)
  return lines.join('\n')
}

/** Whether a row carries the unread marker. An archived chat has no read state, so it never does. */
export function unreadMarkOf(conversation) {
  return conversation.unread === true && stateGroupOf(conversation.state) !== 'archived'
}

/** What a group header adds for its rows with an unread marker, such as "2 unread"; undefined when none. */
export function unreadLabelOf(rows) {
  const count = rows.filter(unreadMarkOf).length
  return count > 0 ? `${count} unread` : undefined
}

/** What a resumed chat's marker says: it is open again, with a reply from before the person has not read. */
export const RESUMED_UNREAD = 'Resumed with a reply from before that you have not read'

/** Mark complete is the hover shortcut for an eligible nonarchived row. */
export function rowActionOf(conversation) {
  const group = groupOf(conversation)
  if ((group !== 'needs-you' && group !== 'active') || conversation.state === 'working' || conversation.completedAt) return undefined
  return 'archive'
}

/**
 * What the row menu offers: Mark as read clears a wait or a reply without opening the chat.
 * Hide stays in the archived row's ordinary menu. Only a chat under Archived that no process holds can be deleted.
 */
export function rowMenuOf(conversation) {
  const offered = stateGroupOf(conversation.state) === 'needs-you' || unreadMarkOf(conversation) ? ['read'] : []
  if (renames(conversation)) offered.push('rename')
  if (!conversation.parent) offered.push(pinnedOf(conversation) ? 'unpin' : 'pin')
  offered.push('copy-session-id')
  if (conversation.tool === 'claude' && conversation.app === 'cloud' &&
    typeof conversation.cloudResumeCommand === 'string' && conversation.cloudResumeCommand.trim()) {
    offered.push('copy-cloud-resume')
  }
  if (!conversation.parent && mailboxSessionOf(conversation)) offered.push('send-to', 'claim-files')
  const action = rowActionOf(conversation)
  if (action === 'archive') offered.push('complete')
  if (conversation.completedAt) offered.push('reopen')
  const group = groupOf(conversation)
  if (group === 'archived') offered.push('hide')
  if (group === 'archived' && !conversation.live) offered.push('delete')
  if (conversation.cloud) offered.push('web')
  if (stuckShellsOf(conversation).length > 0) offered.push('stop-shell')
  if (stuckShellsOf(conversation).some((shell) => shell.keptUntil !== UNTIL_END)) offered.push('keep-shell-until-end')
  if (stuckShellsOf(conversation).some((shell) => shell.keptUntil)) offered.push('ask-shell-again')
  if (conversation.live && conversation.stoppable) offered.push('stop-session')
  return offered
}

export function mailboxSessionOf(conversation) {
  return (conversation.tool === 'claude' || conversation.tool === 'codex') && !['cloud', 'chat', 'cowork'].includes(conversation.app)
}

export function threadsOf(conversation) {
  return conversation.threads ?? []
}

const RECEIVER_GROUP_LABELS = { archived: 'Archived · gets it when resumed' }

/** "Companion rebuild · Claude Code": a session named in the mailbox form. */
export function sessionLabelOf(conversation) {
  return `${titleOf(conversation)} · ${toolLabelOf(conversation)}`
}

/**
 * The sessions `from` can message, one group per list group, most recently updated first.
 * Each option reads "Title · Tool · folder"; options that read the same add their age, then the first 8 characters of their ID.
 */
export function receiversOf(conversations, from, now) {
  const fromKey = keyOf(from)
  const folders = folderNamesOf(conversations.map((conversation) => conversation.folder))
  const options = conversations
    .filter((conversation) => mailboxSessionOf(conversation) && keyOf(conversation) !== fromKey)
    .sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt))
    .map((conversation) => {
      const parts = [titleOf(conversation), toolLabelOf(conversation)]
      if (conversation.folder) parts.push(folders.get(conversation.folder) ?? folderName(conversation.folder))
      return {
        value: keyOf(conversation),
        to: { tool: conversation.tool, id: conversation.id },
        title: titleOf(conversation),
        found: sessionLabelOf(conversation),
        group: stateGroupOf(conversation.state) ?? 'active',
        label: parts.join(' · '),
      }
    })
  const tellApart = (more) => {
    const counts = new Map()
    for (const option of options) counts.set(option.label, (counts.get(option.label) ?? 0) + 1)
    const shared = options.filter((option) => counts.get(option.label) > 1)
    for (const option of shared) option.label += ' · ' + more(option)
  }
  const updated = new Map(conversations.map((conversation) => [keyOf(conversation), conversation.updatedAt]))
  tellApart((option) => ago(updated.get(option.value), now))
  tellApart((option) => option.to.id.slice(0, 8))
  return GROUPS
    .map((group) => ({ id: group.id, label: RECEIVER_GROUP_LABELS[group.id] ?? group.title, options: options.filter((option) => option.group === group.id) }))
    .filter((group) => group.options.length > 0)
}

/** A row that can be dragged onto another to hand it over: the rows whose menu offers Message another session. */
export function handsOff(conversation) {
  return rowMenuOf(conversation).includes('send-to')
}

/** The receiver option a drag from `fromKey` onto `toKey` would choose, as the To list shows it; undefined when it cannot receive. */
export function handoffReceiverOf(conversations, fromKey, toKey, now) {
  const from = conversations.find((conversation) => keyOf(conversation) === fromKey)
  if (!from || !handsOff(from)) return undefined
  return receiversOf(conversations, from, now).flatMap((group) => group.options).find((option) => option.value === toKey)
}

const TYPE_HELP = {
  question: (name) => `Ask ${name} something. Its reply comes back to this thread.`,
  finding: (name) => `Tell ${name} what you found. It can reply or close the thread.`,
  review_request: (name) => `Ask ${name} to review the changes in this chat's worktree.`,
  handoff: (name) => `Hand this session's task to ${name}. It gets the worktree, branch and handoff note, and resumes when you say so.`,
}

/** The line under Type: what a message of that type asks of the receiver. */
export function typeHelpOf(type, name) {
  return TYPE_HELP[type]?.(name || 'the other session') ?? ''
}

export function handoffSentOf(receipt, receiverName, senderName) {
  const waiting = `Handoff waiting for ${receiverName || 'the other session'}`
  const resume = receipt?.resume
  if (resume?.note) {
    const file = resume.note.split(/[/\\]/).at(-1)
    return `${waiting}, with the note ${file}.`
  }
  if (!resume) return `${waiting}.`
  const branch = resume.branch || 'its detached HEAD'
  return `${waiting}. ${senderName || 'The sender'} has no handoff note for ${branch} yet. Ask it to "write a handoff".`
}

export function messageLabelOf(type) {
  return type === 'handoff' ? 'Note (optional)' : 'Message'
}

const ARRIVAL = {
  'needs-you': 'with its next prompt',
  active: 'with its next prompt',
  working: 'with its next prompt, after its current work',
  archived: 'when it is resumed',
}

/** When the receiver reads the message, from its list group. Empty without a known receiver. */
export function arrivalOf(group, name) {
  if (!name || !ARRIVAL[group]) return ''
  return `This waits in the thread. With the mailbox built-in on, ${name} gets it ${ARRIVAL[group]}.`
}

/**
 * What a typed session ID points at among `receivers` (the flat options of receiversOf):
 * one receiver, none, two tools, or the sender itself.
 */
export function typedReceiverOf(receivers, from, typed) {
  const id = typed.trim()
  if (!id) return { status: 'empty' }
  if (id === from.id) return { status: 'sender', note: 'That is the sending session.' }
  const matches = receivers.filter((receiver) => receiver.to.id === id)
  if (matches.length > 1) return { status: 'two', note: 'Two sessions use this ID. Choose from the list.' }
  if (matches.length === 1) return { status: 'found', receiver: matches[0], note: `Found: ${matches[0].found}.` }
  return { status: 'unknown', note: 'No session in the list has this ID. It may not be loaded yet.' }
}

export function reviewModelsOf(from, to) {
  const sending = from?.trim()
  const reviewing = to?.trim()
  return {
    from: sending || 'model unknown',
    to: reviewing || 'model unknown',
    same: Boolean(sending && reviewing && sending.toLowerCase() === reviewing.toLowerCase()),
  }
}

export function handoffLabelOf(status) {
  return { offered: 'Offered', accepted: 'Accepted', declined: 'Declined' }[status]
}

/** Who answered a handoff, read from its accept or decline event. */
export function handoffAnswerOf(thread, message) {
  const answer = { accepted: 'accept', declined: 'decline' }[message.handoff]
  const event = (thread.events ?? []).findLast((e) => e.n === message.n && e.action === answer)
  if (!event) return handoffLabelOf(message.handoff)
  return `${handoffLabelOf(message.handoff)} by ${event.by === 'agent' ? 'the agent' : 'you'}`
}

export function senderKindOf(message) {
  return message.from?.by === 'agent' ? 'Sent by the agent' : undefined
}

/** The model label the person entered for a session, or empty: a model an agent states never counts as one. */
export function modelLabelOf(models, ref) {
  const model = ref ? models?.[keyOf(ref)] : undefined
  return model?.statedBy === 'human' ? model.name : ''
}

/** The model an agent says it runs. The mailbox cannot check it. */
export function statedModelOf(thread, message) {
  if (message.model) return `Says it runs ${message.model}`
  const model = thread.models?.[keyOf(message.from)]
  return model?.statedBy === 'agent' && model.name ? `Says it runs ${model.name}` : undefined
}

export const CLAIM_HELP = 'A file claim notes which session works on which paths. It does not block edits.'

/** The docs section behind each help link, by feature; a test checks every anchor against docs/site/content. */
export const HELP_TOPICS = {
  'file-claims': { path: '/docs/mailbox/#hand-off-files', page: 'Mailbox: Hand off files' },
  'mailbox-delivery': { path: '/docs/mailbox/#deliver-with-the-next-prompt', page: 'Mailbox: Deliver with the next prompt' },
}

/** A help link's hover line and its docs path. */
export function helpOf(topic) {
  const { path, page } = HELP_TOPICS[topic]
  return { path, title: `Open the docs: ${page}` }
}

const plural = (count, one, many) => `${count} ${count === 1 ? one : many}`

/** The chip in a row's meta line: how many paths the session claims; undefined when none. */
export function claimChipOf(conversation) {
  return conversation.claimedPaths > 0 ? `${plural(conversation.claimedPaths, 'path', 'paths')} claimed` : undefined
}

/** The footer's File claims button: shown only when a claim or a conflict exists, with a warning when one needs a look. */
export function claimsButtonOf(view) {
  const { paths = 0, stale = 0, conflicts = 0 } = view?.mailboxClaims ?? {}
  if (paths === 0 && conflicts === 0) return { shown: false }
  const warns = stale > 0 || conflicts > 0
  const parts = [plural(paths, 'path', 'paths')]
  if (stale > 0) parts.push(`${stale} stale`)
  if (conflicts > 0) parts.push(plural(conflicts, 'conflict', 'conflicts'))
  return { shown: true, text: String(paths), label: `File claims: ${parts.join(', ')}`, warns }
}

/** Who made a claim and when: "Claimed by you, 14:02", with the day when it is not today. */
export function claimMetaOf(claim, now = Date.now()) {
  const who = claim.by === 'agent' ? 'the agent' : 'you'
  const since = new Date(claim.since)
  if (Number.isNaN(since.getTime())) return `Claimed by ${who}`
  const today = new Date(now).toDateString() === since.toDateString()
  const day = today ? '' : `${since.toLocaleDateString('en-US', { month: 'short', day: 'numeric' })}, `
  return `Claimed by ${who}, ${day}${clockOf(since)}`
}

/** What one release request may carry: the server takes up to 200 paths and a 64 KiB body. */
export const RELEASE_LIMITS = { paths: 200, bytes: 64 * 1024 }

const bodyBytes = (ask) => new TextEncoder().encode(JSON.stringify(ask)).length

/**
 * The release requests for `claims`: one per owner and worktree, split so each stays within `limits`.
 * `extra` goes on every request, such as `{ gone: true }`.
 */
export function releaseBatchesOf(claims, extra = {}, limits = RELEASE_LIMITS) {
  const groups = new Map()
  for (const claim of claims) {
    const key = JSON.stringify([claim.owner.tool, claim.owner.id, claim.worktree])
    if (!groups.has(key)) groups.set(key, { base: { tool: claim.owner.tool, id: claim.owner.id, worktree: claim.worktree, ...extra }, paths: [] })
    groups.get(key).paths.push(...claim.paths)
  }
  const batches = []
  for (const { base, paths } of groups.values()) {
    let batch = { ...base, paths: [] }
    for (const path of paths) {
      const grown = { ...batch, paths: [...batch.paths, path] }
      if (batch.paths.length > 0 && (grown.paths.length > limits.paths || bodyBytes(grown) > limits.bytes)) {
        batches.push(batch)
        batch = { ...base, paths: [path] }
      } else {
        batch = grown
      }
    }
    if (batch.paths.length) batches.push(batch)
  }
  return batches
}

/**
 * Sends each batch in turn and stops at the first refusal, as `{ released, total, version, error }`: the paths the
 * saved batches freed, the paths asked, the last list version, and the refusal that stopped it, if any.
 */
export async function releaseInBatches(batches, send) {
  const total = batches.reduce((sum, batch) => sum + batch.paths.length, 0)
  let released = 0
  let version
  for (const batch of batches) {
    try {
      ({ version } = await send(batch))
    } catch (error) {
      return { released, total, version, error }
    }
    released += batch.paths.length
  }
  return { released, total, version }
}

/** What a stopped release says: how far it got before the refusal. */
export function partialReleaseOf({ released, total }, refusal) {
  return `Released ${released} of ${plural(total, 'path', 'paths')}. ${refusal}`
}

/** The claims card: its title and empty text for the footer or for one session, and the claims split into gone and live owners. */
export function claimsCardOf(reply, ownerName) {
  const claims = reply?.claims ?? []
  return {
    title: ownerName ? `Files claimed by ${ownerName}` : 'File claims',
    empty: claims.length === 0 && !reply?.conflicts?.length ? (ownerName ? 'This session has no claims yet.' : 'No claims left.') : undefined,
    stale: claims.filter((claim) => claim.stale),
    active: claims.filter((claim) => !claim.stale),
  }
}

export function conflictLabelOf({ path }, holder) {
  return holder ? `Path conflict: ${path} is held by ${holder}.` : `Path conflict: no session holds ${path}.`
}

export function threadNextOf({ status, held, waiting, delivering, count, cap }, { recipient = 'the receiving chat', recipientTool, recipientLive, setup, summary = false } = {}) {
  if (status === 'closed') return 'This thread has ended.'
  if (status === 'paused') return 'Resume the thread to send and deliver messages again.'
  if (held) return 'Review the message that needs your approval.'
  if (waiting) {
    const paste = recipientLive === false
      ? `Copy the message to paste after you resume ${recipient}.`
      : `Paste into ${recipient} and press Enter.`
    const next = summary && waiting > 1 ? 'Open the thread to choose a message.' : paste
    switch (setup) {
      case 'auto': return recipientLive === false
        ? `Automatic delivery is configured. Resume ${recipient} and type a prompt.`
        : `Automatic delivery is configured. Type a prompt in ${recipient}.`
      case 'off': return `Automatic delivery is off. ${next}`
      case 'trust': return `Open /hooks in Codex and trust the mailbox hooks, then type a prompt in ${recipient}.`
      case 'disabled': return recipientTool === 'claude'
        ? `Enable hooks in Claude Code, then type a prompt in ${recipient}.`
        : `Open /hooks in Codex and enable the mailbox hooks, then type a prompt in ${recipient}.`
      default: return `Still waiting. Automatic delivery could not be checked. ${next}`
    }
  }
  if (delivering) return 'Automatic delivery is in progress.'
  if (status === 'closing') return 'The thread will end after its remaining messages are handled.'
  if (count >= cap) return `This thread reached its ${cap}-message limit. ${summary ? 'Open it to allow more.' : 'Choose Allow 8 more to reply.'}`
  return summary ? 'Open the thread for delivery status or to reply.' : 'You can reply to this thread.'
}

export function waitingDeliveryOf({ status, held, waiting, waitingMessage }) {
  const { n, setup, recipientLive } = waitingMessage ?? {}
  if (waiting !== 1 || held || !Number.isInteger(n) || n < 1 || !['off', 'unknown'].includes(setup)) return undefined
  const [how] = messageActionsOf({ state: 'waiting' }, { status, recipientLive })
  return how && { n, how }
}

export function messageStateLabelOf(state, how) {
  return {
    held: 'Held for you', waiting: 'Waiting for delivery', reserved: 'Delivering', delivered: 'Delivered',
    staged: { copy: 'Copied by you', type: 'Pasted by you' }[how] ?? 'Copied or pasted by you',
    rejected: 'Rejected', cancelled: 'Cancelled',
  }[state]
}

export function reservationRetryAt({ state, reservedAt }) {
  if (state !== 'reserved') return undefined
  const reserved = Date.parse(reservedAt)
  // The mailbox allows a retry strictly after the 60-second reservation expires.
  return Number.isFinite(reserved) ? reserved + 60_001 : Infinity
}

export function messageActionsOf(message, { status, recipientLive }, now = Date.now()) {
  const deliverable = status === 'open' || status === 'closing'
  const delivery = recipientLive === false ? ['copy'] : ['type', 'copy']
  switch (message.state) {
    case 'held':
      return ['approve', 'reject']
    case 'waiting':
      return deliverable ? delivery : []
    case 'reserved':
      return deliverable && reservationRetryAt(message) <= now ? delivery : []
    case 'staged':
      return deliverable ? ['queue'] : []
    default:
      return []
  }
}

export function threadActionsOf({ status, count, cap }) {
  switch (status) {
    case 'open':
      return ['reply', 'pause', 'close', ...(count >= cap ? ['raise-cap'] : []), 'stop']
    case 'paused':
      return ['reply', 'resume', 'stop']
    case 'closing':
      return ['stop']
    default:
      return []
  }
}

/** The question before Stop chat ends a running chat's process. */
export function stopSessionConfirmOf(conversation) {
  return {
    title: `Stop "${titleOf(conversation)}"?`,
    body: 'This ends the Claude Code process on this computer. Shell commands it started may keep running. The transcript stays, so you can resume later.',
  }
}

/** What the toast says once a chat's process was asked to end. */
export function stoppedSessionOf({ forced = false, stillRunning = false }) {
  if (stillRunning) {
    return {
      message: forced
        ? 'The Claude Code process is still running after a force stop.'
        : 'The Claude Code process is still running after the stop request.',
      problem: true,
    }
  }
  return { message: forced ? 'Stopped. It did not end when asked, so it was forced to.' : 'Stopped.' }
}

export function stuckShellsOf(conversation) {
  return conversation?.live ? conversation.stuckShells ?? [] : []
}

const shellAsks = (stopped) => (shell) => !shell.keptUntil && !stopped(shell)

/** The stuck shells still asking for an answer: not kept, and not `stopped` already. */
function askingShellsOf(conversation, stopped) {
  return stuckShellsOf(conversation).filter(shellAsks(stopped))
}

function shellAge(shell, now) {
  const age = ago(shell.since, now)
  return age === 'now' ? 'less than a minute' : age
}

export function shellCommandOf(shell) {
  return shell.command || 'Command hidden'
}

function shellOwnerOf(shell) {
  return shell.helperName ? shell.helperName + ' left a shell' : 'Shell'
}

export function shellWarningOf(shell, now) {
  return `${shellOwnerOf(shell)} running for ${shellAge(shell, now)}: ${shellCommandOf(shell)}`
}

/** How much of a command a shell line shows, what fits beside its run time: the start and the end, cut in the middle. */
export const SHELL_COMMAND_SHOWN = 30

function middleCut(text, limit) {
  const chars = Array.from(text)
  if (chars.length <= limit) return text
  const head = Math.ceil((limit - 1) / 2)
  const tail = limit - 1 - head
  return chars.slice(0, head).join('').trimEnd() + '…' + chars.slice(chars.length - tail).join('').trimStart()
}

function runTimeOf(ms, compact = false) {
  if (ms < MINUTE) return compact ? '<1m' : 'less than a minute'
  const minutes = Math.floor(ms / MINUTE)
  const minuteUnit = compact ? 'm' : ' min'
  if (minutes < 60) return `${minutes}${minuteUnit}`
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  const hourUnit = compact ? 'h' : ' h'
  return rest === 0 ? `${hours}${hourUnit}` : `${hours}${hourUnit} ${rest}${minuteUnit}`
}

export function workingTimeOf(activity, stamp, now) {
  if (activity !== 'working' || typeof stamp !== 'string') return undefined
  const elapsed = now - Date.parse(stamp)
  if (!Number.isFinite(elapsed) || elapsed < 0) return undefined
  return `working ${runTimeOf(elapsed, true)}`
}

function clockOf(stamp) {
  const date = new Date(stamp)
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

/**
 * What each stuck shell's line shows, as `{ command, age, detail, full }`: the command cut in the middle, so shells that
 * differ only at the end differ on screen, with its PID when hidden or still equal to another; the run time; the
 * subagent that left it; and the hover text: the start time, the PID, the processes and the whole command the server sent.
 */
export function shellLabelsOf(shells, now) {
  // A subagent's name before the command takes from the command's room.
  const cut = shells.map((shell) => middleCut(shellCommandOf(shell), Math.max(16, SHELL_COMMAND_SHOWN - Array.from(shell.helperName ?? '').length)))
  return shells.map((shell, index) => {
    const same = cut.some((other, at) => at !== index && other === cut[index])
    const command = !shell.command || same ? `${cut[index]} · pid ${shell.pid}` : cut[index]
    const age = ago(shell.since, now) === 'now' ? '<1m' : ago(shell.since, now)
    const processes = shell.processCount === 1 ? '1 process' : `${shell.processCount} processes`
    // The facts come first: a tooltip too tall for the panel cuts its last lines, which are then the command's.
    const full = [
      `Running for ${runTimeOf(now - Date.parse(shell.since))}, since ${clockOf(shell.since)}`,
      `PID ${shell.pid} · ${processes}`,
      ...(shell.helperName ? [`Left by ${shell.helperName}`] : []),
      shell.command || 'Command hidden: it may hold a password or key',
    ].join('\n')
    return { command, age, detail: shell.helperName ?? '', full }
  })
}

export function currentShellOf(conversation, selected) {
  return stuckShellsOf(conversation).find((shell) =>
    shell.pid === selected.pid &&
    shell.procStart === selected.procStart &&
    shell.command === selected.command &&
    shell.since === selected.since &&
    shell.processCount === selected.processCount
  )
}

export function stopShellDetailsOf(shell, now) {
  const processes = shell.processCount === 1 ? '1 process' : `${shell.processCount} processes`
  return `Running for ${shellAge(shell, now)}. This stops ${processes}.`
}

export function stoppedShellOf({ stillRunning = [] }) {
  return stillRunning.length > 0
    ? `Shell stop sent. Processes still running (PIDs ${stillRunning.map(({ pid }) => pid).join(', ')}).`
    : 'Shell stopped.'
}

/** What the stop confirm adds while the agent works: the shell may still be part of its turn. */
export function stopShellWarningOf(conversation) {
  return conversation.state === 'working' ? 'The agent is still working and may need this shell.' : undefined
}

/** The icon in a waiting row's state mark: a terminal for a shell wait, so it reads apart from a permission wait without color. */
export function stateIconOf(conversation) {
  if (conversation.state !== 'blocked') return conversation.claimConflicts?.length > 0 ? 'lock' : undefined
  return conversation.waiting?.for === 'shell' ? 'terminal' : 'lock'
}

/** What `keptUntil` holds, in place of a wake time, on a shell kept until it ends. */
export const UNTIL_END = 'end'

/** How long Keep running holds a shell quiet after it was kept that many times before: 30 min, doubling to 4 h. */
export function keepWaitOf(keepsBefore) {
  return Math.min(30 * MINUTE * 2 ** keepsBefore, 4 * HOUR)
}

function keptRecordOf(kept, shell) {
  return kept.find((record) => record.pid === shell.pid && record.procStart === shell.procStart)
}

function keptRecordFor(conversation, shell, kept) {
  return {
    tool: conversation.tool,
    id: conversation.id,
    pid: shell.pid,
    procStart: shell.procStart,
    keeps: (keptRecordOf(kept, shell)?.keeps ?? 0) + 1,
  }
}

/** The record Keep running saves for a shell of a row: a wait one step longer than the last one. */
export function keepOf(conversation, shell, kept, now) {
  const record = keptRecordFor(conversation, shell, kept)
  return { ...record, wakeAt: new Date(now + keepWaitOf(record.keeps - 1)).toISOString() }
}

/** The record Keep until it ends saves: the companion holds it while the shell's process runs. */
export function keepUntilEndOf(conversation, shell, kept) {
  return { ...keptRecordFor(conversation, shell, kept), untilEnd: true }
}

/** Whether a shell kept before asks again, so its line also offers Keep until it ends. */
export function askedAgainOf(shell, kept) {
  return !shell.keptUntil && Boolean(keptRecordOf(kept, shell))
}

function waitText(ms) {
  const minutes = Math.max(1, Math.ceil(ms / MINUTE))
  if (minutes < 60) return `${minutes} min`
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  return rest === 0 ? `${hours} h` : `${hours} h ${rest} min`
}

/** What a kept shell's grey line says before its command, until its wake time or while it runs. */
export function keptShellNoteOf(shell, now) {
  if (shell.keptUntil === UNTIL_END) return 'Kept running until it ends'
  return `Kept running · asks again in ${waitText(Date.parse(shell.keptUntil) - now)}`
}

/** A kept shell's grey line, until its wake time or while it runs. */
export function keptShellLineOf(shell, now) {
  return `${keptShellNoteOf(shell, now)}: ${shellCommandOf(shell)}`
}

/**
 * The view as the person sees it with their kept shells: each stuck shell held quiet carries `keptUntil`, its wake time
 * or UNTIL_END, and a row that waits only on such shells sits under Active, out of the Needs you count. A due record,
 * or a shell with another PID or start time, changes nothing. A working row stays working.
 */
export function keptViewOf(view, kept, now) {
  if (!view || kept.length === 0) return view
  let released = 0
  const conversations = view.conversations.map((conversation) => {
    const shells = stuckShellsOf(conversation)
    if (shells.length === 0) return conversation
    const marked = shells.map((shell) => {
      const record = keptRecordOf(kept, shell)
      if (record?.untilEnd) return { ...shell, keptUntil: UNTIL_END }
      return record && Date.parse(record.wakeAt) > now ? { ...shell, keptUntil: record.wakeAt } : shell
    })
    const quiet = { ...conversation, stuckShells: marked }
    if (conversation.state !== 'blocked' || conversation.waiting?.for !== 'shell' || !marked.every((shell) => shell.keptUntil)) return quiet
    // A path conflict keeps the row under Needs you, so the server's count stands.
    if (!conversation.claimConflicts?.length) released += 1
    const { waiting, ...active } = quiet
    return { ...active, state: 'active' }
  })
  return { ...view, conversations, needsYou: Math.max(0, view.needsYou - released) }
}

/** The records Ask about this shell again removes: those of the row's shells. */
export function keptShellsOfRow(conversation, kept) {
  return stuckShellsOf(conversation).map((shell) => keptRecordOf(kept, shell)).filter(Boolean)
}

/**
 * The records a full list shows are over: the shell is gone from a live chat that the server reads shells for, one
 * waiting on a shell or listing other shells, and that is not working: the server leaves out a shell it cannot tell
 * from the turn's own work. A chat that waits on a permission or a question, or is idle, lists no shells at all, so
 * its records stay until the companion drops them: a day after their wake time, or once the shell's process ends.
 */
export function finishedKeepsOf(view, kept) {
  const readsShells = (conversation) => conversation.waiting?.for === 'shell' || stuckShellsOf(conversation).length > 0
  const settled = view.conversations.filter((conversation) => conversation.live && conversation.state !== 'working' && readsShells(conversation))
  const live = new Map(settled.map((conversation) => [keyOf(conversation), conversation]))
  return kept.filter((record) => {
    const conversation = live.get(keyOf(record))
    return conversation && !keptRecordOf(stuckShellsOf(conversation), record)
  })
}

/** What the open request names to show a shared row's claude.ai page; undefined on a row that is not shared. */
export function cloudPageOf(conversation) {
  return conversation.cloud ? { tool: conversation.tool, id: conversation.cloud.id, title: conversation.title } : undefined
}

/** What a shared row's marker and second action say. */
export const SHARED_TITLE = 'Also open on claude.ai'
export const CLOUD_PAGE_LABEL = 'Open on claude.ai'

/** What the server deletes for each tool it can delete, as the confirmation says it. */
const DELETED_DATA = {
  claude:
    'This removes the session from this computer: its transcript, its subagent transcripts, saved tool output, file backups and pasted images, and its name and marks in agnostic-ai. ' +
    "It cannot be undone. The prompts you typed stay in Claude Code's own prompt history.",
}

/**
 * What Delete permanently asks before it sends anything: `{ unsupported }` when the server said this chat
 * cannot be deleted from here, otherwise `{ title, details, body }`.
 */
export function deleteConfirmOf(conversation, now, names) {
  if (conversation.deleteUnsupported) return { unsupported: conversation.deleteUnsupported }
  return {
    title: `Delete "${titleOf(conversation)}" permanently?`,
    details: detailsOf(conversation, now, names),
    body: DELETED_DATA[conversation.tool] ?? 'This removes the conversation from this computer. It cannot be undone.',
  }
}

const SIZE_UNITS = ['KB', 'MB', 'GB']

/** "Freed 12 MB" after a delete; empty when the server freed nothing it could count. */
export function freedOf(bytes) {
  if (!Number.isFinite(bytes) || bytes <= 0) return ''
  if (bytes < 1000) return `Freed ${bytes} bytes`
  let size = bytes
  let unit = -1
  while (size >= 1000 && unit < SIZE_UNITS.length - 1) {
    size /= 1000
    unit += 1
  }
  const shown = size < 10 ? Math.round(size * 10) / 10 : Math.round(size)
  return `Freed ${shown} ${SIZE_UNITS[unit]}`
}

/** What the panel says once a chat is deleted: the bytes it freed, and what the server could not tidy. */
export function deletedOf(reply) {
  const freed = freedOf(reply.freedBytes)
  return { message: freed === '' ? 'Deleted.' : `Deleted. ${freed}.`, note: reply.note }
}

/** What a row is, said when it is not a coding session on this machine: one in a tool's cloud, a plain chat or a Cowork task. */
const PLACE_LABELS = {
  cloud: 'Cloud',
  chat: 'Chat',
  cowork: 'Cowork',
}

/** The product a chat or Cowork task belongs to, where it is not the tool's coding agent. */
const APP_TOOL_LABELS = {
  chat: { claude: 'Claude' },
  cowork: { claude: 'Claude' },
}

/** The tool a row names: "Claude" for a Claude chat, "Claude Code" for a Claude Code session. */
function toolLabelOf(conversation) {
  return APP_TOOL_LABELS[conversation.app]?.[conversation.tool] ?? TOOL_LABELS[conversation.tool]
}

/**
 * "Claude Code · agnostic-ai · 5m": the tool, place, folder name, and age or current turn duration.
 * A chat reads "Claude · Chat · 2h".
 * `names` holds what folderNamesOf gave for the folders in view; without one the folder shows its last name.
 */
export function detailsOf(conversation, now, names = new Map(), options = {}) {
  return detailPartsOf(conversation, now, names, options).join(' · ')
}

/** The parts detailsOf joins, the tool first. */
export function detailPartsOf(conversation, now, names = new Map(), { includeTime = true } = {}) {
  const parts = [toolLabelOf(conversation)]
  const place = conversation.cloud ? 'Shared' : PLACE_LABELS[conversation.app]
  if (place) parts.push(place)
  if (conversation.folder) parts.push(names.get(conversation.folder) ?? folderName(conversation.folder))
  if (includeTime) parts.push(workingTimeOf(conversation.activity, conversation.workingSince, now) ?? ago(conversation.updatedAt, now))
  return parts
}

/** The tag a row shows for its Claude Code config folder, such as "~/.claude-personal"; none unless the server named one. Its title names the whole folder, which a narrow panel may shorten. */
export function configDirTagOf(conversation) {
  return conversation.configDir ? { text: conversation.configDir, title: `Claude Code config folder ${conversation.configDir}` } : undefined
}

/** A working local row's CPU reading, where 100 is one core; undefined when it is under 1% of the machine. */
function measuredCPUOf({ activity, app, cpuPercent, live, state, workingSubagents }, cores) {
  const working = activity === 'working' || ((!activity || activity === 'idle') && state === 'working' && (workingSubagents ?? 0) > 0)
  if (!live || !working || app === 'cloud' || app === 'chat' || app === 'cowork') return undefined
  if (state === 'blocked' || state === 'completed' || state === 'dormant') return undefined
  if (!Number.isSafeInteger(cpuPercent) || !Number.isSafeInteger(cores) || cores <= 0) return undefined
  return cpuPercent >= cores ? cpuPercent : undefined
}

/** A figure that shows never reads as 0.0 cores, which a machine with few cores would give. */
const shownCoreTenths = (percent) => Math.max(Math.round(percent / 10), 1)
const coresText = (tenths) => (tenths / 10).toFixed(1)
const ofCores = (tenths, cores) => `${coresText(tenths)} of ${cores} ${cores === 1 ? 'core' : 'cores'}`

/** The row and the footer share one unit: a share of the whole machine. */
export function cpuPercentOf(conversation, cores) {
  const used = measuredCPUOf(conversation, cores)
  return used === undefined ? undefined : `CPU ${Math.round(used / cores)}%`
}

export function cpuTooltipOf(conversation, cores) {
  const used = measuredCPUOf(conversation, cores)
  if (used === undefined) return undefined
  const { cpuAgentPercent } = conversation
  const all = shownCoreTenths(used)
  const own = Number.isSafeInteger(cpuAgentPercent) && cpuAgentPercent > 0 ? Math.min(cpuAgentPercent, used) : 0
  // The agent takes its share of the shown total, so the two parts always add up to it.
  const agent = Math.round(all * own / used)
  return `${ofCores(all, cores)}. Agent ${coresText(agent)}, commands it started ${coresText(all - agent)}.`
}

/**
 * The toggle on the line under a chat's meta line: "▸ 3 subagents", "▾ 1 subagent" while unfolded, and
 * "▸ 4 subagents, 2 levels" when some run inside others. It counts the working subagents the orbit shows,
 * and the listed ones that wait on their own background work.
 */
export function helpersToggleOf(conversation, open) {
  const { depth } = helperTreeOf(conversation)
  const waiting = listedHelpersOf(conversation).filter((helper) => helper.state !== 'working').length
  const total = workingHelperCountOf(conversation) + waiting
  const levels = depth > 1 ? `, ${depth} levels` : ''
  return `${open ? '▾' : '▸'} ${total} subagent${total === 1 ? '' : 's'}${levels}`
}

/**
 * How many working subagents orbit a chat's mark: every listed working helper, `codex exec` runs
 * started by Claude Code included, plus native subagents the server counts but does not list yet. A
 * Claude Code subagent is counted from its dispatch, and listed only once its transcript exists. A
 * subagent that waits on its own background work is listed and does not orbit.
 */
export function workingHelperCountOf(conversation) {
  const working = listedHelpersOf(conversation).filter((helper) => helper.state === 'working')
  const listedNative = working.filter((helper) => helper.tool === conversation.tool).length
  const unlistedNative = Math.max(0, (conversation.workingSubagents ?? 0) - listedNative)
  return working.length + unlistedNative
}

/** The toggle under a subagent that started others: "▾ 2 subagents" while they show, counting every level under it. */
export function subtreeToggleOf(node, open) {
  const countOf = (n) => n.children.reduce((sum, child) => sum + 1 + countOf(child), 0)
  const count = countOf(node)
  return `${open ? '▾' : '▸'} ${count} subagent${count === 1 ? '' : 's'}`
}

/**
 * A chat's listed subagents as a tree: each under the subagent that started it, newest first on each level.
 * One whose parent is not listed, or whose parents lead back to it, sits at the top. No depth limit.
 * Returns the top nodes, each `{ helper, children }`, the total, and how many levels deep the tree goes.
 */
export function helperTreeOf(conversation) {
  const listed = listedHelpersOf(conversation).sort(byAge)
  const byId = new Map(listed.map((helper) => [helper.id, helper]))
  /** The parent a helper hangs under, or undefined for the top: one in a cycle of parents sits at the top. */
  const parentOf = (helper) => {
    const parent = byId.get(helper.parentId)
    const seen = new Set()
    for (let up = parent; up && !seen.has(up.id); up = byId.get(up.parentId)) {
      if (up === helper) return undefined
      seen.add(up.id)
    }
    return parent
  }
  const nodes = new Map(listed.map((helper) => [helper.id, { helper, children: [] }]))
  const roots = []
  for (const helper of listed) {
    const parent = parentOf(helper)
    if (parent) nodes.get(parent.id).children.push(nodes.get(helper.id))
    else roots.push(nodes.get(helper.id))
  }
  const depthOf = (node) => 1 + Math.max(0, ...node.children.map(depthOf))
  return { roots, total: listed.length, depth: Math.max(0, ...roots.map(depthOf)) }
}

/** Newest first. */
function byAge(a, b) {
  return Date.parse(b.updatedAt) - Date.parse(a.updatedAt)
}

/**
 * The top listed subagents a chat shows unfolded, newest first, each with the subagents under it, and how many
 * more top ones a "+N more" button hides: HELPERS_SHOWN at most, or every one once the person asked for all.
 * Each row is `{ helper, children }`, as helperTreeOf gives.
 */
export function helperRowsOf(conversation, showAll) {
  const { roots } = helperTreeOf(conversation)
  if (showAll || roots.length <= HELPERS_SHOWN) return { rows: roots, more: 0 }
  return { rows: roots.slice(0, HELPERS_SHOWN), more: roots.length - HELPERS_SHOWN }
}

/** A subagent's title; one whose tool gave none, or whose title may hold a credential, gets a neutral label. */
export function helperTitleOf(helper) {
  return helper.title === '' ? 'Untitled subagent' : helper.title
}

/** A subagent's latest message, the line under its title; empty before it wrote one. */
export function helperReplyOf(helper) {
  return replyOf(helper)
}

/**
 * "Claude Code · Explore · Sonnet 5.5 · low · 1m": the subagent's tool, type, model, effort, and age or current turn
 * duration. One that waits on its own background work says so in place of the time.
 */
export function helperDetailsOf(helper, now, { includeTime = true } = {}) {
  const parts = [TOOL_LABELS[helper.tool]]
  if (helper.kind && !PLAIN_KINDS.has(helper.kind)) parts.push(helper.kind)
  const runsOn = runsOnOf(helper)
  if (runsOn) parts.push(runsOn.label)
  if (includeTime) parts.push(helperTimeOf(helper, now))
  return parts.join(' · ')
}

/** The last part of a subagent's details: what it waits on, how long it has worked, or its age. */
export function helperTimeOf(helper, now) {
  if (helper.state === 'waiting') return HELPER_WAITING_LABEL
  return workingTimeOf(helper.state, helper.workingSince, now) ?? ago(helper.updatedAt, now)
}

/**
 * What a click on a subagent opens: a Codex thread opens itself, as a Codex chat does.
 * A Claude Code subagent runs inside its chat and has no place of its own, so its chat opens, naming the subagent.
 */
export function helperOpenOf(parent, helper) {
  if (helper.tool === 'codex') return { tool: 'codex', id: helper.id, title: helperTitleOf(helper) }
  return { tool: parent.tool, id: parent.id, ...(parent.title ? { title: parent.title } : {}), helper: helper.id }
}

/** What a click on a subagent row does, by how it is reached. */
export function helperTooltipOf(helper) {
  const runsOn = runsOnOf(helper)
  return [helperOpenTipOf(helper), runsOn?.full].filter(Boolean).join('\n')
}

function helperOpenTipOf(helper) {
  if (helper.tool === 'codex') return 'Open this Codex thread'
  if (helper.reach === 'pane') return 'Switch to its pane'
  return 'Open the chat it runs in, and show how to reach this subagent'
}

/** A guessed tab or an open that reached a subagent's parent leaves a hint a later failure can replace. */
export function openNoticeOf(reply) {
  if (!reply.opened) return undefined
  if (reply.guessed === true) return { message: reply.message, hint: true, about: NOTICES.guessedTab }
  if (reply.reached !== 'subagent' && (reply.reached === 'parent' || reply.helper)) {
    return { message: reply.message, ...(reply.command ? { command: reply.command } : {}), hint: true, about: NOTICES.subagent }
  }
}

/** Whether a late open may take the notice's place: none shows, or only a hint does. */
export function lateNoticeReplaces(shown) {
  return !shown || shown.hint === true
}

/** A folder as its names with the separators between them kept: ["Users", "/", "me", "/", "api"]. */
function piecesOf(folder) {
  const pieces = folder.replace(/[\\/]+$/, '').split(/([\\/]+)/)
  return pieces[0] === '' ? pieces.slice(2) : pieces
}

/** The last `count` names of a folder, written with its own separators. */
function tail(pieces, count) {
  return pieces.slice(-(2 * count - 1)).join('')
}

function folderName(folder) {
  const pieces = piecesOf(folder)
  return pieces.length === 0 ? folder : tail(pieces, 1)
}

/**
 * The name each folder shows: its last name, with as many parent folders as tell it apart
 * from the other folders in `folders` that end the same way, as in "shop/api" and "billing/api".
 */
export function folderNamesOf(folders) {
  const paths = new Map()
  for (const folder of folders) {
    const pieces = folder ? piecesOf(folder) : []
    if (pieces.length > 0) paths.set(pieces.join(''), pieces)
  }
  const shown = new Map([...paths.keys()].map((path) => [path, 1]))
  let growing = true
  while (growing) {
    growing = false
    const sharing = new Map()
    for (const [path, pieces] of paths) {
      const name = tail(pieces, shown.get(path))
      sharing.set(name, (sharing.get(name) ?? 0) + 1)
    }
    for (const [path, pieces] of paths) {
      const count = shown.get(path)
      if (2 * count - 1 < pieces.length && sharing.get(tail(pieces, count)) > 1) {
        shown.set(path, count + 1)
        growing = true
      }
    }
  }
  const result = new Map()
  for (const folder of folders) {
    const pieces = folder ? piecesOf(folder) : []
    if (pieces.length > 0) result.set(folder, tail(pieces, shown.get(pieces.join(''))))
  }
  return result
}

const MINUTE = 60 * 1000
const HOUR = 60 * MINUTE

/** A short age: now, 5m, 3h, 2d, 6w. */
export function ago(stamp, now) {
  const { count, unit } = compactAge(now - Date.parse(stamp))
  return count === 0 ? 'now' : `${count}${unit[0]}`
}

/**
 * The view with a later page's rows after its own. A row both hold, which
 * the first page keeps for needing the person while a later read finds it
 * read, shows once: the later copy, read last.
 */
export function afterPage(view, later) {
  const again = new Set(later.conversations.map(keyOf))
  const kept = view.conversations.filter((conversation) => !again.has(keyOf(conversation)))
  return { ...view, next: later.next, conversations: [...kept, ...later.conversations] }
}

/** The line at the foot shows search results or agent CPU use. */
export function summaryOf(view, query) {
  if (query !== '') {
    if (view.matches === 0) return 'No matches'
    // More matched than the list reads: say so instead of showing fewer rows than the count.
    if (view.conversations.length < view.matches) return `Newest ${view.conversations.length} of ${view.matches} matches`
    return view.matches === 1 ? '1 match' : `${view.matches} matches`
  }
  if (claimsButtonOf(view).shown) return ''
  const share = cpuTotalShareOf(view)
  return share ? `agents CPU ${share}%` : ''
}

function cpuTotalShareOf({ cpuTotalPercent, cpuCores }) {
  if (!Number.isSafeInteger(cpuTotalPercent) || cpuTotalPercent <= 0 ||
    !Number.isSafeInteger(cpuCores) || cpuCores <= 0) return 0
  return Math.round(cpuTotalPercent / cpuCores)
}

export function cpuTotalTooltipOf(view) {
  if (cpuTotalShareOf(view) < 1) return ''
  return `All working sessions use ${ofCores(shownCoreTenths(view.cpuTotalPercent), view.cpuCores)}. Other programs are not counted.`
}

const COUNT_UNITS = ['', 'K', 'M', 'B']

/** A count in a few characters, as the web client writes it: `980`, `12.3K`, `458K`, `12.4M`, `1.2B`. */
export function compactCount(value) {
  let unit = 0
  let scaled = value
  while (unit < COUNT_UNITS.length - 1 && Math.round(scaled) >= 1000) {
    scaled /= 1000
    unit++
  }
  if (unit === 0) return String(Math.round(scaled))
  const shown = scaled < 99.95 ? scaled.toFixed(1).replace(/\.0$/, '') : String(Math.round(scaled))
  return shown + COUNT_UNITS[unit]
}

/** A figure with a part that is not a whole count shows nothing, as in the web client. */
function tokenSum(tokens) {
  const parts = [tokens?.input, tokens?.cacheRead, tokens?.cacheWrite, tokens?.output]
  return parts.every((part) => Number.isSafeInteger(part) && part >= 0) ? parts.reduce((sum, part) => sum + part, 0) : 0
}

function tokenParts({ input, cacheRead, cacheWrite, output }) {
  const exact = (value) => value.toLocaleString('en-US')
  return `${exact(input)} new input, ${exact(cacheRead)} read from cache, ${exact(cacheWrite)} written to cache, ${exact(output)} output`
}

export function tokensOf({ tokensToday }) {
  const sum = tokenSum(tokensToday)
  return sum > 0 ? `${compactCount(sum)} tokens` : undefined
}

export function tokensTooltipOf({ tokensToday }) {
  return tokenSum(tokensToday) > 0 ? `Tokens since midnight: ${tokenParts(tokensToday)}.` : undefined
}

/** A total without the midnight it counts from shows nothing, as in the web client. */
function totalTokensOf(view) {
  const since = view?.tokensSince
  return typeof since === 'string' && Number.isFinite(Date.parse(since)) ? tokenSum(view.tokensTodayTotal) : 0
}

export function tokensTotalOf(view) {
  const sum = totalTokensOf(view)
  return sum > 0 ? `${compactCount(sum)} tokens today` : ''
}

function cacheShare(reads, total) {
  if (reads === total) return '100% from cache'
  const percent = Math.round(100 * reads / total)
  if (reads && !percent) return '<1% from cache'
  return Math.min(99, percent) + '% from cache'
}

export function tokensDetailsOf(view) {
  const total = totalTokensOf(view)
  if (!total) return []
  const { cacheRead, output } = view.tokensTodayTotal
  return [cacheShare(cacheRead, total), compactCount(output) + ' output']
}

export function tokensTotalTooltipOf(view) {
  const total = totalTokensOf(view)
  if (!total) return ''
  const counts = view.tokensTodayTotal
  return `All Claude Code and Codex sessions since midnight: ${tokenParts(counts)}. ${cacheShare(counts.cacheRead, total)}. Other tools record no tokens.`
}

/** The row after or before `key` among `keys`; the first row when `key` is not listed. step is 1 or -1. */
export function neighbour(keys, key, step) {
  if (keys.length === 0) return undefined
  const at = keys.indexOf(key)
  if (at === -1) return keys[0]
  return keys[Math.min(Math.max(at + step, 0), keys.length - 1)]
}

/** How far, in pixels, a press must travel before it drags the bubble. Less is a click with an unsteady hand. */
export const DRAG_DISTANCE = 4

/** Whether the pointer moved far enough from where it was pressed to be dragging. */
export function isDrag(pressed, pointer) {
  return Math.hypot(pointer.x - pressed.x, pointer.y - pressed.y) >= DRAG_DISTANCE
}

/** The key names Wails takes in a shortcut, by the browser's name for the key's place. Letters and digits are handled apart. */
const SHORTCUT_KEYS = {
  Space: 'Space',
  Enter: 'Enter',
  Tab: 'Tab',
  Backspace: 'Backspace',
  Delete: 'Delete',
  Home: 'Home',
  End: 'End',
  ArrowLeft: 'Left',
  ArrowRight: 'Right',
  ArrowUp: 'Up',
  ArrowDown: 'Down',
  F1: 'F1', F2: 'F2', F3: 'F3', F4: 'F4', F5: 'F5', F6: 'F6',
  F7: 'F7', F8: 'F8', F9: 'F9', F10: 'F10', F11: 'F11', F12: 'F12',
}

/**
 * The key Wails looks up in the keyboard in use. `code` names a letter after its place on a US keyboard, and
 * with Option held `key` is a sign, so a letter comes from the old `keyCode`, which follows the keyboard.
 */
function shortcutKey({ code, keyCode }) {
  if (keyCode >= 65 && keyCode <= 90) return String.fromCharCode(keyCode)
  const letter = /^Key([A-Z])$/.exec(code)
  if (letter) return letter[1]
  const digit = /^Digit([0-9])$/.exec(code)
  if (digit) return digit[1]
  return SHORTCUT_KEYS[code]
}

/**
 * The shortcut a key press spells, as Wails writes it ("Ctrl+Alt+Space"), or undefined while it is
 * not one yet: a shortcut needs a modifier other than Shift, so it cannot swallow plain typing, and a key
 * Wails can name. On a Mac the Command key is "Cmd"; elsewhere the Windows or Super key is "Super".
 */
export function shortcutOf(press, isMac) {
  const key = shortcutKey(press)
  if (key === undefined) return undefined
  const parts = []
  if (press.ctrlKey) parts.push('Ctrl')
  if (press.altKey) parts.push('Alt')
  if (press.metaKey) parts.push(isMac ? 'Cmd' : 'Super')
  if (parts.length === 0) return undefined
  if (press.shiftKey) parts.push('Shift')
  return [...parts, key].join('+')
}

/**
 * Why keys with AltGr cannot be a shortcut, or undefined. On Windows AltGr is Ctrl+Alt: taken globally, no app could
 * type the sign the keys make. The web view reports Ctrl+Alt as AltGraph only where the keyboard has such a sign. With
 * the AltGr key it always does, so that key says nothing about the sign.
 */
export function refusedAltGrOf(press) {
  if (press.key === 'AltGraph') return 'AltGr types signs on this keyboard; hold Ctrl and Alt instead'
  const key = shortcutKey(press)
  if (key === undefined || !press.getModifierState('AltGraph')) return undefined
  const sign = { Dead: 'an accent', ' ': 'a space' }[press.key] ?? (press.key.trim() || 'a no-break space')
  return `AltGr+${press.shiftKey ? 'Shift+' : ''}${key} types ${sign} on this keyboard; choose other keys`
}

/** Shortcuts that copy, paste, undo, quit, close, interrupt a terminal or switch apps and tabs: taken globally, every app loses them. */
const SHARED_SHORTCUTS = ['Ctrl+C', 'Ctrl+D', 'Ctrl+Z', 'Ctrl+Tab', 'Ctrl+Shift+Tab']
const SYSTEM_SHORTCUTS = {
  mac: new Set([...SHARED_SHORTCUTS, 'Cmd+Q', 'Cmd+W', 'Cmd+A', 'Cmd+C', 'Cmd+V', 'Cmd+X', 'Cmd+Z', 'Cmd+Shift+Z', 'Cmd+H', 'Cmd+M', 'Cmd+Space', 'Ctrl+Space', 'Cmd+Tab', 'Cmd+Shift+Tab']),
  other: new Set([...SHARED_SHORTCUTS, 'Ctrl+Q', 'Ctrl+W', 'Ctrl+A', 'Ctrl+V', 'Ctrl+X', 'Ctrl+Y', 'Ctrl+Shift+Z', 'Alt+Tab', 'Alt+Shift+Tab', 'Alt+F4', 'Ctrl+Alt+Delete', 'Ctrl+Alt+Backspace', 'Super+L']),
}

/** Why a shortcut cannot be chosen, or undefined when it can. */
export function refusedShortcutOf(shortcut, isMac) {
  if (!SYSTEM_SHORTCUTS[isMac ? 'mac' : 'other'].has(shortcut)) return undefined
  return `${shortcut} is a shortcut every app uses; choose other keys`
}

/** How each part of a shortcut reads on a Mac, where the modifiers have symbols. */
const MAC_KEYCAPS = { Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Cmd: '⌘', Super: '⌘' }

/** The keycaps that show a shortcut: ["⌃", "⌥", "Space"] on a Mac, ["Ctrl", "Alt", "Space"] elsewhere. */
export function keycapsOf(shortcut, isMac) {
  const parts = shortcut.split('+')
  if (!isMac) return parts
  return parts.map((part) => MAC_KEYCAPS[part] ?? part)
}

const MENU_KINDS = new Set(['switch', 'shortcut', 'action', 'choice'])

/**
 * The Hide item's label: plain while the shortcut works, which the item above already shows,
 * otherwise with the way back. The shell's hideLabel says the same.
 */
export function hideLabelOf(label, preferences, packaged) {
  if (!preferences.shortcutProblem) return label
  return `${label} (${packaged ? 'open the app again to bring it back' : 'agnostic-ai companion brings it back'})`
}

/** The update entry's label in its state; the shell's updateLabel says the same. */
export function updateLabelOf(label, update) {
  if (update.state === 'checking') return 'Checking for updates…'
  if (offersUpdate(update)) return `Update to v${update.version}`
  if (update.state === 'updating') return `Updating to v${update.version}…`
  return label
}

export function offersUpdate(update) {
  return update.state === 'available' || (update.state === 'failed' && !update.manual)
}

/**
 * Shows the newest update status. since() returns a show for a read started now,
 * which drops the reply when an update event arrived while it was read.
 */
export function updateFeed(show) {
  let events = 0
  return {
    event(update) {
      events += 1
      show(update)
    },
    since() {
      const at = events
      return (update) => {
        if (events === at) show(update)
      }
    },
  }
}

const UPDATE_STEPS = {
  downloading: (update) => `Downloading v${update.version}…`,
  verifying: () => 'Checking the download…',
  restarting: () => 'Restarting…',
}

/**
 * What the panel says about the update: {text, retry?, log?, command?, releasePage?}, or undefined when there is nothing to say.
 * A check the companion made on its own says nothing once it ends.
 */
export function updateMessageOf(update) {
  const note = olderCLINoteOf(update)
  const withNote = (text) => (note ? { text: `${text} ${note.text}`, command: note.command } : { text })
  const needsCheck = update.state === 'failed' && update.manual
  if (update.result === 'release-changed') return { text: update.reason, log: update.log }
  if (update.result === 'command-missing') {
    return {
      text: update.terminal
        ? 'The agnostic-ai command that updates this companion could not run. Repair that installation or reopen the companion from it, then check for updates again.'
        : 'The app was moved or changed while it ran, so it cannot check for updates. Quit it, open the app again, then check for updates.',
      log: update.log,
      releasePage: true,
    }
  }
  const unreachable = 'Could not check for updates. Check your connection and try again.'
  if (update.result === 'unreachable' && (update.state !== 'failed' || needsCheck)) {
    return needsCheck ? { text: unreachable, releasePage: true, log: update.log } : withNote(unreachable)
  }
  if (update.result === 'latest') {
    const current = runningVersionOf(update)
    return withNote(`No newer version is available for this computer. ${current ? `You have v${current}.` : 'This is a development build, so it has no version of its own.'}`)
  }
  if (update.state === 'checking') return { text: 'Checking for updates…' }
  if (update.state === 'updating') return { text: UPDATE_STEPS[update.step]?.(update) ?? `Updating to v${update.version}…` }
  if (update.state === 'failed') {
    const text = `The update did not finish: ${update.reason}.`
    if (needsCheck) return { text: `${text} Check for updates again to see the current options.`, log: update.log, releasePage: true }
    const failed = { text: update.result === 'unreachable' ? `${text} ${unreachable}` : text, retry: true, log: update.log, releasePage: true }
    return update.command ? { ...failed, command: update.command } : failed
  }
  return note
}

/** The note about a separate agnostic-ai command older than the disk image app, or undefined. */
function olderCLINoteOf(update) {
  if (!update.olderCLI) return undefined
  const { path, version, command } = update.olderCLI
  const current = runningVersionOf(update)
  return { text: `The agnostic-ai command at ${path} is v${version}, older than this app${current ? ` (v${current})` : ''}. Run this in a terminal to upgrade it.`, command }
}

/** The release this companion runs, without a leading v, or undefined in a build made by hand, which has none. */
function runningVersionOf(update) {
  const version = update.current?.replace(/^v/, '')
  return version && version !== 'dev' ? version : undefined
}

/** The question before an update: {title, body, go?, command?, releasePage?}. */
export function updateConfirmOf(update) {
  if (update.manual) {
    const title = `Update to v${update.version}`
    if (!update.command) {
      return {
        title,
        body: 'Use the package manager you installed agnostic-ai with. Then use the updated command line tool to reinstall the companion.',
        releasePage: true,
      }
    }
    const shell = update.commandShell ?? 'a terminal'
    return {
      title,
      body: `The companion cannot run this update itself. Run this in ${shell}: it updates the command line tool and the companion together. The release page lists what changed.`,
      go: 'Copy command',
      command: update.command,
      releasePage: true,
    }
  }
  const body = update.terminal
    ? 'Runs agnostic-ai upgrade: it upgrades the command line tool the way you installed it, then replaces and restarts the companion. Your settings and chats stay.'
    : 'The app and its command line tool are replaced together. Your settings and chats stay. The companion is gone for a few seconds while it restarts.'
  return { title: `Update to v${update.version} and restart?`, body, go: 'Update and restart' }
}

/** The version in the footer: {text, spoken, mark?, title?}. The last two are set in a build past a release. */
export function installedVersionOf(update) {
  const version = runningVersionOf(update)
  if (!version) return { text: 'dev', spoken: 'agnostic-ai Companion development build' }
  if (update.devBuild) {
    const named = update.devBuild === 'dev' ? '' : ` ${update.devBuild}`
    return { text: `v${version}`, mark: 'dev', spoken: `agnostic-ai Companion version ${version}, development build`, title: `Development build${named}, not a published release` }
  }
  return { text: `v${version}`, spoken: `agnostic-ai Companion version ${version}` }
}

/** The settings button's name while an update is known, or undefined when there is none. */
export function updateBadgeOf(update) {
  if (!update.version || update.state === 'updating' || (update.state === 'failed' && update.manual)) return undefined
  return `Settings: update to v${update.version} available`
}

/**
 * The settings menu's rows, from menu.json and the shell's replies:
 * {id, label, kind, hint?, value, disabled?}. A switch's value is its
 * entry in the appearance or the preferences; a shortcut's is its keys, the preference of the same id.
 * The approvals rows read the server's settings document. A choice's value is one of its choices.
 * Hide's label names the way back. The update entry shows when the companion can check for a release.
 */
export function menuRowsOf(items, { preferences, appearance, mailbox, approvals, packaged, update = { state: 'unavailable' } }, isMac = false) {
  const values = { ...appearance, ...preferences, ...mailbox, approvalsMode: approvals?.approvals?.mode, approvalsCompanion: approvals?.approvals?.companion }
  const updates = new Set(['update', 'checkForUpdates'])
  return items.filter((item) => !updates.has(item.id) || update.state !== 'unavailable').map((item) => {
    if (!MENU_KINDS.has(item.kind)) throw new Error(`the menu item ${item.id} has the unknown kind ${item.kind}`)
    let value
    if (item.kind === 'choice') {
      if (!item.choices?.some((choice) => choice.value === values[item.id])) return { ...item, unavailable: true }
      return { ...item, value: values[item.id] }
    }
    if (item.page && item.kind === 'switch' && typeof values[item.id] !== 'boolean') return { ...item, unavailable: true }
    if (item.kind === 'switch') {
      if (typeof values[item.id] !== 'boolean') throw new Error(`no value for ${item.id}`)
      value = values[item.id]
    }
    if (item.kind === 'shortcut') {
      if (typeof preferences[item.id] !== 'string') throw new Error(`no keys for ${item.id}`)
      value = preferences[item.id]
    }
    if (item.id === 'hide') return { ...item, label: hideLabelOf(item.label, preferences, packaged), value }
    if (item.id === 'update') return { ...item, label: updateLabelOf(item.label, update), value, disabled: update.state === 'checking' || update.state === 'updating' }
    return { ...item, value }
  })
}

const listed = new Intl.ListFormat('en', { type: 'conjunction' })

/** Why some tools list nothing: their store needs a command this computer lacks, such as sqlite3 on Windows. */
export function missingToolsNoteOf(view) {
  const lacking = (view.tools ?? []).filter((tool) => tool.needs)
  if (lacking.length === 0) return undefined
  const commands = [...new Set(lacking.map((tool) => tool.needs))]
  return `${listed.format(lacking.map((tool) => tool.label))} chats are missing: reading them needs the ${listed.format(commands)} command.`
}

/** The question before a mode that answers prompts for the person: {title, body, go}. Undefined for ask, which saves at once. */
export function approvalsConfirmOf(mode) {
  if (mode === 'edits') {
    return {
      title: 'Auto-accept project edits?',
      body: 'Supported tools can create files and replace file contents in your project. Commands, protected paths and other permission requests still need your approval.',
      go: 'Turn on',
    }
  }
  if (mode === 'review') {
    return {
      title: 'Let the tool\'s reviewer decide?',
      body: 'Your tools\' own reviewers answer the permission prompts they can judge. The rest still reach you.',
      go: 'Turn on',
    }
  }
  if (mode === 'yolo') {
    return {
      title: 'Approve every call for you?',
      body: 'agnostic-ai approves every tool call for you, one at a time, including deletes, pushes, network access and reads of credential files, and picks the first option of every question. Only your own rules still ask: always-ask, your tools\' ask rules and protected paths. Use it only where a mistake is cheap, such as a sandbox.',
      go: 'Turn on',
    }
  }
  return undefined
}

const APPROVALS_TOOL_LABELS = { ...TOOL_LABELS, kiro: 'Kiro', qwen: 'Qwen Code', qoder: 'Qoder' }

const approvalsToolLabelOf = (tool) => APPROVALS_TOOL_LABELS[tool] ?? tool

const missingApprovalSetup = 'the hook is not installed'

// The part of approvals status's note on an unset mode key that sync --scope user writes for Supervised or Auto-accept edits.
const UNSET_ASK_NOTE = 'run sync --scope user to write'

export function companionApprovalsNeedSetup(doc) {
  return Boolean(doc?.approvals?.companion && (
    doc.approvals.problem || doc.approvals.companionUnavailable || Object.keys(doc.approvals.companionSetup ?? {}).length || doc.sync?.reasons?.some((reason) =>
      /^(claude|codex): the hook is not installed/.test(reason) || reason === 'approvals is not in builtins in the home config')
  ))
}

function approvalSetupLine(reasons) {
  const missing = reasons.filter((reason) => reason.split(': ')[1]?.startsWith(missingApprovalSetup))
    .map((reason) => approvalsToolLabelOf(reason.split(': ')[0]))
  if (missing.length === 0 || missing.length !== reasons.length) return 'Approval changes still need setup.'
  return `${listed.format(missing)} ${missing.length === 1 ? 'needs' : 'need'} setup.`
}

function approvalProblemText(reason) {
  if (reason === 'no supported edit hook') return 'Auto-accept edits is unavailable for this tool'
  if (reason.startsWith('Codex has not trusted the hook')) return 'Allow permission requests in Codex’s /hooks screen'
  if (reason.startsWith('the Codex permission entry changed since you trusted it')) return 'Trust the permission entry again in Codex’s /hooks screen'
  if (/\bhooks?\b|\bsync\b/i.test(reason)) return 'Check its permission settings in the dashboard'
  return reason
}

const counted = (n, one, many) => `${n} ${n === 1 ? one : many}`

/**
 * The status line under the approvals rows, from the settings document: `{ lines, apply }`. The lines say why the
 * asked mode is not in effect yet, which tools still ask and why, how many tools and folders have their own mode,
 * and which shared keys a local block hides. `apply` offers Finish setup when tool settings can be updated.
 */
export function approvalsStatusOf(doc) {
  const approvals = doc?.approvals
  if (!approvals) return { lines: [], apply: false }
  const lines = []
  if (approvals.problem) lines.push('The approvals settings could not be read. Check them in the dashboard.')
  if (doc.sync?.needed) lines.push(approvalSetupLine(doc.sync.reasons))
  if (approvals.companionUnavailable) lines.push('Add Claude Code or Codex to your configured tools to answer requests from the companion.')
  for (const [tool, setup] of Object.entries(approvals.companionSetup ?? {})) {
    if (setup === 'trust') lines.push('Open /hooks in Codex and trust the permission entry.')
    if (setup === 'retrust') lines.push('The Codex permission entry changed since you trusted it. Open /hooks in Codex and trust it again.')
    if (setup === 'disabled') lines.push('Open /hooks in Codex and enable the permission entry.')
    if (setup === 'reviewer') lines.push('Auto-review turns off companion answers for Codex. Set Codex to Supervised to answer from the companion.')
    if (setup === 'unavailable') lines.push('Check permissions in ' + approvalsToolLabelOf(tool) + '’s settings before answering from the companion.')
  }
  const fixed = new Set(doc.sync?.reasons ?? [])
  const asking = (approvals.tools ?? []).filter((tool) => tool.mode !== 'ask' && tool.effective === 'ask' && tool.reason && !approvals.companionSetup?.[tool.tool] && !fixed.has(`${tool.tool}: ${tool.reason}`))
  for (const tool of asking.slice(0, 3)) lines.push(`${approvalsToolLabelOf(tool.tool)} still asks: ${approvalProblemText(tool.reason)}.`)
  if (asking.length > 3) lines.push(`${counted(asking.length - 3, 'more tool still asks', 'more tools still ask')}.`)
  const { tools = 0, projects = 0 } = approvals.overrides ?? {}
  if (tools + projects > 0) {
    const parts = [tools > 0 && counted(tools, 'tool', 'tools'), projects > 0 && counted(projects, 'folder', 'folders')].filter(Boolean)
    lines.push(`${parts.join(' and ')} ${tools + projects === 1 ? 'has its' : 'have their'} own mode. Edit them in the dashboard.`)
  }
  if (approvals.shadowed?.length) lines.push(`Your local home config hides ${listed.format(approvals.shadowed)} from the shared one.`)
  const auto = (approvals.tools ?? []).filter((tool) => (tool.mode === 'ask' || tool.mode === 'edits') && tool.notes?.some((line) => line.includes(UNSET_ASK_NOTE)))
  if (auto.length) lines.push(`${listed.format(auto.map((tool) => approvalsToolLabelOf(tool.tool)))} may still answer prompts with ${auto.length === 1 ? 'its' : 'their'} own auto mode until you finish setup.`)
  return { lines, apply: Boolean(doc.sync?.needed) || auto.length > 0 }
}

/** The question before a sync from the menu: {title, body, files, go?}. With no file to change there is nothing to confirm. */
export function syncConfirmOf(plan) {
  const files = (plan.files ?? []).map((file) => `${file.change} ${file.path}`)
  if (files.length === 0) return { title: 'Nothing to apply', body: 'Your tools already match your user configuration.', files }
  return {
    title: 'Finish setup?',
    body: 'Review all pending changes to your tool settings, including approvals, before applying them.',
    files,
    commands: plan.commands ?? [],
    notes: plan.notes ?? [],
    go: 'Apply',
  }
}

/** What the menu says after a sync: how many files it wrote, then its notes, such as the Codex trust step. */
export function syncResultOf(reply) {
  const written = reply.written?.length ?? 0
  return [written === 0 ? 'Nothing needed writing.' : `Applied: ${counted(written, 'file', 'files')} written.`, ...(reply.notes ?? [])].join(' ')
}

/** Why a sync from the menu failed, with the command that does it by hand. */
export function syncFailureOf(error) {
  return error.command ? `${error.message} Run ${error.command} in a terminal.` : error.message
}

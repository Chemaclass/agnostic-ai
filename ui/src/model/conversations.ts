// The Conversations page groups and nests rows by what needs attention.

import { groupOf, groupRows, HELPER_WAITING_LABEL, HELPERS_SHOWN, keyOf as conversationKey, listedHelpersOf, needsReason, PLAIN_KINDS, quietAgeOf, runsOnOf, TOOL_LABELS } from '../../../companion/frontend/session-list.mjs'
import type { GroupId, Placement, StateGroupId } from '../../../companion/frontend/session-list.mjs'
import type { Conversation, ConversationActivity, ConversationApp, ConversationHelper, ConversationOpenReply, ConversationOpenRequest, ConversationProcessRef, ConversationRoute, ConversationSource, ConversationState, ConversationTool, ConversationsView, PlanLimit, StuckShell, TokenCounts } from '../contract'
import { plural } from './format'

export { runsOnOf }

const APP_LABELS = {
  cli: 'Terminal',
  ide: 'Editor',
  desktop: 'Desktop app',
  background: 'Background',
  cloud: 'Cloud',
  chat: 'Chat',
  cowork: 'Cowork',
} satisfies Record<ConversationApp, string>

/** Where the chat lives, in words; an app this client does not know shows its raw name. */
export function appLabel(app: ConversationApp): string {
  return Object.hasOwn(APP_LABELS, app) ? APP_LABELS[app] : app
}

type WithheldField = NonNullable<Conversation['withheld']>[number]

const WITHHELD_LABELS = {
  title: 'Title',
  opening: 'Opening',
  prompt: 'Last prompt',
  reply: 'Latest reply',
} satisfies Record<WithheldField, string>

export function withheldLabel(field: WithheldField): string {
  return WITHHELD_LABELS[field]
}

export const WITHHELD_NOTE = 'Hidden: may hold a credential'

interface ToolChoice {
  tool: ConversationTool
  label: string
  description: string
}

export function toolChoices(sources: ConversationSource[]): ToolChoice[] {
  return sources.filter((source) => source.found).map((source) => ({
    tool: source.tool,
    label: source.label,
    description: `Show ${source.label} conversations.${source.note ? ` ${source.note}` : ''}`,
  }))
}

export function missingToolNotes(sources: ConversationSource[]): string[] {
  return [...new Set(sources.flatMap(({ found, note }) => !found && note?.trim() ? [note.trim()] : []))]
}

export const CONVERSATION_PLACES = [
  { id: 'all', label: 'All', title: 'Every conversation' },
  { id: 'local', label: 'Local', title: 'Conversations on this machine' },
  { id: 'cloud', label: 'Cloud', title: "Conversations that run in a tool's cloud" },
] as const

export type PlaceFilter = (typeof CONVERSATION_PLACES)[number]['id']

function inPlace(conversation: Conversation, place: PlaceFilter): boolean {
  const online = conversation.app === 'cloud' || conversation.app === 'chat'
  if (place === 'local') return !online
  if (place === 'cloud') return online || conversation.cloud !== undefined
  return true
}

export function conversationSearchStatus(searching: boolean, total: number | undefined, kept: number, loaded: number, filtered: boolean): string {
  if (searching) return 'Searching…'
  if (filtered) return `${kept} of ${plural(loaded, 'loaded conversation')} ${kept === 1 ? 'matches' : 'match'}.`
  if (total !== undefined) return `${plural(total, 'conversation')} ${total === 1 ? 'matches' : 'match'}.`
  return ''
}

// The server cuts long titles and prompts, so the closing tag may be gone.
const SHELL_INPUT = /^\s*<bash-input>([\s\S]*?)(?:<\/bash-input>\s*)?$/

/** A title or prompt as the row shows it: a shell command the person typed reads as "! command". */
export interface ChatText {
  text: string
  shell: boolean
}

export function chatText(raw: string): ChatText {
  const shell = SHELL_INPUT.exec(raw)
  if (shell) return { text: `! ${shell[1].trim()}`, shell: true }
  return { text: raw.trim(), shell: raw.trim().startsWith('! ') }
}

/** The last prompt to show under the title, unless it says the same thing. */
export function shownPrompt(title: ChatText, prompt: string | undefined): ChatText | undefined {
  if (!prompt) return undefined
  const shown = chatText(prompt)
  if (shown.text === '' || shown.text === title.text) return undefined
  return shown
}

// A time that does not parse sorts last.
function writtenAt(row: Pick<Conversation, 'updatedAt'>): number {
  const time = Date.parse(row.updatedAt)
  return Number.isNaN(time) ? Number.NEGATIVE_INFINITY : time
}

function newestFirst(a: Pick<Conversation, 'updatedAt'>, b: Pick<Conversation, 'updatedAt'>): number {
  const first = writtenAt(a)
  const second = writtenAt(b)
  if (first === second) return 0
  return first > second ? -1 : 1
}

/** Every loaded week as one list: one row per tool and id, the later page's copy winning, newest first. groupConversations puts the rows needing attention on top. */
export function mergePages(pages: Pick<ConversationsView, 'conversations'>[]): Conversation[] {
  const rows = new Map<string, Conversation>()
  for (const page of pages) {
    for (const conversation of page.conversations) rows.set(conversationKey(conversation), conversation)
  }
  return [...rows.values()].sort(newestFirst)
}

/** A working local row's CPU reading, where 100 is one core; undefined when it is under 1% of the machine. */
function measuredCPU({ activity, app, cpuPercent, live, state, workingSubagents }: Conversation, cores: number | undefined): number | undefined {
  const working = activity === 'working' || ((!activity || activity === 'idle') && state === 'working' && (workingSubagents ?? 0) > 0)
  if (!live || !working || app === 'cloud' || app === 'chat' || app === 'cowork') return undefined
  if (state === 'blocked' || state === 'completed' || state === 'dormant') return undefined
  if (!cpuPercent || !cores) return undefined
  return cpuPercent >= cores ? cpuPercent : undefined
}

/** A figure that shows never reads as 0.0 cores, which a machine with few cores would give. */
const shownCoreTenths = (percent: number) => Math.max(Math.round(percent / 10), 1)
const coresText = (tenths: number) => (tenths / 10).toFixed(1)
const ofCores = (tenths: number, cores: number) => `${coresText(tenths)} of ${cores} ${cores === 1 ? 'core' : 'cores'}`

/** The row and the total share one unit: a share of the whole machine. */
export function conversationCPU(conversation: Conversation, cores: number | undefined): string | undefined {
  const used = measuredCPU(conversation, cores)
  return used === undefined || !cores ? undefined : `CPU ${Math.round(used / cores)}%`
}

export function conversationCPUTooltip(conversation: Conversation, cores: number | undefined): string | undefined {
  const used = measuredCPU(conversation, cores)
  if (used === undefined || !cores) return undefined
  const all = shownCoreTenths(used)
  const own = Math.min(conversation.cpuAgentPercent ?? 0, used)
  // The agent takes its share of the shown total, so the two parts always add up to it.
  const agent = Math.round(all * own / used)
  return `${ofCores(all, cores)}. Agent ${coresText(agent)}, commands it started ${coresText(all - agent)}.`
}

type CPUTotals = Pick<ConversationsView, 'cpuTotalPercent' | 'cpuCores'> | undefined

function cpuTotalShare(view: CPUTotals): number {
  const { cpuTotalPercent, cpuCores } = view ?? {}
  if (!cpuTotalPercent || !cpuCores) return 0
  return Math.round(cpuTotalPercent / cpuCores)
}

export function conversationCPULoad(view: CPUTotals): string | undefined {
  const share = cpuTotalShare(view)
  return share >= 1 ? `agents CPU ${share}%` : undefined
}

export function conversationCPULoadTooltip(view: CPUTotals): string | undefined {
  if (!view?.cpuTotalPercent || !view.cpuCores || cpuTotalShare(view) < 1) return undefined
  return `All working sessions use ${ofCores(shownCoreTenths(view.cpuTotalPercent), view.cpuCores)}. Other programs are not counted.`
}

const COUNT_UNITS = ['', 'K', 'M', 'B']

/** A count in a few characters: `980`, `12.3K`, `458K`, `12.4M`, `1.2B`. */
export function compactCount(value: number): string {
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

function tokenSum(tokens: TokenCounts | undefined): number {
  return tokens ? tokens.input + tokens.cacheRead + tokens.cacheWrite + tokens.output : 0
}

function tokenParts({ input, cacheRead, cacheWrite, output }: TokenCounts): string {
  const exact = (value: number) => value.toLocaleString('en-US')
  return `${exact(input)} new input, ${exact(cacheRead)} read from cache, ${exact(cacheWrite)} written to cache, ${exact(output)} output`
}

export function conversationTokens({ tokensToday }: Conversation): string | undefined {
  const sum = tokenSum(tokensToday)
  return sum > 0 ? `${compactCount(sum)} tokens` : undefined
}

export function conversationTokensTooltip({ tokensToday }: Conversation): string | undefined {
  return tokensToday && tokenSum(tokensToday) > 0 ? `Tokens since midnight: ${tokenParts(tokensToday)}.` : undefined
}

type TokenTotals = Pick<ConversationsView, 'tokensTodayTotal'> | undefined

export function conversationTokensTotal(view: TokenTotals): string | undefined {
  const sum = tokenSum(view?.tokensTodayTotal)
  return sum > 0 ? `${compactCount(sum)} tokens today` : undefined
}

export function conversationTokensTotalTooltip(view: TokenTotals): string | undefined {
  const total = view?.tokensTodayTotal
  return total && tokenSum(total) > 0 ? `All Claude Code and Codex sessions since midnight: ${tokenParts(total)}. Other tools record no tokens.` : undefined
}

function windowLabel(minutes: number): string {
  if (minutes % 1440 === 0) return `${minutes / 1440}-day`
  if (minutes % 60 === 0) return `${minutes / 60}-hour`
  return `${minutes}-minute`
}

function timeUntil(ms: number): string {
  const minutes = Math.max(1, Math.ceil(ms / 60_000))
  if (minutes < 60) return `${minutes} min`
  if (minutes < 48 * 60) {
    const hours = Math.floor(minutes / 60)
    const rest = minutes % 60
    return rest === 0 ? `${hours} h` : `${hours} h ${rest} min`
  }
  const hours = Math.ceil(minutes / 60)
  const days = plural(Math.floor(hours / 24), 'day')
  return hours % 24 === 0 ? days : `${days} ${hours % 24} h`
}

type PlanLimitView = Pick<ConversationsView, 'planLimit'> | undefined

function currentPlanLimit(view: PlanLimitView, now: Date): PlanLimit | undefined {
  const limit = view?.planLimit
  return limit && Date.parse(limit.resetsAt) > now.getTime() ? limit : undefined
}

/** The plan-limit share Codex last recorded, such as `Codex plan 43% used`; none once its window reset. */
export function conversationPlanLimit(view: PlanLimitView, now: Date): string | undefined {
  const limit = currentPlanLimit(view, now)
  return limit ? `Codex plan ${Math.round(limit.usedPercent)}% used` : undefined
}

export function conversationPlanLimitTooltip(view: PlanLimitView, now: Date): string | undefined {
  const limit = currentPlanLimit(view, now)
  if (!limit) return undefined
  const used = Number(limit.usedPercent.toFixed(1))
  return `Codex last recorded ${used}% of its ${windowLabel(limit.windowMinutes)} limit used. It resets in ${timeUntil(Date.parse(limit.resetsAt) - now.getTime())}. Codex does not record the account, so with two logins this is the one that ran last.`
}

/** Whether two first pages have the same visible content, ignoring when they were read. */
export function sameFirstPage(a: ConversationsView, b: ConversationsView): boolean {
  if (a.cloudNote !== b.cloudNote || a.cpuRefreshSeconds !== b.cpuRefreshSeconds ||
    a.cpuTotalPercent !== b.cpuTotalPercent || a.cpuCores !== b.cpuCores) return false
  const shown = (view: ConversationsView) => JSON.stringify([view.tools, view.conversations, view.needsYou, view.openCodeCatalog, view.tokensTodayTotal, view.planLimit, view.next !== undefined])
  return shown(a) === shown(b)
}

export type ToolFilter = ConversationTool | 'all'

/** Hover text for the config folder tag on a Claude Code row. */
export const CONFIG_DIR_TITLE = 'Claude Code config folder'

/** The tag a Claude Code row shows for its config folder; none unless the server named one. */
export function configDirTag(conversation: Conversation): { text: string; title: string } | undefined {
  return conversation.configDir ? { text: conversation.configDir, title: CONFIG_DIR_TITLE } : undefined
}

function searchParts(conversation: Conversation): string[] {
  return [chatText(conversation.title).text, conversation.folder ?? '', conversation.branch ?? '', chatText(conversation.prompt ?? '').text, conversation.reply ?? '']
}

/** Matches the selected place and tool, and every search word in the displayed title, folder, branch, prompt or reply. */
export function filterConversations(conversations: Conversation[], query: string, tool: ToolFilter, place: PlaceFilter = 'all'): Conversation[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  return conversations.filter((conversation) => {
    const toolMatches = tool === 'all' || conversation.tool === tool
    const text = searchParts(conversation).join('\n').toLowerCase()
    return toolMatches && inPlace(conversation, place) && words.every((word) => text.includes(word))
  })
}

/** A tool button toggles its tool: pressing the chosen one again shows every tool. */
export function toggleTool(current: ToolFilter, tool: ConversationTool): ToolFilter {
  return current === tool ? 'all' : tool
}

const GROUP_LABELS = {
  pinned: 'Pinned',
  'needs-you': 'Needs you',
  working: 'Working',
  active: 'Active',
  archived: 'Archived',
} satisfies Record<GroupId, string>

interface ConversationGroup {
  id: GroupId
  label: string
  conversations: Conversation[]
  under: ReadonlyMap<string, Conversation>
}

export function conversationGroupOf(conversation: Conversation): StateGroupId {
  return groupOf(conversation) ?? (conversation.live ? 'active' : 'archived')
}

export type ConversationPlacement = Placement

export function groupConversations(conversations: Conversation[], _now?: Date, editing?: ConversationPlacement): ConversationGroup[] {
  const ordered = [...conversations].sort(newestFirst)
  // Moving the row to another section would unmount its open editor.
  return groupRows(ordered, { group: conversationGroupOf, placement: editing }).map(({ id, rows, under }) => ({
    id, label: GROUP_LABELS[id], conversations: rows, under,
  }))
}

interface LiveBadge {
  label: string
  /** The badge tone: amber when the agent waits for the person. */
  tone: 'permitted' | 'approval'
  /** The full sentence, for the title and screen readers. */
  description: string
}

const ACTIVITY_BADGES = {
  working: { label: 'Working', tone: 'permitted', description: 'Open now: the agent is working' },
  waiting: { label: 'Waiting for you', tone: 'approval', description: 'Open now: the agent is waiting for you' },
} satisfies Partial<Record<ConversationActivity, LiveBadge>>

/** A live activity chip. A wait read from silence says how long nothing came instead. */
export function liveBadge(conversation: Conversation, now: Date): LiveBadge | undefined {
  if (conversation.waiting?.for === 'shell') return undefined
  const { activity } = conversation
  if (activity === 'waiting') return quietBadge(conversation, now) ?? ACTIVITY_BADGES.waiting
  if (activity === 'working') return ACTIVITY_BADGES[activity]
  return undefined
}

function quietBadge(conversation: Conversation, now: Date): LiveBadge | undefined {
  const quiet = quietFor(conversation, now)
  if (!quiet) return undefined
  const { count, unit, text: label } = quiet
  if (count === 0) return { label, tone: 'approval', description: 'Open now: nothing written lately, so it may be waiting for you' }
  return { label, tone: 'approval', description: `Open now: nothing written for ${plural(count, unit)}, so it may be waiting for you` }
}

function quietFor(conversation: Conversation, now: Date) {
  return quietAgeOf(conversation.quietSince, now.getTime())
}

const STATE_BADGES = {
  unread: { label: 'New reply', tone: 'approval', description: 'Something was written since you last opened it' },
  completed: { label: 'Archived', tone: 'neutral', description: 'You archived it; it comes back with a new message or when it starts working' },
} satisfies Partial<Record<ConversationState, StateBadge>>

const RESUMED_UNREAD: StateBadge = { label: 'Unread', tone: 'approval', description: 'It was resumed with a reply from before that you have not read. Opening it here clears this.' }

interface StateBadge {
  label: string
  tone: 'approval' | 'neutral' | 'permitted'
  description: string
}

export function stateBadge(state: ConversationState | undefined, unread?: boolean, group?: StateGroupId): StateBadge | undefined {
  if (state === 'unread' || state === 'completed') return STATE_BADGES[state]
  if (state === 'active' && unread) return RESUMED_UNREAD
  if (group === undefined) return undefined
  if (group === 'working') return ACTIVITY_BADGES.working
  const label = GROUP_LABELS[group]
  return { label, tone: group === 'needs-you' ? 'approval' : 'neutral', description: label }
}

/** "just now", "12 min ago", "3 h ago", "2 days ago", then the date. */
export function relativeTime(iso: string, now: Date): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  const minutes = Math.floor((now.getTime() - date.getTime()) / 60_000)
  if (minutes < 1) return 'just now'
  if (minutes < 60) return `${minutes} min ago`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} h ago`
  const days = Math.floor(hours / 24)
  if (days < 7) return `${plural(days, 'day')} ago`
  const sameYear = date.getFullYear() === now.getFullYear()
  return date.toLocaleDateString(undefined, sameYear ? { day: 'numeric', month: 'short' } : { day: 'numeric', month: 'short', year: 'numeric' })
}

function workingElapsed(since: string | undefined, now: Date): number | undefined {
  if (typeof since !== 'string') return undefined
  const elapsed = now.getTime() - Date.parse(since)
  return Number.isFinite(elapsed) && elapsed >= 0 ? elapsed : undefined
}

function workingTime(elapsed: number): string {
  const minutes = Math.floor(elapsed / 60_000)
  if (minutes === 0) return 'working <1m'
  if (minutes < 60) return `working ${minutes}m`
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  return rest === 0 ? `working ${hours}h` : `working ${hours}h ${rest}m`
}

export function conversationTime(conversation: Conversation, now: Date): { dateTime: string; label: string } {
  const { activity, workingSince, updatedAt } = conversation
  if (activity === 'working' && workingSince !== undefined) {
    const elapsed = workingElapsed(workingSince, now)
    if (elapsed !== undefined) return { dateTime: workingSince, label: workingTime(elapsed) }
  }
  return { dateTime: updatedAt, label: relativeTime(updatedAt, now) }
}

export function nextWorkingMinute(conversations: Conversation[], now: Date): number | undefined {
  let nearest = Infinity
  const include = (since: string | undefined) => {
    const elapsed = workingElapsed(since, now)
    if (elapsed !== undefined) nearest = Math.min(nearest, now.getTime() + 60_000 - (elapsed % 60_000))
  }
  for (const conversation of conversations) {
    if (conversation.activity === 'working') include(conversation.workingSince)
    for (const helper of conversation.helpers ?? []) {
      if (helper.state === 'working') include(helper.workingSince)
    }
  }
  return Number.isFinite(nearest) ? nearest : undefined
}

/** The resume command a row offers to copy. A running session gets none: running it would start a second copy. */
export function rowCommand(route: ConversationRoute): string | undefined {
  if (route.kind === 'focus') return undefined
  return route.command
}

/** The command left after an open could not reach its target, unless the row already offers it. */
export function replyCommand(reply: ConversationOpenReply, route: ConversationRoute): string | undefined {
  if (!reply.command || (reply.opened && reply.reached !== 'parent')) return undefined
  if (reply.command === rowCommand(route)) return undefined
  return reply.command
}

/** The page's answer to "Where did you leave off?": the open chats and how many wait, else when the last one ran. */
export function conversationsVerdict(conversations: Conversation[], now: Date, olderWeeks: boolean, needsYou?: number): string {
  if (needsYou !== undefined) {
    if (needsYou === 0) return 'No chats need you.'
    return needsYou === 1 ? 'One chat needs you.' : `${needsYou} chats need you.`
  }
  const open = conversations.filter((conversation) => conversation.live)
  if (open.length > 0) {
    // A wait read from silence is not said as a certain wait.
    const waits = open.filter((conversation) => conversation.activity === 'waiting')
    const quiet = waits.filter((conversation) => quietFor(conversation, now)).length
    const waiting = waits.length - quiet
    if (open.length === 1) return waiting ? 'One chat is open and waits for you.' : quiet ? 'One chat is open with no recent activity.' : 'One chat is open now.'
    const parts = [`${open.length} chats are open now`]
    if (waiting) parts.push(`${waiting} ${waiting === 1 ? 'waits' : 'wait'} for you`)
    if (quiet) parts.push(`${quiet} ${quiet === 1 ? 'has' : 'have'} no recent activity`)
    return `${parts.join('; ')}.`
  }
  const newest = conversations[0]
  if (newest) {
    const when = relativeTime(newest.updatedAt, now)
    return /ago$|^just now$/.test(when) ? `Your last chat was ${when}.` : `Your last chat was on ${when}.`
  }
  return olderWeeks ? 'No chat in the past week.' : 'No chats to show.'
}

export { HELPERS_SHOWN }

export function isConversationTool(value: unknown): value is ConversationTool {
  return typeof value === 'string' && Object.hasOwn(TOOL_LABELS, value)
}

export function conversationToolLabel(conversation: Conversation): string {
  if (conversation.tool === 'claude' && (conversation.app === 'chat' || conversation.app === 'cowork')) return 'Claude'
  return TOOL_LABELS[conversation.tool]
}

export function conversationPlaceLabel(conversation: Conversation): string | undefined {
  if (conversation.cloud) return 'Shared'
  if (conversation.app === 'cloud' || conversation.app === 'chat' || conversation.app === 'cowork') return APP_LABELS[conversation.app]
  return undefined
}

type ConversationRef = Pick<Conversation, 'tool' | 'id'>
type ConversationName = (ref: ConversationRef) => string | undefined

export function needsYouReason(conversation: Conversation, now: Date, nameOf?: ConversationName): string | undefined {
  return needsReason(conversation, now.getTime(), nameOf)?.text
}

/** The subagents a chat shows, those that work and those that wait on their own background work, newest first, and how many more a "Show N more" button hides: HELPERS_SHOWN at most, or every one once the person asked for all. */
export function helperRows(conversation: Conversation, showAll: boolean): { rows: ConversationHelper[]; more: number } {
  const ordered = listedHelpersOf(conversation).sort(newestFirst)
  if (showAll || ordered.length <= HELPERS_SHOWN) return { rows: ordered, more: 0 }
  return { rows: ordered.slice(0, HELPERS_SHOWN), more: ordered.length - HELPERS_SHOWN }
}

/** A subagent's title; one whose tool gave none, or whose title may hold a credential, gets a neutral label. */
export function helperTitle(helper: ConversationHelper): string {
  return helper.title === '' ? 'Untitled subagent' : helper.title
}

/** "Claude Code · Explore · 12 min ago": the subagent's tool, its agent type when that says something, and how long it has been working or when it last wrote. One that waits on its own background work says so in place of the time. */
export function helperDetails(helper: ConversationHelper, now: Date): string {
  const parts = [TOOL_LABELS[helper.tool]]
  if (helper.kind && !PLAIN_KINDS.has(helper.kind)) parts.push(helper.kind)
  const ran = runsOnOf(helper)
  if (ran) parts.push(ran.label)
  if (helper.state === 'waiting') return [...parts, HELPER_WAITING_LABEL].join(' · ')
  const elapsed = helper.state === 'working' ? workingElapsed(helper.workingSince, now) : undefined
  parts.push(elapsed === undefined ? relativeTime(helper.updatedAt, now) : workingTime(elapsed))
  return parts.join(' · ')
}

/**
 * What a click on a subagent opens: a Codex thread opens itself, as a Codex chat does.
 * A Claude Code subagent runs inside its chat and has no place of its own, so its chat opens, naming the subagent.
 */
export function helperOpenRequest(parent: Conversation, helper: ConversationHelper, editor: string): ConversationOpenRequest {
  if (helper.tool === 'codex') return { tool: 'codex', id: helper.id, editor }
  return { tool: parent.tool, id: parent.id, editor, helper: helper.id }
}

export function helperTooltip(helper: ConversationHelper): string {
  const open = helper.tool === 'codex' ? 'Open this Codex thread' : 'Open the chat it runs in, and show how to reach this subagent'
  return [open, runsOnOf(helper)?.full].filter(Boolean).join('\n')
}

export function isConversationProcessRef(value: unknown): value is ConversationProcessRef {
  if (!value || typeof value !== 'object') return false
  const { pid, procStart } = value as Record<string, unknown>
  return typeof pid === 'number' && Number.isSafeInteger(pid) && pid > 1 && typeof procStart === 'string' && procStart.trim() !== ''
}

export function selectedStuckShell(shells: readonly StuckShell[], selected: StuckShell): StuckShell | undefined {
  return shells.find((shell) => shell.pid === selected.pid &&
    shell.procStart === selected.procStart &&
    shell.command === selected.command &&
    shell.since === selected.since &&
    shell.helperName === selected.helperName &&
    shell.processCount === selected.processCount)
}

export function shellWarning(shell: StuckShell, now: Date): string {
  const minutes = Math.max(0, Math.floor((now.getTime() - Date.parse(shell.since)) / 60_000))
  const hours = Math.floor(minutes / 60)
  const age = hours >= 24 ? plural(Math.floor(hours / 24), 'day')
    : hours > 0 ? plural(hours, 'hour')
    : minutes > 0 ? plural(minutes, 'minute')
    : 'less than a minute'
  const subject = shell.helperName ? `${shell.helperName} left a shell running` : 'Shell running'
  return `${subject} for ${age}`
}

// @ts-check

/** @typedef {'needs-you' | 'working' | 'active' | 'archived'} StateGroupId */
/** @typedef {'pinned' | StateGroupId} GroupId */
/** @typedef {{ tool: string, id: string }} SessionRef */
/** @typedef {{ for: string, tool?: string, detail?: string }} Wait */
/**
 * @typedef {SessionRef & {
 *   state?: string,
 *   waiting?: Wait,
 *   claimConflicts?: readonly unknown[],
 *   parent?: SessionRef,
 *   pinnedAt?: string,
 *   startedAt?: string,
 *   updatedAt: string,
 * }} SessionRow
 */
/** @typedef {{ key: string, group: GroupId }} Placement */
/**
 * @template {SessionRow} T
 * @typedef {{ rows: T[], under: Map<string, T> }} NestedRows
 */

/** @type {readonly GroupId[]} */
export const GROUP_ORDER = ['pinned', 'needs-you', 'working', 'active', 'archived']

export const TOOL_LABELS = {
  claude: 'Claude Code',
  codex: 'Codex',
  cursor: 'Cursor',
  chatgpt: 'ChatGPT',
}

export const HELPERS_SHOWN = 5
export const PLAIN_KINDS = new Set(['general-purpose', 'default'])

/** What a subagent's details say in place of a time while it waits on background work it started. */
export const HELPER_WAITING_LABEL = 'waiting on background work'

/**
 * The subagents a chat lists: those that work, and those that ended their turn and wait on background work of their own.
 * @template {{ state: string }} T
 * @param {{ helpers?: readonly T[] }} conversation
 */
export function listedHelpersOf(conversation) {
  return (conversation.helpers ?? []).filter((helper) => helper.state === 'working' || helper.state === 'waiting')
}

/** @param {SessionRef} row */
export function keyOf(row) {
  return `${row.tool}:${row.id}`
}

/** @type {Map<string, StateGroupId>} */
const GROUP_OF_STATE = new Map([
  ['blocked', 'needs-you'],
  ['unread', 'needs-you'],
  ['working', 'working'],
  ['active', 'active'],
  ['completed', 'archived'],
  ['dormant', 'archived'],
])

/** @param {string | undefined} state */
export function stateGroupOf(state) {
  return state === undefined ? undefined : GROUP_OF_STATE.get(state)
}

/** @param {Pick<SessionRow, 'state' | 'claimConflicts'>} row */
export function groupOf(row) {
  return row.claimConflicts?.length ? 'needs-you' : stateGroupOf(row.state)
}

/** @param {Pick<SessionRow, 'state' | 'claimConflicts'>} row */
export function needsPersonOf(row) {
  return groupOf(row) === 'needs-you'
}

/** @param {SessionRow} row */
function urgencyOf(row) {
  if (row.state === 'blocked' && row.waiting?.for === 'permission') return 0
  return row.state === 'blocked' || row.claimConflicts?.length ? 1 : 2
}

/** @param {Pick<SessionRow, 'parent' | 'pinnedAt'>} row */
export function pinnedOf(row) {
  return !row.parent && Boolean(row.pinnedAt)
}

/** @param {SessionRow} row */
function pinOrder(row) {
  if (!pinnedOf(row) || !row.pinnedAt) return undefined
  // Date.parse can round a fraction into the next second on JavaScriptCore.
  const parts = /^(.*\d{2}:\d{2}:\d{2})[.,](\d+)(Z|[+-]\d{2}:?\d{2})?$/i.exec(row.pinnedAt)
  const wholeSecond = parts ? `${parts[1]}${parts[3] ?? ''}` : row.pinnedAt
  const parsed = Date.parse(wholeSecond)
  if (!Number.isFinite(parsed)) return undefined
  const second = new Date(parsed).toISOString().slice(0, 19)
  const fraction = parts?.[2] ?? /[.,](\d+)/.exec(row.pinnedAt)?.[1] ?? ''
  return `${second}.${fraction.padEnd(9, '0')} ${keyOf(row)}`
}

const LOOP = Symbol('loop')

/**
 * Each parent path is walked once. A loop gives no top to any row leading to it.
 * @template {SessionRow} T
 * @param {readonly T[]} rows
 * @returns {(row: T) => T | typeof LOOP}
 */
function topsOf(rows) {
  /** @type {Map<string, T>} */
  const byKey = new Map()
  for (const row of rows) {
    const key = keyOf(row)
    if (!byKey.has(key)) byKey.set(key, row)
  }
  /** @type {Map<string, T | typeof LOOP>} */
  const tops = new Map()
  return (/** @type {T} */ row) => {
    /** @type {string[]} */
    const path = []
    const onPath = new Set()
    let at = row
    /** @type {T | typeof LOOP} */
    let top
    for (;;) {
      const key = keyOf(at)
      const known = tops.get(key)
      if (known !== undefined) {
        top = known
        break
      }
      path.push(key)
      onPath.add(key)
      const above = at.parent && byKey.get(keyOf(at.parent))
      if (!above) {
        top = at
        break
      }
      if (onPath.has(keyOf(above))) {
        top = LOOP
        break
      }
      at = above
    }
    for (const key of path) tops.set(key, top)
    return top
  }
}

/** @param {SessionRow} row */
function startedAt(row) {
  const time = Date.parse(row.startedAt ?? row.updatedAt)
  return Number.isNaN(time) ? -Infinity : time
}

/**
 * Rows nest one level under their highest visible ancestor. A first occurrence owns the children.
 * @template {SessionRow} T
 * @param {readonly T[]} rows
 * @returns {NestedRows<T>}
 */
function nestRows(rows) {
  const topOf = topsOf(rows)
  /** @type {Map<string, T>} */
  const under = new Map()
  /** @type {Map<T, T[]>} */
  const children = new Map()
  for (const row of rows) {
    const top = topOf(row)
    const key = keyOf(row)
    if (top === LOOP || keyOf(top) === key) continue
    under.set(key, top)
    const family = children.get(top)
    if (family) family.push(row)
    else children.set(top, [row])
  }
  /** @type {T[]} */
  const drawn = []
  for (const row of rows) {
    if (under.has(keyOf(row))) continue
    drawn.push(row)
    const family = children.get(row)
    if (!family) continue
    const sorted = family.map((child) => ({ child, time: startedAt(child), key: keyOf(child) }))
      .sort((a, b) => a.time !== b.time ? a.time - b.time : a.key === b.key ? 0 : a.key < b.key ? -1 : 1)
    for (const { child } of sorted) drawn.push(child)
  }
  return { rows: drawn, under }
}

/**
 * Rank each family by its most urgent row, in input order within a rank.
 * @template {SessionRow} T
 * @param {readonly T[]} rows
 * @returns {NestedRows<T>}
 */
export function attentionRows(rows) {
  const drawn = nestRows(rows)
  /** @type {{ rows: T[], urgency: number }[]} */
  const families = []
  for (const row of drawn.rows) {
    if (!drawn.under.has(keyOf(row))) families.push({ rows: [], urgency: Infinity })
    const family = families[families.length - 1]
    family.rows.push(row)
    family.urgency = Math.min(family.urgency, urgencyOf(row))
  }
  families.sort((a, b) => a.urgency - b.urgency)
  return { rows: families.flatMap((family) => family.rows), under: drawn.under }
}

/**
 * Group rows in the caller's list order. Pinned families keep pin order across states.
 * @template {SessionRow} T
 * @param {readonly T[]} rows
 * @param {{ group?: (row: T) => StateGroupId | undefined, placement?: Placement }} [options]
 */
export function groupRows(rows, { group = groupOf, placement } = {}) {
  /** @type {Record<GroupId, T[]>} */
  const groups = { pinned: [], 'needs-you': [], working: [], active: [], archived: [] }
  /** @param {T} row @param {GroupId | undefined} id */
  const add = (row, id) => {
    if (placement && keyOf(row) === placement.key) id = placement.group
    if (id !== undefined) groups[id].push(row)
  }
  /** @type {Map<T, string>} */
  const orders = new Map()
  for (const row of rows) {
    const order = pinOrder(row)
    if (order !== undefined) orders.set(row, order)
  }
  let regular = rows
  if (orders.size > 0) {
    const topOf = topsOf(rows)
    /** @type {{ row: T, order: string }[]} */
    const pinned = []
    /** @type {T[]} */
    const withoutPin = []
    for (const row of rows) {
      const top = topOf(row)
      const order = top === LOOP ? undefined : orders.get(top)
      if (order === undefined) withoutPin.push(row)
      else pinned.push({ row, order })
    }
    pinned.sort((a, b) => a.order === b.order ? 0 : a.order < b.order ? -1 : 1)
    for (const { row } of pinned) add(row, 'pinned')
    regular = withoutPin
  }
  for (const row of regular) add(row, group(row))
  return GROUP_ORDER.filter((id) => groups[id].length > 0).map((id) => ({
    id,
    ...(id === 'needs-you' ? attentionRows(groups[id]) : nestRows(groups[id])),
  }))
}

/** @param {Pick<SessionRow, 'state' | 'waiting' | 'claimConflicts'>} row */
export function attentionKind(row) {
  if (!needsPersonOf(row)) return undefined
  if (row.state === 'blocked' && row.waiting?.for === 'permission') return 'permission'
  if (row.claimConflicts?.length) return 'conflict'
  if (row.state === 'unread') return 'reply'
  if (row.waiting?.for === 'shell') return 'shell'
  if (row.waiting?.for === 'answer') return 'question'
  return 'waiting'
}

const APPROVAL_VERBS = new Map([
  ['Edit', 'edit'], ['MultiEdit', 'edit'], ['Write', 'edit'], ['NotebookEdit', 'edit'], ['Read', 'read'],
])

/**
 * @param {Wait | undefined} waiting
 * @returns {{ kind: 'unknown' } | { kind: 'name', subject: string } | { kind: 'detail', subject: string, verb?: string } | undefined}
 */
export function approvalParts(waiting) {
  if (waiting?.for !== 'permission') return undefined
  const { tool, detail } = waiting
  if (!tool) return { kind: 'unknown' }
  if (tool.startsWith('mcp__')) return detail ? { kind: 'name', subject: detail } : { kind: 'unknown' }
  if (!detail) return { kind: 'name', subject: tool }
  return { kind: 'detail', subject: detail, verb: APPROVAL_VERBS.get(tool) }
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR
const WEEK = 7 * DAY

/**
 * @param {number} elapsed
 * @returns {{ count: number, unit: 'minute' | 'hour' | 'day' | 'week' }}
 */
export function compactAge(elapsed) {
  if (elapsed < HOUR) return { count: Math.max(0, Math.floor(elapsed / MINUTE)), unit: 'minute' }
  if (elapsed < DAY) return { count: Math.floor(elapsed / HOUR), unit: 'hour' }
  if (elapsed < 2 * WEEK) return { count: Math.floor(elapsed / DAY), unit: 'day' }
  return { count: Math.floor(elapsed / WEEK), unit: 'week' }
}

/** @param {Wait | undefined} waiting */
export function approvalLabelsOf(waiting) {
  const parts = approvalParts(waiting)
  if (!parts) return undefined
  if (parts.kind === 'unknown') {
    const label = 'Needs permission'
    return { kind: parts.kind, label, text: label }
  }
  if (parts.kind === 'name') {
    const label = 'Approve ' + parts.subject
    return { kind: parts.kind, label, text: label }
  }
  const label = parts.verb ? 'Approve ' + parts.verb : 'Approve'
  return { kind: parts.kind, label, code: parts.subject, text: label + ' ' + parts.subject }
}

/**
 * @param {string | undefined} quietSince
 * @param {number} now
 */
export function quietAgeOf(quietSince, now) {
  const since = Date.parse(quietSince ?? '')
  if (Number.isNaN(since)) return undefined
  const { count, unit } = compactAge(now - since)
  return { count, unit, text: count === 0 ? 'No activity' : `No activity for ${count}${unit[0]}` }
}

/**
 * @template {SessionRef} Ref
 * @typedef {{ path: string, requester: Ref, holder?: Ref, sender?: Ref }} ClaimConflict
 */

/**
 * @template {SessionRef} Ref
 * @param {SessionRef & { claimConflicts?: readonly ClaimConflict<Ref>[] }} row
 * @param {(ref: Ref) => string | undefined} [nameOf]
 */
export function claimConflictOf(row, nameOf) {
  const conflicts = row.claimConflicts ?? []
  if (conflicts.length === 0) return undefined
  const [first] = conflicts
  const name = (/** @type {Ref} */ ref) => nameOf?.(ref) || sessionNameOf(ref)
  const self = keyOf(row)
  let text
  if (keyOf(first.requester) !== self) text = `${name(first.requester)} wants ${first.path}, which this session claims`
  else if (first.holder && keyOf(first.holder) !== self) text = `${first.path} is claimed by ${name(first.holder)}`
  else if (first.sender) text = `${name(first.sender)} no longer holds ${first.path}`
  else text = `No session holds ${first.path} any more`
  const more = conflicts.length - 1
  return more > 0 ? `${text}, and ${more} more conflict${more === 1 ? '' : 's'}` : text
}

/** @param {SessionRef} ref */
function sessionNameOf(ref) {
  const label = Object.hasOwn(TOOL_LABELS, ref.tool) ? TOOL_LABELS[/** @type {keyof typeof TOOL_LABELS} */ (ref.tool)] : ref.tool
  return `${label} session ${ref.id.slice(0, 8)}`
}

/**
 * @template {SessionRef} Ref
 * @template Shell
 * @typedef {SessionRef & Pick<SessionRow, 'state' | 'waiting'> & {
 *   claimConflicts?: readonly ClaimConflict<Ref>[],
 *   withheld?: readonly string[],
 *   quietSince?: string,
 *   live?: boolean,
 *   stuckShells?: readonly Shell[],
 * }} NeedsYouRow
 */

/**
 * @template {SessionRef} Ref
 * @template Shell
 * @param {NeedsYouRow<Ref, Shell>} row
 * @param {number} now
 * @param {(ref: Ref) => string | undefined} [nameOf]
 * @param {(shell: Shell) => boolean} [shellAsks]
 */
export function needsReason(row, now, nameOf, shellAsks) {
  const kind = attentionKind(row)
  switch (kind) {
    case 'permission': {
      const approval = approvalLabelsOf(row.waiting)
      return approval && { kind, text: approval.text }
    }
    case 'conflict': {
      const text = claimConflictOf(row, nameOf)
      return text === undefined ? undefined : { kind, text }
    }
    case 'reply': return { kind, text: row.withheld?.includes('reply') ? 'New reply, hidden because it may hold a password or key' : 'New reply' }
    case 'shell': {
      const shells = row.live ? row.stuckShells ?? [] : []
      const count = shellAsks ? shells.filter(shellAsks).length : shells.length
      if (count === 0) return undefined
      return { kind, text: count > 1 ? `Waiting on ${count} shells still running` : 'Waiting on a shell still running' }
    }
    case 'question': return { kind, text: 'Asks you a question' }
    case 'waiting': {
      const quiet = quietAgeOf(row.quietSince, now)
      return quiet ? { kind: 'quiet', text: quiet.text } : { kind, text: 'Waiting for you' }
    }
  }
}

const CLAUDE_MODEL = /^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-\d{8})?$/
const GPT_MODEL = /^gpt-(\d+(?:\.\d+)?)-(sol|terra|astra|luna)$/

/** @param {string} word */
const capitalized = (word) => word.charAt(0).toUpperCase() + word.slice(1)

/**
 * A model id as a short name: claude-opus-5-5 reads "Opus 5.5", gpt-6.2-sol "Sol 6.2"; an id it does not know reads as is.
 * @param {string} id
 * @returns {string}
 */
export function shortModelOf(id) {
  const claude = CLAUDE_MODEL.exec(id)
  if (claude) return `${capitalized(claude[1])} ${claude[2]}${claude[3] ? '.' + claude[3] : ''}`
  const gpt = GPT_MODEL.exec(id)
  if (gpt) return `${capitalized(gpt[2])} ${gpt[1]}`
  return id
}

/**
 * What a session or subagent runs on, as its tool recorded it: `label` is "Opus 5.5 · high" for the meta line, from
 * `short` (the model's short name) and `effort`; `full` names the whole model id and the effort for a tooltip and a screen
 * reader. Undefined when neither is known.
 * @param {{ model?: string, effort?: string }} row
 * @returns {{ label: string, full: string, short?: string, effort?: string } | undefined}
 */
export function runsOnOf({ model, effort }) {
  if (!model && !effort) return undefined
  const short = model ? shortModelOf(model) : undefined
  const label = [short, effort].filter(Boolean).join(' · ')
  const full = [model && `Model ${model}`, effort && `${effort} effort`].filter(Boolean).join(', ')
  return { label, full: capitalized(full), ...(short ? { short } : {}), ...(effort ? { effort } : {}) }
}

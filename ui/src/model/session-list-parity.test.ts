import { expect, it, vi } from 'vitest'
import { ago, grouped, helperRowsOf, helperTreeOf, needsReasonOf, quietNoteOf } from '../../../companion/frontend/model.js'
import type { Conversation, ConversationTool, StuckShell } from '../contract'
import { groupConversations, helperRows, liveBadge, needsYouReason } from './conversations'
import { normalizeConversationsView } from './normalize'

const now = new Date('2026-11-28T12:00:00Z')

const session = (id: string, fields: Partial<Conversation> = {}): Conversation => ({
  tool: 'claude', app: 'cli', id, title: id, updatedAt: now.toISOString(),
  open: { kind: 'focus', label: 'Open' }, ...fields,
})

it('gives both clients the same compact age after 21 days of silence', () => {
  const quietSince = '2026-11-07T12:00:00Z'
  const row = session('quiet', { tool: 'codex', updatedAt: quietSince, live: true, activity: 'waiting', quietSince })
  const companion = `No activity for ${ago(quietSince, now.getTime())}`
  expect(companion).toBe('No activity for 3w')
  expect(liveBadge(row, now)?.label).toBe(companion)
  expect(liveBadge(row, now)?.description).toContain('3 weeks')

  const blocked: Conversation = { ...row, state: 'blocked' }
  expect(quietNoteOf(blocked, now.getTime())).toBe(companion)
  expect(needsReasonOf(blocked, now.getTime(), undefined)).toEqual({ kind: 'quiet', text: companion })
  expect(needsYouReason(blocked, now)).toBe(companion)
})

it('keeps quiet ages in days until the same two-week boundary', () => {
  const minute = 60_000
  const day = 1440 * minute
  for (const [age, label] of [[minute - 1, 'No activity'], [14 * day - minute, 'No activity for 13d'], [14 * day, 'No activity for 2w']] as const) {
    const row = session('quiet', { activity: 'waiting', live: true, quietSince: new Date(now.getTime() - age).toISOString() })
    expect(liveBadge(row, now)?.label).toBe(label)
    expect(needsYouReason({ ...row, state: 'blocked' }, now)).toBe(label)
    expect(quietNoteOf({ ...row, state: 'blocked' }, now.getTime())).toBe(label)
  }
})

it.each([
  { kind: 'permission', row: session('permission', { state: 'blocked', waiting: { for: 'permission' } }), text: 'Needs permission' },
  { kind: 'reply', row: session('reply', { state: 'unread' }), text: 'New reply' },
  { kind: 'reply', row: session('hidden-reply', { state: 'unread', withheld: ['reply'] }), text: 'New reply, hidden because it may hold a password or key' },
  { kind: 'question', row: session('question', { state: 'blocked', waiting: { for: 'answer' } }), text: 'Asks you a question' },
  { kind: 'waiting', row: session('waiting', { state: 'blocked' }), text: 'Waiting for you' },
])('gives both clients the same reason for $row.id', ({ kind, row, text }) => {
  expect(needsReasonOf(row, now.getTime(), undefined)).toEqual({ kind, text })
  expect(needsYouReason(row, now)).toBe(text)
})

it('falls back to the unknown session tool in both clients’ conflict reasons', () => {
  const row = session('requester', {
    state: 'working',
    claimConflicts: [{
      id: 'claim', worktree: '/repo', path: 'app.ts',
      requester: { tool: 'claude', id: 'requester' },
      holder: { tool: 'future-tool' as ConversationTool, id: '123456789' },
    }],
  })
  const text = 'app.ts is claimed by future-tool session 12345678'
  expect(needsReasonOf(row, now.getTime(), undefined)).toEqual({ kind: 'conflict', text })
  expect(needsYouReason(row, now)).toBe(text)
})

it('counts kept and locally stopped shells only on the web', () => {
  const running: StuckShell = { pid: 23, procStart: '1', command: 'sleep 60', since: now.toISOString(), processCount: 1 }
  const kept = { ...running, pid: 24, keptUntil: '2026-11-28T13:00:00Z' }
  const row = session('shells', { state: 'blocked', live: true, waiting: { for: 'shell' }, stuckShells: [running, kept] })

  expect(needsReasonOf(row, now.getTime(), undefined)).toEqual({ kind: 'shell', text: 'Waiting on a shell still running' })
  expect(needsReasonOf(row, now.getTime(), undefined, (shell: StuckShell) => shell.pid === running.pid)).toBeUndefined()
  expect(needsYouReason(row, now)).toBe('Waiting on 2 shells still running')
})

type RowRef = { tool: string; id: string }
const keyOf = (row: RowRef) => `${row.tool}:${row.id}`
const shape = (groups: readonly { id: string; rows: readonly RowRef[]; under: ReadonlyMap<string, RowRef> }[]) => groups.map(
  ({ id, rows, under }) => [id, rows.map((row) => {
    const parent = under.get(keyOf(row))
    return [keyOf(row), parent ? keyOf(parent) : null]
  })],
)

it('groups, ranks and nests the same rows in both clients', () => {
  const parent = (id: string) => ({ tool: 'claude' as const, id })
  const pin = '2026-11-15T12:00:00'
  const permission = session('permission-child', {
    tool: 'codex', state: 'blocked', parent: parent('wait-parent'), waiting: { for: 'permission', tool: 'Edit', detail: 'app.ts' },
  })
  const rows = [
    session('orphan', { state: 'blocked', parent: parent('closed'), waiting: { for: 'answer' } }),
    session('pin-child', { state: 'working', parent: parent('pin-first') }),
    session('reply', { state: 'unread' }),
    session('wait-parent', { state: 'unread' }),
    permission,
    session('pin-second', { state: 'active', pinnedAt: `${pin}.000000001Z` }),
    session('conflict', { state: 'working', claimConflicts: [{ id: 'claim', worktree: '/repo', path: 'app.ts', requester: parent('requester') }] }),
    session('pin-first', { state: 'completed', pinnedAt: `${pin}Z` }),
    session('worker', { state: 'working' }),
    session('cycle-a', { state: 'active', parent: parent('cycle-b') }),
    session('cycle-b', { state: 'active', parent: parent('cycle-a') }),
    session('resumed', { state: 'active', unread: true }),
    session('closed', { state: 'dormant' }),
  ].map((row, index) => ({ ...row, updatedAt: new Date(now.getTime() - index * 1000).toISOString() }))

  const expected = [
    ['pinned', [['claude:pin-first', null], ['claude:pin-child', 'claude:pin-first'], ['claude:pin-second', null]]],
    ['needs-you', [['claude:wait-parent', null], ['codex:permission-child', 'claude:wait-parent'], ['claude:orphan', null], ['claude:conflict', null], ['claude:reply', null]]],
    ['working', [['claude:worker', null]]],
    ['active', [['claude:cycle-a', null], ['claude:cycle-b', null], ['claude:resumed', null]]],
    ['archived', [['claude:closed', null]]],
  ]
  expect(shape(grouped(rows))).toEqual(expected)
  expect(shape(groupConversations(rows).map(({ conversations, ...group }) => ({ ...group, rows: conversations })))).toEqual(expected)
  expect(needsReasonOf(permission, now.getTime(), undefined)).toEqual({ kind: 'permission', text: 'Approve edit app.ts' })
  expect(needsYouReason(permission, now)).toBe('Approve edit app.ts')
})

it('orders pins across UTC seconds without rounding their nanoseconds', () => {
  const beforeUTC = '2026-11-15T11:59:59.999999999Z'
  const beforeOffset = '2026-11-15T17:29:59.999999999+05:30'
  const boundary = '2026-11-15T12:00:00Z'
  const rows = [
    session('after', { state: 'active', pinnedAt: '2026-11-15T04:00:00.001-08:00' }),
    session('b-before', { state: 'active', pinnedAt: beforeUTC }),
    session('boundary', { state: 'active', pinnedAt: boundary }),
    session('a-before', { state: 'active', pinnedAt: beforeOffset }),
  ]
  const parse = Date.parse
  const rounded = parse(boundary)
  const simulateJavaScriptCore = vi.spyOn(Date, 'parse').mockImplementation((stamp) => (
    stamp === beforeUTC || stamp === beforeOffset ? rounded : parse(stamp)
  ))
  try {
    const expected = ['a-before', 'b-before', 'boundary', 'after']
    expect(grouped(rows)[0].rows.map((row) => row.id)).toEqual(expected)
    expect(groupConversations(rows)[0].conversations.map((row) => row.id)).toEqual(expected)
  } finally {
    simulateJavaScriptCore.mockRestore()
  }
})

it('keeps Companion list order and the Web’s legacy and rename placement', () => {
  const older = session('older', { state: 'active', updatedAt: '2026-11-28T11:00:00Z' })
  const newer = session('newer', { state: 'active' })
  const legacy = session('legacy', { live: true })
  const rows = [older, newer, legacy]

  expect(grouped(rows)[0].rows.map((row) => row.id)).toEqual(['older', 'newer'])
  expect(groupConversations(rows)[0].conversations.map((row) => row.id)).toEqual(['newer', 'legacy', 'older'])
  const editing = { key: keyOf(older), group: 'pinned' } as const
  const [pinned] = groupConversations(rows, now, editing)
  expect(pinned.id).toBe('pinned')
  expect(pinned.conversations).toEqual([older])
})

it('preserves both renderers’ helper limits for the same tree', () => {
  const working = (id: string, parentId?: string) => ({ tool: 'claude', id, parentId, title: id, state: 'working', updatedAt: now.toISOString() })
  const helpers = [
    ...Array.from({ length: 6 }, (_, index) => working(`root-${index}`)),
    working('child', 'root-0'), working('grandchild', 'child'),
    { ...working('finished'), state: 'finished' },
  ]
  const row = { ...session('parent', { state: 'working' }), helpers }
  const [web] = normalizeConversationsView({ conversations: [row] }).conversations

  expect(helperRowsOf(row, false)).toMatchObject({ rows: { length: 5 }, more: 1 })
  expect(helperTreeOf(row)).toMatchObject({ total: 8, depth: 3 })
  expect(helperRows(web, false)).toMatchObject({ rows: { length: 5 }, more: 3 })
  expect(helperRows(web, true)).toMatchObject({ rows: { length: 8 }, more: 0 })
})

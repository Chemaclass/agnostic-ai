import { describe, expect, it } from 'vitest'
import type { Conversation, ConversationsView } from '../contract'
import { planFirstPageRefresh, updateFirstPage } from './conversation-list'

const row = (id: string, changes: Partial<Conversation> = {}): Conversation => ({
  tool: 'claude',
  app: 'cli',
  id,
  title: id,
  updatedAt: '2026-11-07T16:30:00Z',
  open: { kind: 'terminal', label: 'Open in Terminal' },
  ...changes,
})

const page = (conversations: Conversation[], changes: Partial<ConversationsView> = {}): ConversationsView => ({
  schemaVersion: 'conversations/v1',
  generatedAt: '2026-11-07T16:30:00Z',
  from: '2026-10-31T16:30:00Z',
  to: '2026-11-07T16:30:00Z',
  next: '2026-10-31T16:30:00Z',
  tools: [],
  conversations,
  ...changes,
})

describe('loaded first page', () => {
  it('keeps the current pages when a cached first page has the same visible content', () => {
    const first = page([row('first')], { matches: 2 })
    const pages = [first, page([row('older')])]
    const latest = { ...first, generatedAt: '2026-11-07T16:30:20Z' }
    const result = planFirstPageRefresh(pages, latest, { timed: false, forced: false, cached: first })

    expect(result.kind).toBe('unchanged')
    expect(result.pages).toBe(pages)
  })

  it('refreshes timed rows within the old boundary and keeps the older weeks', () => {
    const first = page([row('first'), row('was-live', { live: true })])
    const older = page([row('older'), row('first', { title: 'stale copy' })])
    const updated = row('first', { title: 'new title' })
    const latest = page([updated, row('outside-old-page')], { from: '2026-11-01T12:00:00Z', next: '2026-11-01T12:00:00Z' })
    const result = planFirstPageRefresh([first, older], latest, { timed: true, forced: false })

    expect(result.kind).toBe('keep-weeks')
    expect(result.pages).toEqual([
      { ...latest, from: first.from, next: first.next, conversations: [updated] },
      { ...older, conversations: [row('older')] },
    ])
  })

  it('uses the updated first page after a write even when it still looks the same', () => {
    const first = page([row('first')])
    const latest = { ...first, generatedAt: '2026-11-07T16:30:20Z' }
    const result = planFirstPageRefresh([first, page([row('older')])], latest, { timed: true, forced: true })

    expect(result).toEqual({ kind: 'reset', pages: [latest] })
  })

  it('defers a reset that would drop the row being renamed on an older page', () => {
    const first = page([row('first')])
    const pages = [first, page([row('draft')])]
    const result = planFirstPageRefresh(pages, page([row('replacement')]), {
      timed: false, forced: false, cached: first, draft: 'claude:draft',
    })

    expect(result.kind).toBe('deferred')
    expect(result.pages).toBe(pages)
  })

  it('starts over when the new boundary could leave a gap before older weeks', () => {
    const first = page([row('first')])
    const latest = page([row('replacement')], { from: '2026-11-01T12:00:00Z', next: '2026-11-01T12:00:00Z' })
    const result = planFirstPageRefresh([first, page([row('older')])], latest, { timed: false, forced: false, cached: first })

    expect(result).toEqual({ kind: 'reset', pages: [latest] })
  })

  it('keeps an older week queued while the timed refresh was in flight', () => {
    const first = page([row('first')])
    const latest = page([row('first', { title: 'new title' })])
    const older = page([row('older')])
    const result = planFirstPageRefresh([first], latest, { timed: true, forced: false, olderPending: true })

    expect(result.kind).toBe('keep-weeks')
    expect(result.pages).toEqual([latest])
    if (result.kind === 'keep-weeks') expect(result.withOlderWeeks([first, older])).toEqual([latest, older])
  })

  it('replaces the cached result when an older page supplies a different cloud note', () => {
    const first = page([row('first')])
    const latest = { ...first, generatedAt: '2026-11-07T16:30:20Z' }
    const older = page([row('older')], { cloudNote: 'Could not load cloud chats.' })
    expect(planFirstPageRefresh([first, older], latest, { timed: false, forced: false, cached: first }))
      .toEqual({ kind: 'reset', pages: [latest] })
  })
})

it('keeps a rename draft even when the timed first page no longer reports it live', () => {
  const draft = row('editing', { live: true })
  const first = page([draft, row('was-live', { live: true }), row('archive')])
  const latest = page([])

  expect(updateFirstPage(first, latest, 'claude:editing').conversations).toEqual([draft, row('archive')])
})

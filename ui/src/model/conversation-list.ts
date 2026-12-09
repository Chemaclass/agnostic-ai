import { keyOf as rowKey } from '../../../companion/frontend/session-list.mjs'
import type { Conversation, ConversationsView } from '../contract'
import { sameFirstPage } from './conversations'

export { rowKey }

export interface FirstPageRefresh {
  timed: boolean
  forced: boolean
  cached?: ConversationsView
}

interface RefreshState extends FirstPageRefresh {
  draft?: string
  olderPending?: boolean
}

type FirstPageDecision =
  | { kind: 'unchanged'; pages: ConversationsView[] }
  | { kind: 'deferred'; pages: ConversationsView[] }
  | { kind: 'reset'; pages: [ConversationsView] }
  | {
    kind: 'keep-weeks'
    pages: [ConversationsView, ...ConversationsView[]]
    withOlderWeeks: (current: ConversationsView[]) => ConversationsView[]
  }

export function planFirstPageRefresh(pages: ConversationsView[], latest: ConversationsView, refresh: RefreshState): FirstPageDecision {
  const { timed, forced, cached, draft, olderPending } = refresh
  const first = timed ? pages[0] : cached
  if (!forced && first && sameFirstPage(first, latest) && first.matches === latest.matches &&
      (timed || latest.cloudNote === pages.reduce<string | undefined>((note, page) => page.cloudNote ?? note, undefined))) {
    return { kind: 'unchanged', pages }
  }
  if (!forced && timed && first && (pages.length > 1 || olderPending)) {
    const page = updateFirstPage(first, latest, draft)
    const refreshed = new Set(first.conversations.map(rowKey))
    const keepWeeks = (current: ConversationsView[]): [ConversationsView, ...ConversationsView[]] => [
      page,
      ...current.slice(1).map((week) => ({
        ...week, conversations: week.conversations.filter((row) => !refreshed.has(rowKey(row))),
      })),
    ]
    const next = keepWeeks(pages)
    // An older request can queue a page before React applies this refresh.
    return { kind: 'keep-weeks', pages: next, withOlderWeeks: (current) => current === pages ? next : keepWeeks(current) }
  }
  if (draft && pages.length >= 2 && latest.next) {
    const edited = (row: Conversation) => rowKey(row) === draft
    if (!pages[0].conversations.some(edited) && !latest.conversations.some(edited)) {
      return { kind: 'deferred', pages }
    }
  }
  // An older week loaded after a different first page can leave a gap.
  return { kind: 'reset', pages: [latest] }
}

export function updateFirstPage(first: ConversationsView, latest: ConversationsView, draft?: string): ConversationsView {
  const current = new Map(latest.conversations.map((row) => [rowKey(row), row]))
  const conversations = first.conversations.flatMap((row) => {
    const key = rowKey(row)
    const updated = current.get(key)
    if (updated) return [updated]
    if (key !== draft && (row.live || row.helpers?.length)) return []
    return [row]
  })
  // Hold the boundary used to load older weeks until a regular refresh.
  return { ...latest, from: first.from, next: first.next, conversations }
}

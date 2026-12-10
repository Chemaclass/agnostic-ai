import { describe, expect, it } from 'vitest'
import { normalizeConversationsView, normalizeOverviewView } from './normalize'
import { conversationPlaceLabel, conversationToolLabel, conversationsVerdict, groupConversations, needsYouReason } from './conversations'

describe('normalizeOverviewView repository', () => {
  it('keeps a GitHub repository page', () => {
    const view = normalizeOverviewView({ repository: { url: 'https://github.com/octo/hello', name: 'octo/hello' } })
    expect(view.repository).toEqual({ url: 'https://github.com/octo/hello', name: 'octo/hello' })
  })

  it('drops a link to another site or a malformed value', () => {
    for (const repository of [
      { url: 'https://evil.example', name: 'octo/hello' },
      { url: 'https://github.com.evil.example/octo/hello', name: 'octo/hello' },
      { url: 'javascript:alert(1)', name: 'octo/hello' },
      { url: 'https://github.com/octo/hello', name: {} },
      'https://github.com/octo/hello',
      null,
    ]) {
      expect(normalizeOverviewView({ repository }).repository).toBeUndefined()
    }
  })
})

describe('normalizeConversationsView', () => {
  const now = new Date('2026-11-07T16:30:00Z')
  const row = { tool: 'claude', app: 'cli', id: 'holder', title: 'A chat', updatedAt: now.toISOString(), open: { kind: 'terminal', label: 'Open' } }

  it('keeps the server-wide Needs you count through normalization and summary, including zero', () => {
    const raw = { needsYou: 7, conversations: [{ ...row, state: 'unread' }] }
    const view = normalizeConversationsView(raw)
    expect(view.conversations).toHaveLength(1)
    expect(view.needsYou).toBe(7)
    expect(conversationsVerdict(view.conversations, now, false, view.needsYou)).toBe('7 chats need you.')
    const zero = normalizeConversationsView({ ...raw, needsYou: 0 })
    expect(zero.needsYou).toBe(0)
    expect(conversationsVerdict(zero.conversations, now, false, zero.needsYou)).toBe('No chats need you.')
  })

  it('keeps a model and effort only when they are text', () => {
    const helper = { tool: 'claude', id: 'agent-1', title: 'Read', updatedAt: row.updatedAt }
    const [named, odd] = normalizeConversationsView({ conversations: [
      { ...row, id: 'named', model: 'claude-opus-5-5', effort: 'high', helpers: [{ ...helper, model: 'claude-sonnet-5-5', effort: 'low' }] },
      { ...row, id: 'odd', model: { id: 'x' }, effort: 3, helpers: [{ ...helper, model: ['x'], effort: '' }] },
    ] }).conversations
    expect([named.model, named.effort, named.helpers?.[0].model, named.helpers?.[0].effort]).toEqual(['claude-opus-5-5', 'high', 'claude-sonnet-5-5', 'low'])
    expect([odd.model, odd.effort, odd.helpers?.[0].model, odd.helpers?.[0].effort]).toEqual([undefined, undefined, undefined, undefined])
  })

  it('leaves absent or invalid counts absent for the older-server summary', () => {
    for (const needsYou of [undefined, null, '3', -1, 0.5, Infinity, NaN]) {
      const view = normalizeConversationsView({ needsYou, conversations: [{ ...row, live: true }] })
      expect(view.needsYou).toBeUndefined()
      expect(conversationsVerdict(view.conversations, now, false, view.needsYou)).toBe('One chat is open now.')
    }
  })

  it('keeps token counts only when every part is a whole count', () => {
    const tokens = { input: 3, cacheRead: 1000, cacheWrite: 30, output: 40 }
    const raw = { tokensTodayTotal: tokens, tokensSince: '2026-11-07T00:00:00+01:00', conversations: [{ ...row, tokensToday: tokens }] }
    const known = normalizeConversationsView(raw)
    expect(known.tokensTodayTotal).toEqual(tokens)
    expect(known.tokensSince).toBe('2026-11-07T00:00:00+01:00')
    expect(known.conversations[0].tokensToday).toEqual(tokens)
    for (const odd of [{ ...tokens, input: -1 }, { ...tokens, output: 1.5 }, { input: 3, cacheRead: 1000, cacheWrite: 30 }, { ...tokens, cacheRead: '1000' }, 'many', { input: 0, cacheRead: 0, cacheWrite: 0, output: 0 }]) {
      const view = normalizeConversationsView({ ...raw, tokensTodayTotal: odd, conversations: [{ ...row, tokensToday: odd }] })
      expect(view.tokensTodayTotal).toBeUndefined()
      expect(view.tokensSince).toBeUndefined()
      expect(view.conversations[0].tokensToday).toBeUndefined()
    }
    expect(normalizeConversationsView({ ...raw, tokensSince: 'today' }).tokensTodayTotal).toBeUndefined()
  })

  it('carries wait and conflict fields through the real input boundary into grouping and reasons', () => {
    const conflict = { id: 'claim', worktree: '/repo', path: 'app.ts', requester: { tool: 'codex', id: 'requester' } }
    const view = normalizeConversationsView({ conversations: [
      { ...row, state: 'blocked', waiting: { for: 'permission', tool: 'Edit', detail: 'app.ts' }, claimConflicts: [conflict] },
      { ...row, id: 'conflict', state: 'working', claimConflicts: [conflict] },
      { ...row, id: 'quiet', state: 'blocked', quietSince: '2026-11-07T16:23:00Z' },
    ] })
    expect(groupConversations(view.conversations).map((group) => group.id)).toEqual(['needs-you'])
    expect(view.conversations.map((conversation) => needsYouReason(conversation, now))).toEqual(['Approve edit app.ts', 'Codex session requeste wants app.ts, which this session claims', 'No activity for 7m'])
  })

  it('preserves the product and place labels and cross-tool nesting the server supplied', () => {
    const view = normalizeConversationsView({ conversations: [
      { ...row, app: 'chat', state: 'active' },
      { ...row, id: 'cowork', app: 'cowork', state: 'active' },
      { ...row, id: 'cloud', app: 'cloud', state: 'active' },
      { ...row, id: 'shared', cloud: { id: 'remote', link: 'https://claude.ai/code/remote' }, state: 'active' },
      { ...row, id: 'chatgpt-parent', tool: 'chatgpt', app: 'chat', state: 'active' },
      { ...row, id: 'child', state: 'active', parent: { tool: 'chatgpt', id: 'chatgpt-parent' } },
    ] })
    expect(view.conversations.map((conversation) => [conversationToolLabel(conversation), conversationPlaceLabel(conversation)])).toEqual([
      ['Claude', 'Chat'], ['Claude', 'Cowork'], ['Claude Code', 'Cloud'], ['Claude Code', 'Shared'], ['ChatGPT', 'Chat'], ['Claude Code', undefined],
    ])
    expect(groupConversations(view.conversations)[0].under.get('claude:child')?.id).toBe('chatgpt-parent')
  })
})

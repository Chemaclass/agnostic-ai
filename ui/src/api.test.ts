import { afterEach, describe, expect, it, vi } from 'vitest'
import { editPermissions, loadOverview, postEdit, serverRecoveryHint } from './api'
import { API } from './contract'

describe('restarting an unreachable server', () => {
  it('gives installed clients the command for their scope', () => {
    expect(serverRecoveryHint(false, false)).toContain('agnostic-ai view again in your project')
    expect(serverRecoveryHint(true, false)).toContain('agnostic-ai view --scope user')
  })

  it('points to the tab view opens when the restart uses another port', () => {
    expect(serverRecoveryHint(false, false)).toContain('Continue in the tab it opens.')
  })

  it('offers both commands if the server never reported its scope', () => {
    const hint = serverRecoveryHint(undefined, false)
    expect(hint).toContain('agnostic-ai view again in your project')
    expect(hint).toContain('agnostic-ai view --scope user')
  })

  it('gives local development builds the checkout command', () => {
    expect(serverRecoveryHint(false, true)).toContain('go run ./cmd/agnostic-ai serve')
  })
})

describe('overview load failures', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('keeps API response errors in Details', async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response('invalid settings', { status: 500 }))
      .mockResolvedValueOnce(new Response('invalid JSON'))
    vi.stubGlobal('fetch', fetch)

    await expect(loadOverview({ kind: 'api' })).rejects.toMatchObject({ status: 500, hint: undefined })
    await expect(loadOverview({ kind: 'api' })).rejects.toMatchObject({ status: 200, hint: undefined })
  })
})

describe('permission edits on a user-level page', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('send the session key, so an unlocked page can loosen permissions', async () => {
    vi.stubGlobal('window', { sessionStorage: { getItem: (key: string) => (key === 'agnostic-ai.session' ? 'k1' : null) } })
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ ok: true, file: 'settings/permissions.yaml' })))
      .mockResolvedValueOnce(new Response(JSON.stringify({ error: 'refused' }), { status: 403 }))
    vi.stubGlobal('fetch', fetch)

    await postEdit(API.editField, { audience: 'shared', key: 'permissions.default-mode', value: 'acceptEdits', expected: null })
    await expect(editPermissions({ action: 'apply', audience: 'shared', key: 'permissions.allow', rules: ['Bash(*)'], before: null, expected: 'x' })).rejects.toMatchObject({ status: 403 })
    expect(fetch).toHaveBeenCalledTimes(2)
    for (const [, init] of fetch.mock.calls) expect((init as RequestInit).headers).toMatchObject({ 'X-Agnostic-Ai-Session': 'k1' })
  })
})

import { afterEach, describe, expect, it, vi } from 'vitest'
import { editPermissions, loadOverview, postEdit, postJSON, serverRecoveryHint } from './api'
import { API } from './contract'
import { unlockSession } from './settings-api'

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

  it('waits for unlock before sending a write with the new session key', async () => {
    const storage = new Map<string, string>()
    vi.stubGlobal('window', {
      location: { hash: '#unlock=abcd', pathname: '/', search: '' },
      history: { replaceState: vi.fn() },
      sessionStorage: {
        getItem: (key: string) => storage.get(key) ?? null,
        setItem: (key: string, value: string) => storage.set(key, value),
      },
    })
    vi.stubGlobal('navigator', {})
    let releaseUnlock!: (response: Response) => void
    const pendingUnlock = new Promise<Response>((resolve) => { releaseUnlock = resolve })
    const fetch = vi.fn((path: string) => path === API.sessionUnlock
      ? pendingUnlock
      : Promise.resolve(Response.json({ file: 'settings/permissions.yaml' })))
    vi.stubGlobal('fetch', fetch)

    const unlocked = unlockSession()
    const saved = postEdit(API.editField, { audience: 'shared', key: 'permissions.default-mode', value: 'acceptEdits', expected: null })
    try {
      await Promise.resolve()
      expect(fetch.mock.calls.map(([path]) => path)).toEqual([API.sessionUnlock])
    } finally {
      releaseUnlock(Response.json({ key: 'new-key' }))
      await Promise.all([unlocked, saved])
    }

    expect(storage.get('agnostic-ai.session')).toBe('new-key')
    expect(fetch).toHaveBeenNthCalledWith(2, API.editField, expect.objectContaining({
      headers: expect.objectContaining({ 'X-Agnostic-Ai-Session': 'new-key' }),
    }))
  })

  it('finishes a refused unlock without reading the response body', async () => {
    vi.stubGlobal('window', {
      location: { hash: '#unlock=abcd', pathname: '/', search: '' },
      history: { replaceState: vi.fn() },
    })
    vi.stubGlobal('navigator', {})
    const response = new Response('Expired unlock code', { status: 403 })
    const readBody = vi.spyOn(response, 'text')
    const fetch = vi.fn().mockResolvedValue(response)
    vi.stubGlobal('fetch', fetch)

    await expect(unlockSession()).resolves.toBeUndefined()

    expect(fetch).toHaveBeenCalledWith(API.sessionUnlock, expect.anything())
    expect(readBody).not.toHaveBeenCalled()
    expect(response.bodyUsed).toBe(false)
  })
})

describe('JSON write failures', () => {
  const failure = 'Could not reach the server to save the change.'

  it('keeps the HTTP status, problems, and extra fields from a JSON error', async () => {
    const fetcher = vi.fn().mockResolvedValue(Response.json({
      error: 'The file changed.', problems: ['Read it again.'], current: { enabled: false },
    }, { status: 409 }))

    await expect(postJSON(API.editField, {}, { failure, fetcher })).resolves.toEqual({
      kind: 'http', status: 409, error: 'The file changed.', problems: ['Read it again.'],
      extra: { current: { enabled: false } }, detail: 'The file changed.',
    })
  })

  it('keeps the text from a non-JSON HTTP error', async () => {
    const fetcher = vi.fn().mockResolvedValue(new Response('  Temporarily unavailable\n', { status: 503 }))

    await expect(postJSON(API.editField, {}, { failure, fetcher })).resolves.toEqual({
      kind: 'http', status: 503, error: undefined, problems: [], extra: {}, detail: 'Temporarily unavailable',
    })
  })

  it('returns the supplied message when fetch rejects', async () => {
    const fetcher = vi.fn().mockRejectedValue(new TypeError('Failed to fetch'))

    await expect(postJSON(API.editField, {}, { failure, fetcher })).resolves.toEqual({ kind: 'network', message: failure })
  })
})

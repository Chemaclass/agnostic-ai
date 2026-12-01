import { describe, expect, it } from 'vitest'
import { contextLanding, nextState, parseUrlState, resolveDataSource, serializeUrlState, staticOverviewUrl } from './url'

describe('URL state parsing', () => {
  it('opens Conversations by default with a server or the mock fixture', () => {
    expect(parseUrlState('')).toEqual({ view: 'conversations', mock: false, source: undefined })
    expect(parseUrlState('?mock=1').view).toBe('conversations')
    expect(parseUrlState('?view=nonsense').view).toBe('conversations')
    expect(parseUrlState('?view=feed&mock=1').view).toBe('conversations')
    expect(parseUrlState('?view=lifecycle').view).toBe('lifecycle')
    expect(parseUrlState('?view=health').view).toBe('health')
    expect(parseUrlState('?view=context').view).toBe('context')
    expect(serializeUrlState(parseUrlState('?view=conversations&q=sqlite'))).toBe('?q=sqlite')
    expect(serializeUrlState(parseUrlState('?view=context&mock=1'))).toBe('?view=context&mock=1')
    expect(serializeUrlState(parseUrlState('?view=health&mock=1'))).toBe('?view=health&mock=1')
  })

  it('round-trips the conversation place and leaves All or invalid places out', () => {
    const state = parseUrlState('?place=cloud&q=parser')
    expect(state.place).toBe('cloud')
    expect(serializeUrlState(state)).toBe('?q=parser&place=cloud')
    expect(parseUrlState('?place=local').place).toBe('local')
    expect(parseUrlState('?place=all').place).toBeUndefined()
    expect(parseUrlState('?place=remote').place).toBeUndefined()
    expect(nextState(state, { place: 'local' })).toMatchObject({ q: 'parser', place: 'local' })
    expect(nextState(state, { view: 'context' }).place).toBeUndefined()
  })

  it('round-trips the Conversations tool filter and clears it on a page change', () => {
    const state = parseUrlState('?tool=codex&place=local')
    expect(state.tool).toBe('codex')
    expect(serializeUrlState(state)).toBe('?place=local&tool=codex')
    expect(nextState(state, { view: 'settings' }).tool).toBeUndefined()
    expect(serializeUrlState(parseUrlState('?tool=all'))).toBe('')
    expect(parseUrlState('?tool=unknown').tool).toBeUndefined()
  })

  it('opens Context by default for a static snapshot, from the address or the build', () => {
    expect(parseUrlState('?source=./snapshot').view).toBe('context')
    expect(parseUrlState('?source=javascript%3Aalert(1)').view).toBe('context')
    expect(parseUrlState('', './snapshot').view).toBe('context')
    expect(parseUrlState('?mock=1', './snapshot').view).toBe('conversations')
    expect(parseUrlState('?view=conversations&source=./snapshot').view).toBe('conversations')
    expect(serializeUrlState(parseUrlState('?view=context&source=./snapshot'))).toBe('?source=.%2Fsnapshot')
    expect(serializeUrlState(parseUrlState('?view=conversations&source=./snapshot'))).toBe('?view=conversations&source=.%2Fsnapshot')
    expect(serializeUrlState({ view: 'context', mock: false }, './snapshot')).toBe('')
    expect(serializeUrlState({ view: 'conversations', mock: false }, './snapshot')).toBe('?view=conversations')
  })

  it('round-trips through serialization, leaving defaults out', () => {
    expect(serializeUrlState(parseUrlState('?view=settings&mock=1'))).toBe('?view=settings&mock=1')
    expect(serializeUrlState({ view: 'conversations', mock: false })).toBe('')
    expect(serializeUrlState({ view: 'conversations', mock: true })).toBe('?mock=1')
    expect(serializeUrlState({ view: 'context', source: './snapshot', mock: true })).toBe('?source=.%2Fsnapshot')
  })

  it('keeps the search and a linked entry, with reserved characters, in the URL', () => {
    const entry = 'item:mcp:git hub&co:.agnostic-ai/mcps/git#hub.yaml'
    const query = serializeUrlState({ view: 'tools', q: 'a&b=c', entry, mock: true })
    expect(query).toBe('?view=tools&q=a%26b%3Dc&entry=item%3Amcp%3Agit+hub%26co%3A.agnostic-ai%2Fmcps%2Fgit%23hub.yaml&mock=1')
    expect(parseUrlState(query)).toEqual({ view: 'tools', q: 'a&b=c', entry, mock: true, source: undefined })
  })

  it('drops the search and link when the section changes, and keeps them otherwise', () => {
    const state = parseUrlState('?view=tools&q=github&entry=item%3Amcp%3Agithub%3Ax')
    expect(nextState(state, { view: 'context' })).toEqual({ view: 'context', mock: false, q: undefined, entry: undefined, source: undefined })
    expect(nextState(state, { view: 'tools' })).toEqual(state)
    expect(nextState(state, { view: 'settings', entry: 'field:model' })).toMatchObject({ view: 'settings', q: undefined, entry: 'field:model' })
  })

  it('keeps the data source across navigation', () => {
    expect(nextState(parseUrlState('?view=tools&mock=1'), { view: 'settings' })).toEqual({ view: 'settings', mock: true, source: undefined })
  })

  it('keeps a selected tab on refresh and clears it when the page changes', () => {
    const state = parseUrlState('?view=tools&tab=native&q=github&mock=1')
    expect(state.tab).toBe('native')
    expect(serializeUrlState(state)).toBe('?view=tools&tab=native&q=github&mock=1')
    expect(nextState(state, { view: 'settings' }).tab).toBeUndefined()
    expect(nextState(state, { tab: 'servers' })).toMatchObject({ q: 'github', mock: true, tab: 'servers' })
    expect(parseUrlState('?tab=../invalid').tab).toBeUndefined()
  })

  it('keeps the Context size tool and file in the URL', () => {
    const state = parseUrlState('?view=context&tab=usage&target=claude&file=src%2Fmain.go')
    expect(state).toMatchObject({ target: 'claude', file: 'src/main.go' })
    expect(serializeUrlState(state)).toBe('?view=context&tab=usage&target=claude&file=src%2Fmain.go')
    expect(parseUrlState('?target=../bad').target).toBeUndefined()
  })

  it('drops the tool and file when the page changes', () => {
    const state = parseUrlState('?view=context&tab=usage&target=claude&file=src%2Fmain.go')
    expect(nextState(state, { view: 'tools' })).toMatchObject({ target: undefined, file: undefined })
    expect(nextState(state, { file: 'a.go' })).toMatchObject({ target: 'claude', file: 'a.go' })
  })
})

describe('data source', () => {
  it('asks the server by default', () => {
    expect(resolveDataSource(parseUrlState(''))).toEqual({ kind: 'api' })
  })

  it('loads the bundled fixture with ?mock=1', () => {
    expect(resolveDataSource(parseUrlState('?mock=1'))).toEqual({ kind: 'mock' })
  })

  it('reads a static snapshot from ?source=, relative or http(s)', () => {
    expect(resolveDataSource(parseUrlState('?source=./snapshot'))).toEqual({ kind: 'static', base: './snapshot/' })
    expect(resolveDataSource(parseUrlState('?source=https%3A%2F%2Fexample.org%2Fharness'))).toEqual({ kind: 'static', base: 'https://example.org/harness/' })
    expect(resolveDataSource(parseUrlState('?source=./snapshot&mock=1')).kind).toBe('static')
    expect(staticOverviewUrl('./s/')).toBe('./s/overview.json')
  })

  it('keeps a served client on its own origin', () => {
    const origin = 'http://127.0.0.1:47811'
    expect(resolveDataSource(parseUrlState('?source=https%3A%2F%2Fexample.org%2Fsnap'), undefined, origin).kind).toBe('invalid')
    expect(resolveDataSource(parseUrlState('?source=%2F%2Fexample.org%2Fsnap'), undefined, origin).kind).toBe('invalid')
    expect(resolveDataSource(parseUrlState('?source=./snapshot'), undefined, origin)).toEqual({ kind: 'static', base: './snapshot/' })
    expect(resolveDataSource(parseUrlState('?source=http%3A%2F%2F127.0.0.1%3A47811%2Fsnap'), undefined, origin)).toEqual({ kind: 'static', base: 'http://127.0.0.1:47811/snap/' })
    expect(resolveDataSource(parseUrlState(''), undefined, origin)).toEqual({ kind: 'api' })
  })

  it('refuses a source with any other scheme', () => {
    expect(resolveDataSource(parseUrlState('?source=javascript%3Aalert(1)')).kind).toBe('invalid')
    expect(resolveDataSource(parseUrlState('?source=data%3Atext%2Fplain%2Cx')).kind).toBe('invalid')
  })

  it('uses a build-time default source only when the URL names none', () => {
    expect(resolveDataSource(parseUrlState(''), './snapshot')).toEqual({ kind: 'static', base: './snapshot/' })
    expect(resolveDataSource(parseUrlState('?mock=1'), './snapshot')).toEqual({ kind: 'mock' })
  })
})

describe('contextLanding', () => {
  // The overview comes from the server as it is: `global` is its field
  // for the user level, whatever the app calls that level itself.
  it('reads the user level from the overview the server sends', () => {
    const overview = JSON.parse('{"global":true,"targets":["claude"]}')
    expect(contextLanding({ kind: 'api' }, overview)).toBe(false)
    expect(contextLanding({ kind: 'api' }, { targets: ['claude'] })).toBe(true)
    expect(contextLanding({ kind: 'api' }, { targets: [] })).toBe(false)
  })
})

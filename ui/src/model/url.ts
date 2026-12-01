// URL state. Every navigable choice lives in the query string, so a link
// reproduces the screen: `?view=lifecycle`. No router library: the app
// parses location.search and pushes history. An address with no `view`
// opens the default page for its data source (see defaultView).

import type { ConversationTool } from '../contract'
import { isConversationTool } from './conversations'

export const SECTION_VIEWS = ['context', 'authority', 'tools', 'lifecycle', 'settings'] as const
/** Every page: Conversations, the sections, then Setup health, which lists their findings together. */
export const VIEWS = ['conversations', ...SECTION_VIEWS, 'health'] as const
export type ViewId = (typeof VIEWS)[number]

export interface UrlState {
  view: ViewId
  /** The selected group within a section. */
  tab?: string
  /** The section search. */
  q?: string
  /** The selected place in Conversations; All is the default. */
  place?: 'local' | 'cloud'
  tool?: ConversationTool
  /** The linked item, field, or finding (see identity.ts). */
  entry?: string
  /** The coding tool chosen in Context size. */
  target?: string
  /** The file Context size counts scoped rules for. */
  file?: string
  mock: boolean
  /** Static snapshot directory or URL. */
  source?: string
}

function isView(value: string | null): value is ViewId {
  return !!value && (VIEWS as readonly string[]).includes(value)
}

/**
 * The page an address without `view` opens. Conversations needs a running
 * server, or the mock fixture, to list chats; a static snapshot has none,
 * so it opens on Context, as does a source the page refused.
 */
function defaultView(source: DataSource): ViewId {
  if (source.kind === 'api' || source.kind === 'mock') return 'conversations'
  return 'context'
}

/** Reads the address; `defaultSource` is the build-time snapshot source, which decides the default page with `mock` and `source`. */
export function parseUrlState(search: string, defaultSource?: string): UrlState {
  const params = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search)
  const view = params.get('view')
  const rawSource = params.get('source')?.trim()
  const source = rawSource && rawSource.length <= 2048 ? rawSource : undefined
  const mock = params.get('mock') === '1' || params.get('mock') === 'true'
  const q = params.get('q') ?? ''
  const entry = params.get('entry') ?? ''
  const tab = params.get('tab') ?? ''
  const target = params.get('target') ?? ''
  const file = params.get('file') ?? ''
  const place = params.get('place')
  const tool = params.get('tool')
  return {
    view: isView(view) ? view : defaultView(resolveDataSource({ mock, source }, defaultSource)),
    tab: /^[a-z][a-z0-9-]{0,47}$/.test(tab) ? tab : undefined,
    q: q && q.length <= 512 ? q : undefined,
    entry: entry && entry.length <= 2048 ? entry : undefined,
    target: /^[a-z][a-z0-9-]{0,47}$/.test(target) ? target : undefined,
    file: file && file.length <= 1024 ? file : undefined,
    tool: isConversationTool(tool) ? tool : undefined,
    place: place === 'local' || place === 'cloud' ? place : undefined,
    mock,
    source,
  }
}

/** Serializes in a fixed order and leaves defaults out, so links stay short and stable; the default page depends on the data source, as in parseUrlState. */
export function serializeUrlState(state: UrlState, defaultSource?: string): string {
  const params = new URLSearchParams()
  if (state.view !== defaultView(resolveDataSource(state, defaultSource))) params.set('view', state.view)
  if (state.tab) params.set('tab', state.tab)
  if (state.q) params.set('q', state.q)
  if (state.place) params.set('place', state.place)
  if (state.tool) params.set('tool', state.tool)
  if (state.entry) params.set('entry', state.entry)
  if (state.target) params.set('target', state.target)
  if (state.file) params.set('file', state.file)
  if (state.source) params.set('source', state.source)
  else if (state.mock) params.set('mock', '1')
  const query = params.toString()
  return query ? `?${query}` : ''
}

/** Applies a patch; the data source carries over, and a new section starts without the old search or link. */
export function nextState(state: UrlState, patch: Partial<UrlState>): UrlState {
  const base = patch.view && patch.view !== state.view ? { ...state, tab: undefined, q: undefined, entry: undefined, target: undefined, file: undefined, place: undefined, tool: undefined } : state
  return { ...base, ...patch }
}

export type DataSource =
  | { kind: 'api' }
  | { kind: 'mock' }
  | { kind: 'static'; base: string }
  | { kind: 'invalid'; value: string; reason: string }

const SCHEME = /^[a-z][a-z0-9+.-]*:/i

/**
 * Decides where the overview comes from. `?source=` names a static
 * snapshot directory (relative to the page) or an http(s) URL; `?mock=1`
 * loads the bundled fixture; otherwise a build-time default source
 * applies, and without one the client asks the server's /api. A client
 * that `agnostic-ai serve` hosts passes its `servedOrigin`, and then reads
 * snapshots only from that origin.
 */
export function resolveDataSource(state: Pick<UrlState, 'mock' | 'source'>, defaultSource?: string, servedOrigin?: string): DataSource {
  const raw = state.source ?? (state.mock ? undefined : defaultSource?.trim() || undefined)
  if (raw !== undefined) {
    if (SCHEME.test(raw) && !/^https?:/i.test(raw)) {
      return { kind: 'invalid', value: raw, reason: 'A snapshot source must be a relative directory or an http(s) URL.' }
    }
    if (servedOrigin !== undefined && !sameOrigin(raw, servedOrigin)) {
      return { kind: 'invalid', value: raw, reason: 'The local server reads snapshots only from its own address, so a link cannot show another site\'s setup here.' }
    }
    return { kind: 'static', base: raw.endsWith('/') ? raw : `${raw}/` }
  }
  if (state.mock) return { kind: 'mock' }
  return { kind: 'api' }
}

/** Reports whether raw, resolved against origin, stays on that origin; `//host` counts as another site. */
function sameOrigin(raw: string, origin: string): boolean {
  try {
    return new URL(raw, `${origin}/`).origin === origin
  } catch {
    return false
  }
}

/** Context size can load its report: a running server or the bundled fixture, never a static snapshot. */
export function contextUsageAvailable(source: DataSource): boolean {
  return source.kind === 'api' || source.kind === 'mock'
}

/** Context size should open first: it can load, the server reads a project, and the project has a coding tool to size. */
export function contextLanding(source: DataSource, overview: { global?: boolean; targets: unknown[] } | undefined): boolean {
  return contextUsageAvailable(source) && !!overview && overview.global !== true && overview.targets.length > 0
}

export function staticOverviewUrl(base: string): string {
  return `${base}overview.json`
}

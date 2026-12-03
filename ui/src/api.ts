// Loading the overview. Three sources share one interface:
//
//   api     the running server: GET /api/views/overview
//   mock    the fixture bundled with the client (?mock=1)
//   static  a committed snapshot directory or URL (?source=…), read with
//           plain fetch
//
// Every response is normalized before the UI reads it.

import { API, CONTEXT_SCHEMA_VERSION, OVERVIEW_SCHEMA_VERSION, type Conversation, type ConversationMarkRequest, type ConversationRenameRequest, type ConversationDeleteRequest, type ConversationDeleteReply, type ContextView, type ConversationOpenReply, type ConversationOpenRequest, type ConversationStopShellReply, type ConversationStopShellRequest, type ConversationTool, type ConversationsView, type HookSpecPreview, type HookSpecRequest, type SourceView, type MCPSpecPreview, type NativeHolder, type OverviewView, type PermissionEditRequest, type ProtectedEditRequest, type SpecMovePreview, type SpecMoveRequest } from './contract'
import { filterConversations, isConversationProcessRef } from './model/conversations'
import { normalizeContextView, normalizeConversationsView, normalizeOverviewView } from './model/normalize'
import { parsePermissionPreview } from './model/permission-edit'
import { parseProtectedPreview } from './model/protected-edit'
import { USER_SETUP_MISSING } from './model/spec-move'
import { sessionHeaders } from './settings-api'
import { staticOverviewUrl, type DataSource } from './model/url'

export interface Loaded<T> {
  data: T
  /** Where the document came from, as the JSON inspector shows it. */
  endpoint: string
  /** Set when the document declares a schema this client does not render. */
  schemaWarning?: string
}

const development = import.meta.env.DEV && !import.meta.env.VITE_SERVED

export function serverRecoveryHint(userLevel?: boolean, dev = development): string {
  if (dev) {
    const scope = userLevel ? '--scope user' : '--dir internal/authority/testdata/demo-project'
    return `If the local server has stopped, restart it from the checkout with go run ./cmd/agnostic-ai serve ${scope}, then press Retry.`
  }
  let restart = 'agnostic-ai view again in your project'
  if (userLevel === true) restart = 'agnostic-ai view --scope user again'
  if (userLevel === undefined) restart += ', or agnostic-ai view --scope user for user settings'
  return `This tab cannot reach the local server. Run ${restart}. Continue in the tab it opens.`
}

type LoadHint = string | ((userLevel?: boolean) => string)

export class LoadError extends Error {
  readonly hint?: LoadHint
  readonly status?: number
  constructor(message: string, hint?: LoadHint, status?: number) {
    super(message)
    this.name = 'LoadError'
    this.hint = hint
    this.status = status
  }
}

function resolveUrl(path: string): string {
  return new URL(path, document.baseURI).toString()
}

async function readError(res: Response): Promise<string> {
  try {
    const text = await res.text()
    try {
      const body = JSON.parse(text) as { error?: unknown; message?: unknown }
      if (typeof body.error === 'string') return body.error
      if (typeof body.message === 'string') return body.message
    } catch {
      // Not JSON; fall through to the text.
    }
    return text.trim().slice(0, 300) || res.statusText
  } catch {
    return res.statusText
  }
}

async function getResponse(url: string, signal: AbortSignal | undefined, snapshotHint?: string, tag?: string): Promise<Response> {
  try {
    return await fetch(url, { signal, headers: { Accept: 'application/json', ...(tag ? { 'If-None-Match': tag } : {}) } })
  } catch (err) {
    if ((err as Error).name === 'AbortError') throw err
    throw new LoadError(`Could not reach ${url}.`, snapshotHint ?? serverRecoveryHint)
  }
}

async function responseJson(res: Response, url: string, snapshotHint?: string): Promise<unknown> {
  if (!res.ok) {
    const message = await readError(res)
    const gateway = res.status === 502 || res.status === 503 || res.status === 504 || (res.status === 500 && /ECONNREFUSED|proxy/i.test(message))
    const hint = snapshotHint ?? (development && gateway ? serverRecoveryHint : undefined)
    throw new LoadError(`${url} answered ${res.status}: ${message}`, hint, res.status)
  }
  try {
    return await res.json()
  } catch {
    throw new LoadError(`${url} did not return JSON.`, snapshotHint, res.status)
  }
}

async function getJson(url: string, signal: AbortSignal | undefined, snapshotHint?: string): Promise<unknown> {
  return responseJson(await getResponse(url, signal, snapshotHint), url, snapshotHint)
}

function schemaWarning(found: string, expected: string): string | undefined {
  if (found === expected) return undefined
  return `This client renders ${expected}; the source declares ${found || 'no schema version'}. Fields it does not know are left out.`
}

export async function loadOverview(source: DataSource, signal?: AbortSignal): Promise<Loaded<OverviewView>> {
  switch (source.kind) {
    case 'invalid':
      throw new LoadError(source.reason)
    case 'mock': {
      const module = await import('./fixtures/overview.mock.json')
      const data = normalizeOverviewView(module.default)
      return { data, endpoint: 'Mock fixture src/fixtures/overview.mock.json', schemaWarning: schemaWarning(data.schemaVersion, OVERVIEW_SCHEMA_VERSION) }
    }
    case 'static': {
      const path = staticOverviewUrl(source.base)
      const data = normalizeOverviewView(await getJson(resolveUrl(path), signal, 'Check that the snapshot directory holds overview.json.'))
      return { data, endpoint: `Static file ${path}`, schemaWarning: schemaWarning(data.schemaVersion, OVERVIEW_SCHEMA_VERSION) }
    }
    case 'api': {
      const data = normalizeOverviewView(await getJson(API.overview, signal))
      return { data, endpoint: `GET ${API.overview}`, schemaWarning: schemaWarning(data.schemaVersion, OVERVIEW_SCHEMA_VERSION) }
    }
  }
}

/** Context size for one target, from the server or the mock fixture; a static snapshot has none. */
export async function loadContext(source: DataSource, target: string | undefined, file: string, signal?: AbortSignal): Promise<Loaded<ContextView>> {
  if (source.kind === 'mock') {
    const module = await import('./fixtures/context.mock.json')
    const data = normalizeContextView(module.default)
    return { data, endpoint: 'Mock fixture src/fixtures/context.mock.json', schemaWarning: schemaWarning(data.schemaVersion, CONTEXT_SCHEMA_VERSION) }
  }
  if (source.kind !== 'api') throw new LoadError('Context size needs agnostic-ai view running.')
  const params = new URLSearchParams()
  if (target) params.set('target', target)
  if (file) params.set('file', file)
  const query = params.toString()
  const path = query ? `${API.context}?${query}` : API.context
  const data = normalizeContextView(await getJson(path, signal))
  return { data, endpoint: `GET ${path}`, schemaWarning: schemaWarning(data.schemaVersion, CONTEXT_SCHEMA_VERSION) }
}

const CONVERSATIONS_SCHEMA_VERSION: ConversationsView['schemaVersion'] = 'conversations/v1'

export const CONVERSATIONS_NEED_SERVER = 'Conversations need agnostic-ai running on your computer.'

/**
 * One week of chats from the server, with routes for the editor chosen in
 * Settings: without `before` the first page (every open, blocked or unread
 * chat and the past week), with it the week before that time. The mock fixture is a single
 * page with no next; a static snapshot has none.
 */
/** Which page of the list to load: the week before `before`, matching `query` and `tool`. */
export interface ConversationsPage {
  before?: string
  query?: string
  tool?: ConversationTool
}

export interface LoadedConversations extends Loaded<ConversationsView> {
  tag?: string
}

export async function loadConversations(source: DataSource, editor: string, page: ConversationsPage, signal?: AbortSignal, previous?: LoadedConversations): Promise<LoadedConversations> {
  switch (source.kind) {
    case 'invalid':
      throw new LoadError(source.reason)
    case 'static':
      throw new LoadError(CONVERSATIONS_NEED_SERVER)
    case 'mock': {
      // The fixture is one week; a search or tool filter applies the server's rule to it.
      const module = await import('./fixtures/conversations.mock.json')
      const data = normalizeConversationsView(module.default)
      const query = page.query?.trim() ?? ''
      const rows = filterConversations(data.conversations, query, page.tool ?? 'all')
      const filtered = { ...data, conversations: rows, ...(query ? { matches: rows.length } : {}) }
      return { data: filtered, endpoint: 'Mock fixture src/fixtures/conversations.mock.json', schemaWarning: schemaWarning(data.schemaVersion, CONVERSATIONS_SCHEMA_VERSION) }
    }
    case 'api': {
      const params = new URLSearchParams({ editor })
      if (page.before) params.set('before', page.before)
      if (page.query?.trim()) params.set('q', page.query.trim())
      if (page.tool) params.set('tool', page.tool)
      const path = `${API.conversations}?${params}`
      const endpoint = `GET ${path}`
      const tag = previous?.endpoint === endpoint ? previous.tag : undefined
      const response = await getResponse(path, signal, undefined, tag)
      if (response.status === 304 && tag && previous) return previous
      const data = normalizeConversationsView(await responseJson(response, path))
      return { data, endpoint, schemaWarning: schemaWarning(data.schemaVersion, CONVERSATIONS_SCHEMA_VERSION), tag: response.headers.get('ETag') ?? undefined }
    }
  }
}

export async function findConversation(source: DataSource, editor: string, depth: number, selected: Pick<Conversation, 'tool' | 'id'>, query?: string): Promise<Conversation | undefined> {
  let before: string | undefined
  for (let at = 0; at < Math.max(1, depth); at++) {
    const loaded = await loadConversations(source, editor, { query, before })
    const row = loaded.data.conversations.find((row) => row.tool === selected.tool && row.id === selected.id)
    if (row) return row
    before = loaded.data.next
    if (!before) break
  }
  return undefined
}

/** The server's answer to an open request, or why the request got no answer. */
export type ConversationOpenOutcome =
  | { kind: 'reply'; reply: ConversationOpenReply }
  | { kind: 'failed'; message: string }

function parseOpenReply(raw: unknown): ConversationOpenReply | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const reply = raw as Record<string, unknown>
  if (typeof reply.opened !== 'boolean' || typeof reply.message !== 'string') return undefined
  return {
    opened: reply.opened,
    message: reply.message,
    ...(reply.opened && reply.guessed === true ? { guessed: true } : {}),
    ...(reply.reached === 'parent' || reply.reached === 'subagent' ? { reached: reply.reached } : {}),
    ...(typeof reply.command === 'string' && reply.command ? { command: reply.command } : {}),
  }
}

/** Asks the server to open one conversation where it lives. A failed request resolves with its reason, never throws. */
export async function openConversation(request: ConversationOpenRequest): Promise<ConversationOpenOutcome> {
  let res: Response
  try {
    res = await fetch(API.conversationOpen, { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...sessionHeaders() }, body: JSON.stringify(request) })
  } catch {
    return { kind: 'failed', message: 'Could not reach the server to open the conversation.' }
  }
  if (!res.ok) return { kind: 'failed', message: `The server answered ${res.status}: ${await readError(res)}` }
  let body: unknown
  try {
    body = await res.json()
  } catch {
    return { kind: 'failed', message: 'The server did not answer with JSON.' }
  }
  const reply = parseOpenReply(body)
  if (!reply) return { kind: 'failed', message: 'The server answered without an opened flag and a message.' }
  return { kind: 'reply', reply }
}

export async function stopConversationShell(request: ConversationStopShellRequest): Promise<ConversationStopShellReply> {
  let res: Response
  try {
    res = await fetch(API.conversationStopShell, { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...sessionHeaders() }, body: JSON.stringify(request) })
  } catch {
    throw new Error('Could not reach the server to stop the shell.')
  }
  if (!res.ok) throw new Error(await readError(res) || `The server answered ${res.status}.`)
  const body: unknown = await res.json().catch(() => undefined)
  if (body && typeof body === 'object' && !Array.isArray(body)) {
    const { stillRunning } = body as Record<string, unknown>
    if (stillRunning === undefined) return {}
    if (Array.isArray(stillRunning) && stillRunning.every(isConversationProcessRef)) return { stillRunning }
  }
  throw new Error('The server sent an unreadable reply. Check the shell before retrying.')
}

async function conversationMutation(path: string, request: unknown): Promise<Response> {
  let response: Response
  try {
    response = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...sessionHeaders() }, body: JSON.stringify(request) })
  } catch {
    throw new Error('Could not reach the server to change the conversation.')
  }
  if (!response.ok) {
    const body: unknown = await response.json().catch(() => undefined)
    let message = `The server answered ${response.status}.`
    if (body && typeof body === 'object') {
      const { error, removed, remaining } = body as Record<string, unknown>
      if (typeof error === 'string') message = error
      if (Array.isArray(removed) && removed.every((path) => typeof path === 'string') && removed.length) message += ` Removed: ${removed.join(', ')}.`
      if (Array.isArray(remaining) && remaining.every((path) => typeof path === 'string') && remaining.length) message += ` Remaining: ${remaining.join(', ')}.`
    }
    throw new Error(message)
  }
  return response
}

export async function markConversation(request: ConversationMarkRequest): Promise<void> {
  await conversationMutation(API.conversationMark, request)
}

export async function renameConversation(request: ConversationRenameRequest): Promise<void> {
  await conversationMutation(API.conversationRename, request)
}

export async function deleteConversation(request: ConversationDeleteRequest): Promise<ConversationDeleteReply> {
  const response = await conversationMutation(API.conversationDelete, request)
  const body: unknown = await response.json().catch(() => undefined)
  if (!body || typeof body !== 'object' || !('deleted' in body) || body.deleted !== true) throw new Error('The server did not confirm deletion. Refresh the list before retrying.')
  const { freedBytes, note } = body as Record<string, unknown>
  return { deleted: true, ...(typeof freedBytes === 'number' ? { freedBytes } : {}), ...(typeof note === 'string' ? { note } : {}) }
}

/** One listed file's content from the running server. */
export async function loadSource(path: string, signal?: AbortSignal): Promise<SourceView> {
  const data = await getJson(`${API.source}?${new URLSearchParams({ path })}`, signal) as Partial<SourceView>
  return {
    path: data.path ?? path,
    kind: data.kind ?? '',
    frontmatter: Array.isArray(data.frontmatter) ? data.frontmatter : [],
    body: typeof data.body === 'string' ? data.body : '',
    bytes: typeof data.bytes === 'number' ? data.bytes : 0,
    truncated: data.truncated === true,
    withheld: data.withheld === true,
  }
}

/** An edit the server refused, with the validation problems it found. */
export class EditError extends Error {
  readonly problems: string[]
  /** 409 means the file changed after the page loaded; nothing was written. */
  readonly status?: number
  constructor(message: string, problems: string[] = [], status?: number) {
    super(message)
    this.name = 'EditError'
    this.problems = problems
    this.status = status
  }
}

/** POSTs one toggle edit; the server validates it and restores the file when it fails. */
export async function postEdit(path: string, body: unknown): Promise<{ file?: string }> {
  let res: Response
  try {
    res = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...sessionHeaders() }, body: JSON.stringify(body) })
  } catch {
    throw new EditError('Could not reach the server to save the change.')
  }
  if (res.ok) {
    try {
      const reply = (await res.json()) as { file?: unknown }
      return typeof reply.file === 'string' ? { file: reply.file } : {}
    } catch {
      return {}
    }
  }
  let reply: { error?: string; problems?: string[] } = {}
  try {
    reply = (await res.json()) as typeof reply
  } catch {
    // Not JSON; fall back to the status.
  }
  throw new EditError(reply.error ?? `The server answered ${res.status}.`, reply.problems ?? [], res.status)
}

export async function editPermissions(body: PermissionEditRequest) {
  let res: Response
  try {
    res = await fetch(API.editPermissions, {
      method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...sessionHeaders() }, body: JSON.stringify(body),
    })
  } catch {
    throw new EditError('Could not reach the server to save the rules.')
  }
  if (!res.ok) throw new EditError(await readError(res), [], res.status)
  return parsePermissionPreview(await res.json())
}

export async function editProtected(body: ProtectedEditRequest) {
  let res: Response
  try {
    res = await fetch(API.editProtected, {
      method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify(body),
    })
  } catch {
    throw new EditError('Could not reach the server to save the protected paths.')
  }
  if (!res.ok) throw new EditError(await readError(res), [], res.status)
  return parseProtectedPreview(await res.json())
}

export async function importMCPSpec(action: 'preview' | 'apply', audience: 'shared' | 'personal', name: string, holder: NativeHolder, expected?: string): Promise<MCPSpecPreview> {
  let res: Response
  try {
    res = await fetch(API.editMCP, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...sessionHeaders() },
      body: JSON.stringify({ action, audience, name, target: holder.target, path: holder.path, scope: holder.scope, expected }),
    })
  } catch {
    throw new EditError('Could not reach the server. Try again when it is running.')
  }
  if (!res.ok) throw new EditError(await readError(res), [], res.status)
  return await res.json() as MCPSpecPreview
}

export async function addHookSpec(request: HookSpecRequest): Promise<HookSpecPreview> {
  let res: Response
  try {
    res = await fetch(API.editHook, { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...sessionHeaders() }, body: JSON.stringify(request) })
  } catch {
    throw new EditError('Could not reach the server. Try again when it is running.')
  }
  if (!res.ok) {
    let reply: { error?: string; problems?: string[] } = {}
    try {
      reply = (await res.json()) as typeof reply
    } catch {
      // Not JSON; fall back to the status.
    }
    throw new EditError(reply.error ?? `The server answered ${res.status}.`, reply.problems ?? [], res.status)
  }
  return await res.json() as HookSpecPreview
}

/** Copies or moves one shared spec to the other level, after a preview. */
export async function moveSpec(request: SpecMoveRequest): Promise<SpecMovePreview> {
  let res: Response
  try {
    res = await fetch(API.editSpecMove, { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify(request) })
  } catch {
    throw new EditError('Could not reach the server. Try again when it is running.')
  }
  if (!res.ok) {
    let reply: { error?: string; missing?: boolean } = {}
    try {
      reply = (await res.json()) as typeof reply
    } catch {
      // Not JSON; fall back to the status.
    }
    throw new EditError(reply.missing === true ? USER_SETUP_MISSING : reply.error ?? `The server answered ${res.status}.`, [], res.status)
  }
  return await res.json() as SpecMovePreview
}

import { API, type UserCreateReply, type SwitchReply } from '../contract'
import { postJSON } from '../settings-api'

/** What `/api/health` says this server reads. */
export interface ServedConfig {
  root: string
  userLevel: boolean
  /** The project a user-level server started in. */
  projectRoot?: string
  /** The agnostic-ai version that serves the page, as `--version` prints it. */
  version?: string
  /** Names the serving build when it is not a published release, such as dev-4804ee2. */
  devBuild?: string
  /** The config's `requires`, as written. */
  requires?: string
  /** Whether the serving version meets `requires`; null when it is not a release the check can place. */
  requiresMet?: boolean | null
}

export interface SwitchOffer {
  label: string
  title: string
  /** The command that opens the same page when the server cannot. */
  command: string
}

export function parseServedConfig(value: unknown): ServedConfig | undefined {
  if (!value || typeof value !== 'object') return undefined
  const health = value as Record<string, unknown>
  if (typeof health.root !== 'string') return undefined
  const served: ServedConfig = { root: health.root, userLevel: health.global === true }
  if (served.userLevel && typeof health.projectRoot === 'string' && health.projectRoot) served.projectRoot = health.projectRoot
  if (typeof health.version === 'string' && health.version) served.version = health.version
  if (typeof health.devBuild === 'string' && health.devBuild) served.devBuild = health.devBuild
  if (typeof health.requires === 'string' && health.requires) {
    served.requires = health.requires
    served.requiresMet = typeof health.requiresMet === 'boolean' ? health.requiresMet : null
  }
  return served
}

function shellQuote(path: string): string {
  return `'${path.replaceAll("'", "'\\''")}'`
}

export function baseName(path: string): string {
  return path.replace(/[\\/]+$/, '').split(/[\\/]/).pop() || path
}

export function switchOffer(served: ServedConfig): SwitchOffer | undefined {
  if (!served.userLevel) {
    return {
      label: 'Open user-level view',
      title: 'Open your user setup in a new tab, starting its server when none runs',
      command: 'agnostic-ai view --scope user',
    }
  }
  if (!served.projectRoot) return undefined
  return {
    label: `Open project ${baseName(served.projectRoot)}`,
    title: `Open ${served.projectRoot} in a new tab, starting its server when none runs`,
    command: `agnostic-ai view --dir ${shellQuote(served.projectRoot)}`,
  }
}

const LOOPBACK_HOSTS = new Set(['127.0.0.1', '[::1]', 'localhost'])

export function parseSwitchReply(value: unknown): SwitchReply {
  const reply = (value && typeof value === 'object' ? value : {}) as Record<string, unknown>
  let url: URL | undefined
  try {
    url = typeof reply.url === 'string' ? new URL(reply.url) : undefined
  } catch {
    url = undefined
  }
  if (!url || url.protocol !== 'http:' || !LOOPBACK_HOSTS.has(url.hostname) || url.pathname !== '/' || url.search || url.hash || typeof reply.root !== 'string') {
    throw new Error('invalid switch reply')
  }
  return { url: url.toString(), root: reply.root, global: reply.global === true, started: reply.started === true }
}

export const USER_SETUP_TITLE = 'No user setup yet'
export const USER_SETUP_BODY =
  'One folder for your own rules, skills, agents, hooks, settings and MCP servers. Run "agnostic-ai sync --scope user" and every project gets them. Project specs never merge with it, so team defaults stay in the project. Put private files in "local/", which git ignores. Keep the folder in its own git repo and push it to a remote to back it up.'

export function userSetupCreated(root: string): string {
  return `Created ${root}. Add files, then run "agnostic-ai sync --scope user".`
}

/** The switch found no user setup; the page offers to create it. */
export class UserSetupError extends Error {
  readonly root: string
  constructor(root: string, message: string) {
    super(message)
    this.name = 'UserSetupError'
    this.root = root
  }
}

async function readJSON(res: Response): Promise<unknown> {
  try {
    return await res.json()
  } catch {
    return undefined
  }
}

function errorText(error: string | undefined, status: number): string {
  return error ?? `The server answered ${status}.`
}

export async function requestSwitch(fetcher: typeof fetch = fetch): Promise<SwitchReply> {
  const result = await postJSON(API.switch, {}, { failure: 'Could not reach the server to open the other configuration.', fetcher })
  if (result.kind === 'network') throw new Error(result.message)
  if (result.kind === 'http') {
    const { status, error, extra } = result
    const message = errorText(error, status)
    if (status === 409 && extra.missing === true && typeof extra.root === 'string') {
      throw new UserSetupError(extra.root, message)
    }
    throw new Error(message)
  }
  return parseSwitchReply(await readJSON(result.response))
}

export async function createUserSetup(git: boolean, fetcher: typeof fetch = fetch): Promise<UserCreateReply> {
  const result = await postJSON(API.globalCreate, { git }, { failure: 'Could not reach the server to create the user setup.', fetcher })
  if (result.kind === 'network') throw new Error(result.message)
  if (result.kind === 'http') throw new Error(errorText(result.error, result.status))
  const body = await readJSON(result.response)
  const reply = (body && typeof body === 'object' ? body : {}) as Record<string, unknown>
  if (typeof reply.root !== 'string') throw new Error('invalid create reply')
  const created = Array.isArray(reply.created) ? reply.created.filter((c): c is string => typeof c === 'string') : []
  return { root: reply.root, created, git: typeof reply.git === 'string' ? reply.git : '' }
}

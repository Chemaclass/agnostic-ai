import { test as base, expect, type Page } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const run = process.env.COMPANION_LIVE_DIR
if (!run) throw new Error('COMPANION_LIVE_DIR is not set: run these specs with make companion-e2e-live')
export const LIVE = run
export const BIN = process.env.AGNOSTIC_AI_BIN ?? ''
export const PORT = Number(process.env.COMPANION_LIVE_PORT ?? 4340)
const scripts = fileURLToPath(new URL('../../../companion/dev/live/', import.meta.url))
export const CLI_SH = path.join(scripts, 'cli.sh')
export const ENV_SH = path.join(scripts, 'env.sh')
export const HOME = path.join(LIVE, 'home')
export const STATE = path.join(LIVE, 'state')
export const seed = JSON.parse(fs.readFileSync(path.join(STATE, 'seed.json'), 'utf8'))
export const CONFIG_DIR: string = seed.configDir
export const MARKS = path.join(CONFIG_DIR, 'conversation-marks.json')
export const COMPANION_SETTINGS = path.join(CONFIG_DIR, 'companion.json')
export const HOME_CONFIG = path.join(HOME, '.agnostic-ai', 'agnostic-ai.yaml')

/** Lists a process the run started, with a word of its command line, so stop.sh can stop it if the spec cannot. */
export const recordPid = (pid: number | undefined, match: string) => {
  if (pid) fs.appendFileSync(path.join(STATE, 'pids.txt'), `${pid} ${match}\n`)
}

export const readJSON = (file: string) => (fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, 'utf8')) : undefined)
export const readText = (file: string) => (fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : '')
export const mark = (tool: string, id: string) => readJSON(MARKS)?.marks?.[`${tool}:${id}`] ?? {}

/** Runs the CLI under test with the throwaway env; returns stdout and stderr together. */
export function cli(args: string[], options: { input?: string; cwd?: string; bin?: string } = {}): string {
  const env = { ...process.env }
  try {
    return execFileSync(CLI_SH, args, { input: options.input, cwd: options.cwd ?? seed.shop, env: options.bin ? { ...env, AGNOSTIC_AI_BIN: options.bin } : env, encoding: 'utf8', stdio: ['pipe', 'pipe', 'pipe'], timeout: 120_000 })
  } catch (error: any) {
    return `${error.stdout ?? ''}${error.stderr ?? ''}[exit ${error.status}]`
  }
}

/** Every file under root with its modification time and size, relative to root. */
export function tree(root: string): Map<string, string> {
  const out = new Map<string, string>()
  const walk = (dir: string) => {
    if (!fs.existsSync(dir)) return
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name)
      if (entry.isDirectory()) walk(full)
      else if (entry.isFile()) {
        const stat = fs.statSync(full)
        out.set(path.relative(root, full), `${stat.mtimeMs}:${stat.size}:${hash(full)}`)
      }
    }
  }
  walk(root)
  return out
}
const hash = (file: string) => {
  const data = fs.readFileSync(file)
  let h = 0
  for (const byte of data) h = (h * 31 + byte) | 0
  return h
}
export function changed(before: Map<string, string>, after: Map<string, string>): string[] {
  const keys = new Set([...before.keys(), ...after.keys()])
  return [...keys].filter((key) => before.get(key) !== after.get(key)).sort()
}

const problems = path.join(STATE, 'page-problems.jsonl')

/** The test's page, with every console error, page error and failed request written to state/page-problems.jsonl. */
export const test = base.extend<{ page: Page }>({
  page: async ({ page }, use, info) => {
    const note = (kind: string, detail: string) => fs.appendFileSync(problems, JSON.stringify({ test: info.title, kind, detail, at: new Date().toISOString() }) + '\n')
    page.on('console', (message) => { if (message.type() === 'error' || message.type() === 'warning') note(`console.${message.type()}`, message.text()) })
    page.on('pageerror', (error) => note('pageerror', `${error.message}\n${error.stack ?? ''}`))
    page.on('requestfailed', (request) => {
      const failure = request.failure()?.errorText ?? ''
      if (!request.url().includes('/dev/events') && failure !== 'net::ERR_ABORTED') note('requestfailed', `${request.method()} ${request.url()} ${failure}`)
    })
    page.on('response', async (response) => {
      if (response.status() >= 400) {
        let body = ''
        try { body = (await response.text()).slice(0, 300) } catch {}
        note(`http.${response.status()}`, `${response.request().method()} ${new URL(response.url()).pathname} ${body}`)
      }
    })
    await use(page)
  },
})
export { expect }

export async function openPanel(page: Page) {
  await page.goto('/panel.html')
  await expect(page.getByLabel('Search every conversation')).toBeVisible()
  await expect(page.locator('#list .row, #list > .empty').first()).toBeVisible({ timeout: 20_000 })
}
export const row = (page: Page, title: string) => page.getByRole('listitem').and(page.locator('#list .row')).filter({ hasText: title })
export const group = (page: Page, name: string) => page.locator('#list').getByRole('button', { name: new RegExp(`^${name} \\d+$`) })
export async function openSettings(page: Page) {
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Settings' })).toBeVisible()
}
export async function rowMenu(page: Page, title: string) {
  // Playwright scrolls a partly shown row into view before it clicks, and the
  // list closes its menu on scroll; scroll first and let the event pass.
  await row(page, title).scrollIntoViewIfNeeded()
  await page.waitForTimeout(300)
  await row(page, title).click({ button: 'right' })
  const menu = page.getByRole('menu', { name: 'Conversation' })
  await expect(menu).toBeVisible()
  return menu
}

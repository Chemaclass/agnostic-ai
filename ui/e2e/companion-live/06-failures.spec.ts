import { spawn, type ChildProcess } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { test, expect, openSettings, cli, group, HOME_CONFIG, BIN, ENV_SH, LIVE, PORT, STATE, recordPid } from './live'

test.describe.configure({ mode: 'default' })

const note = (line: string) => fs.appendFileSync(path.join(STATE, 'failure-notes.txt'), line + '\n')
const state = async (page: any, base = '') => (await (await page.request.get(`${base}/dev/state`)).json())

test('flow 7: after the server the companion started is killed, it starts another and the list comes back', async ({ page }) => {
  await page.goto('/panel.html')
  await expect(group(page, 'Working')).toBeVisible({ timeout: 20_000 })
  const before = await state(page)
  expect(before.serverPid).toBeGreaterThan(0)
  recordPid(before.serverPid, `${BIN} serve --global`)
  process.kill(before.serverPid, 'SIGKILL')
  let restarted = 0
  await expect
    .poll(
      async () => {
        restarted = (await state(page)).serverPid ?? 0
        return restarted !== before.serverPid && restarted > 0 && (await group(page, 'Working').isVisible())
      },
      { timeout: 30_000, intervals: [250] },
    )
    .toBe(true)
  note(`after killing serve ${before.serverPid}: restarted as ${restarted}`)
  recordPid(restarted, `${BIN} serve --global`)
})

async function withHarness(env: Record<string, string>, port: number, run: (base: string) => Promise<void>) {
  const log = path.join(STATE, `harness-${port}.log`)
  const child: ChildProcess = spawn('/bin/sh', ['-c', `. "${ENV_SH}" || exit 1; exec "${LIVE}/bin/companion-live"`], {
    env: { ...process.env, ...env, E2ELIVE_ADDR: `127.0.0.1:${port}` },
    stdio: ['ignore', fs.openSync(log, 'a'), fs.openSync(log, 'a')],
    cwd: path.join(LIVE, 'tmp'),
  })
  recordPid(child.pid, `${LIVE}/bin/companion-live`)
  const base = `http://127.0.0.1:${port}`
  try {
    for (let i = 0; i < 40; i++) {
      try { if ((await fetch(`${base}/dev/state`)).ok) break } catch {}
      await new Promise((resolve) => setTimeout(resolve, 250))
    }
    await run(base)
  } finally {
    child.kill('SIGTERM')
    await new Promise((resolve) => child.once('exit', resolve))
  }
}

test('flow 7: AGNOSTIC_AI_BIN naming a missing file is reported on the page', async ({ page }) => {
  await withHarness({ AGNOSTIC_AI_BIN: path.join(LIVE, 'no-such-agnostic-ai') }, PORT + 1, async (base) => {
    await page.goto(`${base}/panel.html`)
    const trouble = page.locator('main')
    await expect(trouble).toContainText(/AGNOSTIC_AI_BIN/, { timeout: 20_000 })
    const text = (await trouble.innerText()).replace(/\s+/g, ' ')
    note(`missing binary page text: ${text.slice(0, 600)}`)
    note(`missing binary /api/inbox: ${(await (await page.request.get(`${base}/api/inbox`)).text()).slice(0, 400)}`)
    await openSettings(page)
    note(`missing binary settings: ${(await page.getByRole('region', { name: 'Settings' }).innerText()).replace(/\s+/g, ' ').slice(0, 600)}`)
  })
})

test('flow 7: an installed release as AGNOSTIC_AI_BIN: what the page says', async ({ page }) => {
  const brew = process.env.E2ELIVE_RELEASE_BIN ?? ''
  test.skip(!brew || !fs.existsSync(brew), 'no installed agnostic-ai release on PATH')
  note(`release version: ${cli(['--version'], { bin: brew }).trim()}; built version: ${cli(['--version']).trim()}`)
  await withHarness({ AGNOSTIC_AI_BIN: brew }, PORT + 2, async (base) => {
    await page.goto(`${base}/panel.html`)
    await page.waitForTimeout(6_000)
    const text = (await page.locator('main').innerText()).replace(/\s+/g, ' ')
    note(`release page text: ${text.slice(0, 700)}`)
    note(`release /dev/state: ${JSON.stringify(await state(page, base))}`)
    const inbox = await page.request.get(`${base}/api/inbox`)
    note(`release /api/inbox: ${inbox.status()} ${(await inbox.text()).slice(0, 300)}`)
    const listed = await group(page, 'Working').isVisible()
    const mismatch = /does not match this companion/.test(text)
    note(`release: list shown=${listed}, mismatch message=${mismatch}`)
    expect(listed || mismatch).toBe(true)
  })
})

test('flow 7: a malformed home config: the list still loads and the menu says what is wrong; fixing it recovers', async ({ page }) => {
  const original = fs.readFileSync(HOME_CONFIG, 'utf8')
  fs.writeFileSync(HOME_CONFIG, 'targets: [claude, codex\napprovals: {mode: yolo\n')
  try {
    await page.goto('/panel.html')
    await expect(group(page, 'Working')).toBeVisible({ timeout: 20_000 })
    await page.waitForTimeout(3_000)
    note(`malformed config page text: ${(await page.locator('main').innerText()).replace(/\s+/g, ' ').slice(0, 500)}`)
    await openSettings(page)
    const permissions = page.getByRole('region', { name: 'Settings' }).getByRole('group', { name: 'Permissions' })
    const menu = (await page.getByRole('region', { name: 'Settings' }).innerText()).replace(/\s+/g, ' ')
    note(`malformed config settings: ${menu.slice(0, 900)}`)
    note(`malformed config CLI status: ${cli(['approvals', 'status']).trim()}`)
    note(`malformed config /api/settings: ${(await (await page.request.get('/api/settings')).text()).slice(0, 500)}`)
    // The page must not offer a mode it cannot read as if it were set.
    expect(menu).toMatch(/agnostic-ai\.yaml|could not|cannot|does not load|invalid|parse/i)
    void permissions
  } finally {
    fs.writeFileSync(HOME_CONFIG, original)
  }
  await page.reload()
  await openSettings(page)
  await expect(page.getByRole('region', { name: 'Settings' }).getByRole('radio', { name: 'Supervised' })).toBeChecked({ timeout: 10_000 })
})

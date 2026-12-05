import fs from 'node:fs'
import path from 'node:path'
import { test, expect, openPanel, openSettings, rowMenu, readText, CONFIG_DIR, STATE } from './live'

test.describe.configure({ mode: 'default' })

const RECORD = path.join(STATE, 'record.jsonl')
const records = (kind: string) => readText(RECORD).trim().split('\n').filter(Boolean).map((line) => JSON.parse(line)).filter((entry) => entry.kind === kind)
const note = (line: string) => fs.appendFileSync(path.join(STATE, 'pages-notes.txt'), line + '\n')

test('flow 6: GET /api/update reports, and Check for updates runs the real check and reports a result', async ({ page }) => {
  const first = await (await page.request.get('/api/update')).json()
  note(`GET /api/update before: ${JSON.stringify(first)}`)
  expect(['idle', 'failed', 'available', 'unavailable']).toContain(first.state)
  await openPanel(page)
  await openSettings(page)
  const region = page.getByRole('region', { name: 'Settings' })
  await region.getByRole('button', { name: 'Updates', exact: true }).click()
  await region.getByRole('button', { name: 'Check for updates' }).click()
  await expect.poll(async () => (await (await page.request.get('/api/update')).json()).state, { timeout: 30_000 }).not.toBe('checking')
  const after = await (await page.request.get('/api/update')).json()
  note(`GET /api/update after the check: ${JSON.stringify(after)}`)
  const shown = page.getByRole('region', { name: 'Update' }).getByRole('status')
  await expect(shown).toBeVisible()
  const said = (await shown.innerText()).trim()
  note(`Update notice after the check: ${said}`)
  // A hand-made build has no version; the notice must not print "vundefined".
  expect(said).not.toContain('undefined')
  await page.getByRole('region', { name: 'Update' }).getByRole('button', { name: 'Dismiss' }).click()
  expect(['idle', 'available', 'failed']).toContain(after.state)
  if (after.state === 'failed') expect(after.error ?? after.message ?? '').not.toBe('')
  // No update was started.
  expect(records('dialog').filter((entry) => /update/i.test(entry.value))).toEqual([])
})

test('flow 6: Open the dashboard starts agnostic-ai view --global and asks to open its unlock page', async ({ page }) => {
  await openPanel(page)
  const before = records('dashboard').length
  const answer = page.waitForResponse((response) => response.url().endsWith('/api/dashboard') && response.request().method() === 'POST', { timeout: 30_000 })
  await page.getByRole('button', { name: 'Open the dashboard' }).click()
  expect((await answer).status()).toBe(204)
  await expect.poll(() => records('dashboard').length, { timeout: 30_000 }).toBe(before + 1)
  const target = records('dashboard').at(-1).value
  note(`dashboard would open: ${target}`)
  expect(target).toMatch(/^(http:\/\/127\.0\.0\.1:\d+\/|\/.*\.html$)/)
  if (target.startsWith('/')) {
    expect(fs.existsSync(target)).toBe(true)
    expect(target).toContain(path.join(CONFIG_DIR, 'unlock'))
  }
  await expect(page.getByRole('button', { name: 'Open the dashboard' })).toBeEnabled()
})

test('flow 6: a help link opens its docs page through POST /api/docs', async ({ page }) => {
  await openPanel(page)
  const menu = await rowMenu(page, 'Audit every package for unused exports')
  await menu.getByRole('menuitem', { name: /Note files this chat is working on/ }).click()
  const help = page.locator('#mailbox-claims .help-link, [data-help="file-claims"]').filter({ visible: true }).first()
  await expect(help).toBeVisible()
  note(`claims sheet: ${(await page.locator('#mailbox-claims').innerText().catch(() => '')).replace(/\s+/g, ' ').slice(0, 400)}`)
  const before = records('openPage').length
  await help.click()
  await expect.poll(() => records('openPage').length).toBe(before + 1)
  const opened = records('openPage').at(-1).value
  note(`docs link would open: ${opened}`)
  expect(opened).toMatch(/^https:\/\/agnostic-ai\.org\/docs\/[a-z0-9/-]+\/(#[a-z0-9-]+)?$/)
  // A path outside /docs/ is refused.
  const refused = await page.request.post('/api/docs', { data: { path: '/../../etc/passwd' } })
  expect(refused.status()).toBe(400)
})

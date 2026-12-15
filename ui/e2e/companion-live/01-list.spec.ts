import fs from 'node:fs'
import path from 'node:path'
import { test, expect, openPanel, row, group, rowMenu, mark, seed, readText, HOME, STATE } from './live'

test.describe.configure({ mode: 'serial' })

test('flow 1: the list loads from the real server with groups, counts and rows', async ({ page }) => {
  await openPanel(page)
  await expect(group(page, 'Needs you')).toHaveText(/Needs you\s*4/)
  await expect(group(page, 'Working')).toHaveText(/Working\s*1/)
  await expect(group(page, 'Active')).toHaveText(/Active\s*2/)
  await expect(group(page, 'Archived')).toHaveText(/Archived\s*3/)
  await expect(row(page, 'Clean the build folder and rebuild')).toContainText('rm -rf build && make build')
  await expect(row(page, 'Clean the build folder and rebuild')).toContainText('Claude Code · Sonnet 4.5 · shop')
  await expect(row(page, 'Set up the job queue for emails')).toContainText('Which queue backend should I use?')
  await expect(row(page, 'Refactor the search index')).toContainText('Codex · gpt-5.5 · high · docs-site')
  await expect(row(page, 'Review the payment PR')).toContainText('New reply')
  await expect(row(page, 'Audit every package for unused exports')).toContainText('working')
  await expect(row(page, 'Audit every package for unused exports').getByRole('img', { name: '1 working sub-agent' })).toBeVisible()
  // The long name is cut with an ellipsis, not wrapped over the meta line.
  const long = row(page, 'Investigate why the nightly export job')
  await expect(long).toBeVisible()
  const title = long.locator('.title, .name').first()
  if (await title.count()) expect(await title.evaluate((node) => node.scrollWidth > node.clientWidth || node.textContent!.includes('…'))).toBe(true)
  // Archived opens on a click and shows the three closed chats.
  await group(page, 'Archived').click()
  for (const name of ['Fix the login bug', 'Plan the release notes', 'Fix the broken links on the docs site']) await expect(row(page, name)).toBeVisible()
})

test('flow 1: All, Local and Cloud filter the list; search finds rows across conversations', async ({ page }) => {
  await openPanel(page)
  await page.getByRole('button', { name: 'Cloud', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Cloud', exact: true })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('listitem').and(page.locator('#list .row'))).toHaveCount(0)
  await page.getByRole('button', { name: 'Local', exact: true }).click()
  await expect(group(page, 'Needs you')).toHaveText(/Needs you\s*4/)
  await page.getByRole('button', { name: 'All', exact: true }).click()

  const search = page.getByLabel('Search every conversation')
  await search.fill('payment')
  await expect(page.getByRole('listitem').and(page.locator('#list .row'))).toHaveCount(1)
  await expect(row(page, 'Review the payment PR')).toBeVisible()
  await expect(page.locator('#summary')).toHaveText('1 conversation matches')
  // A word only in a prompt (the old docs chat is archived).
  await search.fill('broken links')
  await expect(row(page, 'Fix the broken links on the docs site')).toBeVisible()
  // A folder name.
  await search.fill('docs-site')
  await expect(row(page, 'Update the install docs')).toBeVisible()
  await expect(row(page, 'Refactor the search index')).toBeVisible()
  await search.fill('zzzz-no-such-chat')
  await expect(page.getByRole('listitem').and(page.locator('#list .row'))).toHaveCount(0)
  await search.fill('')
  await expect(group(page, 'Needs you')).toBeVisible()
})

test('flow 2: opening a live chat whose terminal cannot be found says so and offers the command', async ({ page }) => {
  await openPanel(page)
  await row(page, 'Update the install docs').locator('.meta').click({ position: { x: 4, y: 4 } })
  await expect(page.getByText(/the terminal that runs it could not be found/)).toBeVisible({ timeout: 70_000 })
})

test('flow 2: rename writes a custom-title line into the Claude transcript', async ({ page }) => {
  await openPanel(page)
  const menu = await rowMenu(page, 'Update the install docs')
  await menu.getByRole('menuitem', { name: 'Rename…' }).click()
  const field = page.getByRole('textbox', { name: /name|Rename/i }).last()
  await field.fill('Update the install docs for Homebrew')
  await field.press('Enter')
  await expect(row(page, 'Update the install docs for Homebrew')).toBeVisible()
  const file = fs.readdirSync(path.join(HOME, '.claude', 'projects'), { recursive: true }).map(String).find((name) => name.endsWith(`${seed.ids.secondProject}.jsonl`))!
  const lines = readText(path.join(HOME, '.claude', 'projects', file)).trim().split('\n').map((line) => JSON.parse(line))
  expect(lines.at(-1)).toMatchObject({ type: 'custom-title', customTitle: 'Update the install docs for Homebrew' })
  await page.reload()
  await expect(row(page, 'Update the install docs for Homebrew')).toBeVisible()
})

test('flow 2: mark as read takes the unread reply out of Needs you and writes seenAt', async ({ page }) => {
  await openPanel(page)
  expect(mark('claude', seed.ids.unread).seenAt).toBeUndefined()
  const menu = await rowMenu(page, 'Review the payment PR')
  await menu.getByRole('menuitem', { name: 'Mark as read' }).click()
  await expect(group(page, 'Needs you')).toHaveText(/Needs you\s*3/)
  await expect.poll(() => mark('claude', seed.ids.unread).seenAt).toBeTruthy()
  await page.reload()
  await expect(group(page, 'Needs you')).toHaveText(/Needs you\s*3/)
})

test('flow 2: mark all as read empties Needs you and marks each row seen', async ({ page }) => {
  await openPanel(page)
  await page.getByRole('button', { name: 'Mark all as read' }).click()
  await expect(group(page, 'Needs you')).toHaveCount(0)
  for (const [tool, id] of [['claude', seed.ids.permission], ['claude', seed.ids.question], ['codex', seed.codexIds.waiting]]) {
    await expect.poll(() => mark(tool, id).seenAt, { message: `${tool}:${id}` }).toBeTruthy()
  }
  await page.reload()
  await expect(group(page, 'Needs you')).toHaveCount(0)
})

test('flow 2: mark all complete moves Active rows to Archived and writes completedAt', async ({ page }) => {
  await openPanel(page)
  const before = await group(page, 'Archived').textContent()
  await page.getByRole('button', { name: 'Mark all complete' }).click()
  await expect(group(page, 'Active')).toHaveCount(0)
  for (const id of [seed.ids.secondProject, seed.ids.longName]) await expect.poll(() => mark('claude', id).completedAt).toBeTruthy()
  await expect(group(page, 'Archived')).not.toHaveText(before!)
})

test('flow 2: undo complete from Archived puts the row back', async ({ page }) => {
  await openPanel(page)
  await group(page, 'Archived').click()
  const menu = await rowMenu(page, 'Update the install docs for Homebrew')
  await menu.getByRole('menuitem', { name: 'Undo complete' }).click()
  await expect.poll(() => mark('claude', seed.ids.secondProject).completedAt ?? '').toBe('')
  await expect(group(page, 'Active')).toHaveText(/Active\s*1/)
})

test('flow 2: a new reply written to disk brings a row back to Needs you without a reload', async ({ page }) => {
  await openPanel(page)
  const file = fs.readdirSync(path.join(HOME, '.claude', 'projects'), { recursive: true }).map(String).find((name) => name.endsWith(`${seed.ids.unread}.jsonl`))!
  const at = new Date().toISOString()
  fs.appendFileSync(path.join(HOME, '.claude', 'projects', file), JSON.stringify({ type: 'assistant', sessionId: seed.ids.unread, timestamp: at, uuid: `a-late-${Date.now()}`, message: { role: 'assistant', model: 'claude-sonnet-4-5', stop_reason: 'end_turn', content: [{ type: 'text', text: 'Pushed the retry fix.' }] } }) + '\n')
  await expect(row(page, 'Review the payment PR')).toContainText('Pushed the retry fix.', { timeout: 20_000 })
  await expect(group(page, 'Needs you')).toHaveText(/Needs you\s*1/)
  fs.appendFileSync(path.join(STATE, 'notes.txt'), `flow2 live update ok at ${at}\n`)
})

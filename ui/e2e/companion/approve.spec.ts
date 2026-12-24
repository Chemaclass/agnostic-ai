import { expect, test, type Page } from '@playwright/test'

// Approve and Deny on a request the approvals hook holds for the companion (issue #3906),
// against the preview's companion-approve fixture.

const NOW = new Date('2026-11-07T15:30:00Z')

async function openPanel(page: Page) {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'companion-approve' } })
  expect(reset.ok()).toBe(true)
  await page.clock.setFixedTime(NOW)
  await page.goto('/panel.html')
  await expect(page.locator('#list .row').first()).toBeVisible()
}

const row = (page: Page, title: string) => page.getByRole('listitem').and(page.locator('#list .row')).filter({ hasText: title })
const calls = async (page: Page) => (await (await page.request.get('/dev/calls')).json()) as { path: string; body?: Record<string, unknown> }[]

test('a screen reader finds Approve and Deny as buttons inside the row, and the row name is its title alone', async ({ page }) => {
  await openPanel(page)
  const held = page.locator('#list').getByRole('listitem', { name: 'Clean the build folder', exact: true })
  // The tree, not the DOM: inside an option, ARIA would drop the two buttons to plain text.
  await expect(held).toMatchAriaSnapshot(`
    - listitem "Clean the build folder":
      - button "Approve"
      - button "Deny"
  `)
  await expect(held).toHaveAccessibleName('Clean the build folder')
  await expect(page.locator('#list [role="option"]')).toHaveCount(0)
})

test('a screen reader reads the held request with each button, also when Tab skips the text above it', async ({ page }) => {
  await openPanel(page)
  const command = 'In /Users/you/Code/shop Run rm -rf dist && npm run build -- --mode production Options Time limit 600 s'
  const held = row(page, 'Clean the build folder')
  for (const name of ['Approve', 'Deny']) {
    const button = held.getByRole('button', { name, exact: true })
    await expect(button).toHaveAccessibleName(name)
    await expect(button).toHaveAccessibleDescription(command)
  }

  const edit = row(page, 'Webhooks v2 dashboard').getByRole('button', { name: 'Approve', exact: true })
  await expect(edit).toHaveAccessibleDescription(
    'In /Users/you/Code/kombo Edit /Users/you/Code/kombo/src/dashboard.tsx Replace const retries = 3 With const retries = 5',
  )
})

test('a screen reader hears a sentence for the list from an unseen line, again when it is the same, and nothing meant for the circle', async ({ page }) => {
  await page.clock.install()
  await openPanel(page)
  const say = (sentence: string, where: string) => page.request.post('/dev/say', { data: { sentence, page: where } })
  const region = page.locator('#spoken')
  const lines = region.getByRole('alert')

  await say('For the circle', 'circle')
  await say('Clean the build folder waits for you', 'list')
  await expect(lines).toHaveText(['Clean the build folder waits for you'])
  await say('Clean the build folder waits for you', 'list')
  await expect(lines).toHaveCount(2)
  const box = (await region.boundingBox())!
  expect(box.width * box.height).toBeLessThanOrEqual(1)
  await page.clock.fastForward(10_000)
  await expect(lines).toHaveCount(0)
})

test('focus on Approve keeps its row a Tab stop under the pointer, and the arrow keys take focus to the next row', async ({ page }) => {
  await openPanel(page)
  const held = row(page, 'Clean the build folder')
  const approve = held.getByRole('button', { name: 'Approve' })
  await approve.focus()
  await expect(held).toHaveAttribute('aria-current', 'true')
  const other = page.locator('#list .row').filter({ hasNotText: 'Clean the build folder' }).last()
  await other.hover()
  await expect(held).toHaveAttribute('aria-current', 'true')
  await page.keyboard.press('Tab')
  await expect(held.getByRole('button', { name: 'Deny' })).toBeFocused()
  await page.keyboard.press('ArrowDown')
  const next = page.locator('#list .row[aria-current="true"]')
  await expect(next).not.toHaveText(/Clean the build folder/)
  await expect(next).toBeFocused()
  await expect(held.getByRole('button', { name: 'Approve' })).toHaveAttribute('tabindex', '-1')
})

test('a held request shows its folder, the whole command and its time limit before Approve and Deny', async ({ page }) => {
  await openPanel(page)
  const held = row(page, 'Clean the build folder')
  await expect(held.locator('.held-text')).toHaveText(['/Users/you/Code/shop', 'rm -rf dist && npm run build -- --mode production', 'Time limit 600 s'])
  await expect(held.locator('.held-label')).toHaveText(['In', 'Run', 'Options'])
  await expect(held.getByRole('button', { name: 'Approve' })).toBeEnabled()
  await expect(held.getByRole('button', { name: 'Deny' })).toBeEnabled()

  const edit = row(page, 'Webhooks v2 dashboard')
  await expect(edit.locator('.held-label')).toHaveText(['In', 'Edit', 'Replace', 'With'])
  await expect(edit.locator('.held-text')).toHaveText(['/Users/you/Code/kombo', '/Users/you/Code/kombo/src/dashboard.tsx', 'const retries = 3', 'const retries = 5'])
  await expect(edit.locator('.held-more')).toHaveText('+1 more')
})

test('Approve sends the id and digest the row showed, opens nothing, and the request leaves the row', async ({ page }) => {
  await openPanel(page)
  const held = row(page, 'Clean the build folder')
  await held.getByRole('button', { name: 'Approve' }).click()
  await expect(held.locator('.held-request')).toHaveCount(0)
  const sent = (await calls(page)).filter((call) => call.path === '/api/approvals/decide')
  expect(sent.map((call) => call.body)).toEqual([{ id: 'a1b2', digest: 'digest-a1b2', decision: 'approve' }])
  expect((await calls(page)).map((call) => call.path)).not.toContain('/api/open')
})

test('Approve keeps keyboard focus through a list refresh and answers the same request', async ({ page }) => {
  await openPanel(page)
  const approve = row(page, 'Clean the build folder').getByRole('button', { name: 'Approve' })
  await approve.focus()
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(row(page, 'Answer the review comments')).toBeVisible()
  await expect(approve).toBeFocused()
  await page.keyboard.press('Enter')
  await expect.poll(async () => (await calls(page)).filter((call) => call.path === '/api/approvals/decide').map((call) => call.body))
    .toEqual([{ id: 'a1b2', digest: 'digest-a1b2', decision: 'approve' }])
  expect((await calls(page)).map((call) => call.path)).not.toContain('/api/open')
})

test('Deny on the first of two requests shows the next one, whose buttons come on after a moment', async ({ page }) => {
  await openPanel(page)
  const edit = row(page, 'Webhooks v2 dashboard')
  await edit.getByRole('button', { name: 'Deny' }).click()
  await expect(edit.locator('.held-text')).toHaveText(['/Users/you/Code/kombo', 'npm test'])
  await expect(edit.locator('.held-more')).toHaveCount(0)
  // A double click must not answer the request that just took the first one's place.
  await expect(edit.getByRole('button', { name: 'Approve' })).toBeDisabled()
  await page.clock.runFor(1000)
  await expect(edit.getByRole('button', { name: 'Approve' })).toBeEnabled()
})

test('a request that changed before the click says so', async ({ page }) => {
  await openPanel(page)
  await page.route('**/api/approvals/decide', (route) => route.fulfill({ status: 409, json: { error: 'This request changed. Check it again.' } }))
  await row(page, 'Clean the build folder').getByRole('button', { name: 'Approve' }).click()
  await expect(page.getByText('This request changed. Check it again.')).toBeVisible()
})

test('no key answers a held request', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await page.keyboard.press('y')
  expect((await calls(page)).map((call) => call.path)).not.toContain('/api/approvals/decide')
})

test('a held Codex patch offers Answer in terminal, which lets the hook go', async ({ page }) => {
  await openPanel(page)
  const codex = row(page, 'Rename the config keys')
  await expect(codex.locator('.held-label')).toHaveText(['In', 'Patch'])
  await expect(codex.locator('.held-text').first()).toHaveText('/Users/you/Code/kombo')
  await expect(codex.locator('.held-text').nth(1)).toContainText('+MaxRetries int')
  await expect(row(page, 'Clean the build folder').getByRole('button', { name: 'Answer in terminal' })).toHaveCount(0)
  await codex.getByRole('button', { name: 'Answer in terminal' }).click()
  await expect(codex.locator('.held-request')).toHaveCount(0)
  const sent = (await calls(page)).filter((call) => call.path === '/api/approvals/decide')
  expect(sent.map((call) => call.body)).toEqual([{ id: 'a7b8', digest: 'digest-a7b8', decision: 'release' }])
})

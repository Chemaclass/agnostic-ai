import { expect, test, type Locator, type Page } from '@playwright/test'
import type { ConversationsView } from '../../src/contract'

// The real companion pages, served by companion/dev/preview.mjs with fixture data.
// Every test starts from a fixture; the preview holds one state, so tests run one at a time.

// The time playwright.companion.config.ts gives the preview.
const NOW = new Date('2026-11-07T15:30:00Z')

async function openPanel(page: Page, fixture = 'mixed') {
  const reset = await page.request.post('/dev/fixture', { data: { name: fixture } })
  expect(reset.ok()).toBe(true)
  await page.clock.setFixedTime(NOW)
  await page.goto('/panel.html')
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
  // The search takes focus before the first list arrives; keys pressed earlier have no rows to move through.
  await expect(page.locator('#list .row, #list > .empty').first()).toBeVisible()
}

// The rows are list items; a row also holds lists of its own, so the class keeps those items out.
const rows = (page: Page) => page.getByRole('listitem').and(page.locator('#list .row'))
const row = (page: Page, title: string) => rows(page).filter({ hasText: title })
// A click on the name renames, so a click that opens a row lands on its meta line.
const clickRow = (target: ReturnType<typeof row>) => target.locator('.meta').click({ position: { x: 4, y: 4 } })
const selected = (page: Page) => page.locator('.row[aria-current="true"]')
/** The --alert token, as a computed style spells it. */
const ALERT_RED = /rgb\(255, 98, 80\)/

test('the packaged panel opens once while conversations are still loading', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'empty' } })
  let finish!: () => void
  const loading = new Promise<void>((resolve) => { finish = resolve })
  await page.route('**/api/inbox', async (route) => {
    await loading
    await route.fulfill({ json: { view: { conversations: [], needsYou: 0 }, configRoot: '/Users/test/global settings' } })
  })
  await page.goto('/panel.html?packaged')
  await expect.poll(() => calledPaths(page)).toContain('/api/panel/show')
  await expect(page.getByText('Loading conversations…')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Open the dashboard' })).toBeVisible()
  finish()
  await expect(page.getByText('No conversations yet')).toBeVisible()
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await expect(page.getByText('Configuration folder: /Users/test/global settings')).toBeVisible()
  await page.reload()
  await expect(page.getByText('No conversations yet')).toBeVisible()
  expect((await calledPaths(page)).filter((path) => path === '/api/panel/show')).toHaveLength(1)
})

test('a list opened before its page has loaded still puts the cursor in the search', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'mixed' } })
  // Wails hands over the events that came during the load once its runtime starts, and not again.
  await page.route('**/wails/runtime.js', (route) => route.fulfill({ contentType: 'text/javascript', body: `
    const handlers = new Map()
    export const Events = { On: (name, handler) => { handlers.set(name, handler) } }
    export const System = { IsMac: () => true, invoke: () => Promise.resolve() }
    setTimeout(() => handlers.get('panel-shown')?.({ name: 'panel-shown', data: 'bottom-right' }))
  ` }))
  await page.route('**/panel.js', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 500))
    await route.continue()
  })
  await page.goto('/panel.html')
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
})

test('working session CPU leaves helper rows and the search or claims footer alone', async ({ page }) => {
  await openPanel(page, 'cpu-usage')
  const working = row(page, 'Refactor the search index')
  const usage = (title: string) => row(page, title).locator('.meta-cpu')
  await expect(usage('Refactor the search index')).toHaveText(' · CPU 18%')
  await expect(usage('Build the desktop bundle')).toHaveText(' · CPU 28%')
  await expect(usage('Build the desktop bundle')).toHaveAttribute('title', '2.8 of 10 cores. Agent 0.2, commands it started 2.6.')
  await expect(usage('Run the full test suite')).toHaveText(' · CPU 16%')
  await expect(page.locator('.meta-cpu')).toHaveCount(3)
  await working.getByRole('button', { name: '▸ 1 subagent' }).click()
  const helper = page.locator('.helper-row').filter({ hasText: 'Find tokenizer call sites' })
  await expect(helper).toBeVisible()
  await expect(helper.locator('.meta-cpu')).toHaveCount(0)
  const summary = page.locator('#summary')
  await expect(summary).toHaveText('agents CPU 62%')
  await expect(summary).toHaveAttribute('title', 'All working sessions use 6.2 of 10 cores. Other programs are not counted.')
  expect(await summary.evaluate(node => node.scrollWidth > node.clientWidth)).toBe(false)
  await expect(page.locator('#companion-version-text')).toHaveText('v0.101.0')
  await page.getByLabel('Search every conversation').fill('Refactor')
  await expect(summary).toHaveText('1 match')
  await expect(summary).toHaveAttribute('title', '')
  await expect(page.locator('#companion-version-text')).toHaveText('v0.101.0')

  await openPanel(page, 'cpu-usage-claims')
  await expect(working.locator('.meta-cpu')).toHaveText(' · CPU 18%')
  await expect(page.locator('#mailbox-open-claims')).toBeVisible()
  await expect(page.locator('#summary')).toBeEmpty()
  await page.getByLabel('Search every conversation').fill('Refactor')
  await expect(page.locator('#summary')).toHaveText('1 match')
  await expect(page.locator('#companion-version-text')).toHaveText('v0.101.0')
})

test('a new reading updates the session CPU and the footer together', async ({ page }) => {
  await openPanel(page, 'cpu-usage')
  const usage = row(page, 'Build the desktop bundle').locator('.meta-cpu')
  const summary = page.locator('#summary')
  await expect(usage).toHaveText(' · CPU 28%')
  await expect(summary).toHaveText('agents CPU 62%')

  const reading = { cpuPercent: 90, cpuAgentPercent: 10, cpuTotalPercent: 240, cpuCores: 10 }
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    const view: ConversationsView = body.view
    view.cpuTotalPercent = reading.cpuTotalPercent
    view.cpuCores = reading.cpuCores
    for (const chat of view.conversations) {
      if (chat.id === 'cpu-build') Object.assign(chat, { cpuPercent: reading.cpuPercent, cpuAgentPercent: reading.cpuAgentPercent })
    }
    await route.fulfill({ response, json: body })
  })
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(usage).toHaveText(' · CPU 9%')
  await expect(usage).toHaveAttribute('title', '0.9 of 10 cores. Agent 0.1, commands it started 0.8.')
  await expect(summary).toHaveText('agents CPU 24%')
  await expect(summary).toHaveAttribute('title', 'All working sessions use 2.4 of 10 cores. Other programs are not counted.')

  // Only the core count changes: the rows still follow the footer.
  reading.cpuCores = 20
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(summary).toHaveText('agents CPU 12%')
  await expect(usage).toHaveText(' · CPU 5%')

  // The widest figure still fits beside the version.
  Object.assign(reading, { cpuPercent: 1000, cpuTotalPercent: 1000, cpuCores: 10 })
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(summary).toHaveText('agents CPU 100%')
  await expect(usage).toHaveText(' · CPU 100%')
  expect(await summary.evaluate(node => node.scrollWidth > node.clientWidth)).toBe(false)
  await expect(page.locator('#companion-version-text')).toBeVisible()
})

test('Claude Code and Codex rows show the tokens they used today, other rows and search results show none', async ({ page }) => {
  await openPanel(page, 'tokens-today')
  const tokens = (title: string) => row(page, title).locator('.meta-tokens')
  const parts = 'Tokens since midnight: 5,000 new input, 11,200,000 read from cache, 1,100,000 written to cache, 95,000 output.'
  await expect(tokens('Refactor the search index')).toHaveText(' · 12.4M tokens' + '. ' + parts)
  await expect(tokens('Refactor the search index')).toHaveAttribute('title', parts)
  // A screen reader reads the spoken parts inside the row; the row's own name is its title.
  expect(await row(page, 'Refactor the search index').ariaSnapshot()).toMatch(new RegExp('12\\.4M tokens \\. ' + parts.replace(/[.]/g, '\\.')))
  await expect(tokens('Draft the release notes')).toHaveAttribute('title', /^Tokens since midnight: 42,000 new input/)
  await expect(tokens('Plan the sync dry run')).toBeVisible()
  await expect(page.locator('.meta-tokens')).toHaveCount(3)
  for (const title of ['Fix the login redirect', 'Write the onboarding guide']) {
    await expect(tokens(title)).toHaveCount(0)
    const meta = row(page, title).locator('.meta')
    expect(await meta.evaluate(node => node.getBoundingClientRect().height)).toBeLessThan(20)
  }
  for (const meta of await page.locator('.row .meta').all()) {
    expect(await meta.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(true)
  }

  await page.getByLabel('Search every conversation').fill('Refactor')
  await expect(page.locator('#summary')).toHaveText('1 match')
  await expect(row(page, 'Refactor the search index')).toBeVisible()
  await expect(page.locator('.meta-tokens')).toHaveCount(0)
  await expect(page.locator('#tokens-total')).toBeHidden()
})

test('the total tokens of today stay on their own line beside the CPU total and the File claims button', async ({ page }) => {
  const parts = 'All Claude Code and Codex sessions since midnight: 47,900 new input, 13,810,000 read from cache, 1,145,000 written to cache, 117,600 output. 91% from cache. Other tools record no tokens.'
  const total = page.locator('#tokens-total')
  const fitsAboveTheFoot = () => total.evaluate(node => {
    const foot = document.querySelector('.foot')!.getBoundingClientRect()
    const box = node.getBoundingClientRect()
    return node.scrollWidth <= node.clientWidth && box.bottom <= foot.top + 0.5 && box.height < 24
  })

  await openPanel(page, 'tokens-today')
  await expect(total).toBeVisible()
  await expect(total).toHaveText('15.1M tokens today · 91% from cache · 118K output. ' + parts)
  await expect(total).toHaveAttribute('title', parts)
  await expect(page.locator('#summary')).toBeEmpty()
  expect(await fitsAboveTheFoot()).toBe(true)

  await openPanel(page, 'tokens-today-claims')
  await expect(page.locator('#mailbox-open-claims')).toBeVisible()
  await expect(page.locator('#summary')).toBeEmpty()
  await expect(total).toBeVisible()
  await expect(total).toHaveText('15.1M tokens today · 91% from cache · 118K output. ' + parts)
  expect(await fitsAboveTheFoot()).toBe(true)

  // A working row with a model, effort, working time, CPU, tokens and a claim. Which parts fit depends on the
  // fonts, so the checks hold for any outcome; the second half sets the room so the figure must drop, or must fit.
  const busy = row(page, 'Refactor the search index')
  await expect(busy.locator('.meta-cpu')).toHaveText(' · CPU 18%')
  await expect(busy.locator('.meta-time')).toHaveText(' · working 1m')
  await expect(busy.locator('.meta-tokens')).toHaveAttribute('title', /^Tokens since midnight: 5,000 new input/)
  expect(await busy.ariaSnapshot()).toMatch(/12\.4M tokens \. Tokens since midnight: 5,000 new input/)
  const chip = busy.locator('.claim-chip')
  const tokenParts = /^Tokens since midnight: 5,000 new input, 11,200,000 read from cache, 1,100,000 written to cache, 95,000 output\.$/
  const readableOrDropped = async () => {
    await expect(chip).toBeVisible()
    const meta = await busy.locator('.meta').evaluate(node => {
      const box = (part: Element | null) => part ? part.getBoundingClientRect().toJSON() as DOMRect : undefined
      const visible = [...node.children].filter(part => !part.classList.contains('is-dropped') && part.getBoundingClientRect().width > 0)
      const whole = (selector: string) => {
        const part = node.querySelector(selector) as HTMLElement
        return part.classList.contains('is-dropped') ? 'dropped' : part.clientWidth >= part.scrollWidth - 1 ? 'whole' : 'cut'
      }
      return {
        meta: box(node)!, chip: box(node.querySelector('.claim-chip'))!, height: node.getBoundingClientRect().height,
        visible: visible.map(part => ({ width: part.getBoundingClientRect().width, text: part.classList.contains('meta-tokens') ? part.firstChild!.textContent! : part.textContent!, kind: part.className })),
        tokens: whole('.meta-tokens'), effort: whole('.meta-effort'), title: node.getAttribute('title'),
      }
    })
    expect(meta.chip.left).toBeGreaterThanOrEqual(meta.meta.left - 0.5)
    expect(meta.chip.right).toBeLessThanOrEqual(meta.meta.right + 0.5)
    expect(meta.height).toBeLessThan(20)
    for (const part of meta.visible) expect(part.width, part.text).toBeGreaterThanOrEqual(16)
    expect(meta.visible.map(part => part.text).join('')).not.toMatch(/·\s*·/)
    expect(meta.visible.map(part => part.kind)).toEqual(expect.arrayContaining(['meta-tool', 'meta-time', 'meta-cpu']))
    expect(meta.tokens).not.toBe('cut')
    expect(meta.effort).not.toBe('cut')
    if (meta.tokens === 'dropped') expect(meta.title).toMatch(tokenParts)
    else expect(meta.title).toBeNull()
    return meta.tokens
  }
  await readableOrDropped()
  await expect(row(page, 'Draft the release notes').locator('.meta')).not.toHaveAttribute('title')
  for (const meta of await page.locator('.row .meta').all()) {
    expect(await meta.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(true)
  }

  // The room the parts that never give way take, measured in this browser's fonts.
  const { fixed, figure } = await busy.locator('.meta').evaluate(node => {
    const width = (selector: string) => (node.querySelector(selector) as HTMLElement).getBoundingClientRect().width
    const chipBox = node.querySelector('.claim-chip')!
    return {
      fixed: width('.meta-tool') + width('.meta-time') + width('.meta-cpu') + chipBox.getBoundingClientRect().width + parseFloat(getComputedStyle(chipBox).marginLeft),
      figure: (node.querySelector('.meta-tokens') as HTMLElement).scrollWidth,
    }
  })
  const roomFor = async (width: number) => {
    await busy.locator('.meta').evaluate((node, px) => { (node as HTMLElement).style.width = `${px}px` }, width)
    await page.evaluate(() => window.dispatchEvent(new Event('resize')))
  }
  await roomFor(fixed + figure / 2)
  expect(await readableOrDropped()).toBe('dropped')
  await roomFor(fixed + figure + 2)
  expect(await readableOrDropped()).toBe('whole')
  await roomFor(fixed + figure / 2)
  expect(await readableOrDropped()).toBe('dropped')
  await chip.click()
  await expect(page.locator('#mailbox-claims')).toBeVisible()

  // The widest figure the count gives still fits on one line.
  await total.evaluate(node => { node.firstChild!.textContent = '1,234.5M tokens today' })
  expect(await fitsAboveTheFoot()).toBe(true)

  await openPanel(page, 'mixed')
  await expect(page.locator('.row').first()).toBeVisible()
  await expect(total).toBeHidden()
  await expect(page.locator('.meta-tokens')).toHaveCount(0)
})

test('daily token details drop in order and return without changing the footer height', async ({ page }) => {
  await openPanel(page, 'tokens-today-claims')
  const total = page.locator('#tokens-total')
  const cache = total.locator('.token-detail').first()
  const output = total.locator('.token-detail').last()
  const height = await total.evaluate(node => node.clientHeight)
  await expect(output).toBeVisible()
  expect((await total.ariaSnapshot()).match(/91% from cache/g)).toHaveLength(1)
  const widths = await total.evaluate(node => {
    const range = document.createRange()
    range.selectNode(node.firstChild!)
    const base = range.getBoundingClientRect().width + 2 * parseFloat(getComputedStyle(node).paddingLeft)
    const [cache, output] = Array.from(node.querySelectorAll('.token-detail'), span => span.getBoundingClientRect().width)
    return [base + cache + output / 2, base + cache / 2, node.clientWidth]
  })
  for (const [width, count] of [[widths[0], 1], [widths[1], 0], [widths[2], 2]]) {
    await total.evaluate((node, px) => { node.style.width = px + 'px' }, width)
    await expect(total.locator('.token-detail:visible')).toHaveCount(count)
    if (count === 1) await expect(cache).toBeVisible()
    expect(await total.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
    expect(await total.evaluate(node => node.clientHeight)).toBe(height)
    await expect(page.locator('#mailbox-open-claims')).toBeVisible()
    await expect(page.locator('#prompt-select')).toBeVisible()
  }
})

test('daily token details follow the breakdown at the same total and clear at midnight', async ({ page }) => {
  let counts = { input: 18_000_000, cacheRead: 1_078_000_000, cacheWrite: 2_000_000, output: 2_000_000 }
  await page.route('**/api/inbox', async route => {
    const response = await route.fetch()
    const body = await response.json()
    body.view.tokensTodayTotal = counts
    if (!counts.input) body.view.tokensSince = '2026-11-08T00:00:00Z'
    await route.fulfill({ response, json: body })
  })
  await openPanel(page, 'tokens-today')
  const total = page.locator('#tokens-total')
  await expect(total).toContainText('1.1B tokens today · 98% from cache · 2M output')
  await expect(total.locator('.token-detail').last()).toBeVisible()
  counts = { ...counts, cacheRead: 1_067_000_000, output: 13_000_000 }
  await page.request.post('/dev/arrive')
  await expect(total).toContainText('1.1B tokens today · 97% from cache · 13M output')
  await expect(total).toHaveAttribute('title', /13,000,000 output/)
  counts = { input: 0, cacheRead: 0, cacheWrite: 0, output: 0 }
  await page.request.post('/dev/arrive')
  await expect(total).toBeHidden()
  await expect(total).toBeEmpty()
  await expect(total).not.toHaveAttribute('title')
})

test('a new reading updates the tokens of a row and the total', async ({ page }) => {
  await openPanel(page, 'tokens-today')
  const tokens = row(page, 'Plan the sync dry run').locator('.meta-tokens')
  const total = page.locator('#tokens-total')
  await expect(tokens).toContainText(' · 360K tokens')
  await expect(total).toContainText('15.1M tokens today')

  const reading = { tokensToday: { input: 900, cacheRead: 2_310_000, cacheWrite: 45_000, output: 4_100 }, extra: 2_000_000 }
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    const view: ConversationsView = body.view
    for (const chat of view.conversations) {
      if (chat.id === 'active-2') chat.tokensToday = reading.tokensToday
    }
    if (view.tokensTodayTotal) view.tokensTodayTotal = { ...view.tokensTodayTotal, cacheRead: view.tokensTodayTotal.cacheRead + reading.extra }
    await route.fulfill({ response, json: body })
  })
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(tokens).toContainText(' · 2.4M tokens')
  await expect(tokens).toHaveAttribute('title', 'Tokens since midnight: 900 new input, 2,310,000 read from cache, 45,000 written to cache, 4,100 output.')
  await expect(total).toContainText('17.1M tokens today')
  await expect(total).toHaveAttribute('title', /15,810,000 read from cache/)

  // Each time the rows are drawn they get new click handlers, so the same handler says they were not drawn again.
  const first = page.locator('.row').first()
  const press = await first.evaluateHandle((node) => node.onclick)

  // Only the total changes: the line follows and the rows stay as drawn.
  reading.extra = 5_000_000
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(total).toContainText('20.1M tokens today')
  await expect(total).toHaveAttribute('title', /18,810,000 read from cache/)
  await expect(tokens).toContainText(' · 2.4M tokens')
  expect(await first.evaluate((node, earlier) => node.onclick === earlier, press)).toBe(true)

  // The same reading again draws nothing new. The answer after it changes the total, which says that both were handled.
  const read = page.waitForResponse('**/api/inbox')
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await (await read).finished()
  reading.extra = 6_000_000
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(total).toContainText('21.1M tokens today')
  await expect(tokens).toContainText(' · 2.4M tokens')
  expect(await first.evaluate((node, earlier) => node.onclick === earlier, press)).toBe(true)
})

test('the footer marks a build that is no release, without narrowing the summary', async ({ page }) => {
  const update = { state: 'unavailable', current: '0.106.0' }
  await page.route('**/api/update', (route) => route.fulfill({ json: update }))
  await openPanel(page, 'cpu-usage')
  const summary = page.locator('#summary')
  await expect(summary).toHaveText('agents CPU 62%')
  await expect(page.locator('#companion-version-mark')).toBeHidden()
  const room = await summary.evaluate(node => node.clientWidth)

  Object.assign(update, { devBuild: 'dev-4804ee2' })
  await openPanel(page, 'cpu-usage')
  await expect(page.locator('#companion-version-text')).toHaveText('v0.106.0')
  await expect(page.locator('#companion-version-mark')).toHaveText('dev')
  await expect(page.locator('#companion-version')).toHaveAttribute('title', 'Development build dev-4804ee2, not a published release')
  await expect(summary).toHaveText('agents CPU 62%')
  expect(await summary.evaluate(node => node.clientWidth)).toBe(room)
})

test('the footer names the installed Companion version before a check and after reopening', async ({ page }) => {
  let current = '0.101.0'
  await page.route('**/api/update', (route) => route.fulfill({ json: { state: 'idle', current } }))
  await openPanel(page)
  const footer = page.locator('.foot')
  const version = footer.locator('#companion-version-text')
  await expect(version).toBeVisible()
  await expect(version).toHaveText('v0.101.0')
  expect(await footer.ariaSnapshot()).toContain('agnostic-ai Companion version 0.101.0')
  await expect(footer.locator('#companion-version')).toHaveJSProperty('tabIndex', -1)

  current = '0.102.0'
  await page.reload()
  await expect(version).toHaveText('v0.102.0')

  await page.unroute('**/api/update')
  await openPanel(page, 'version-dev')
  await expect(version).toHaveText('dev')
  expect(await footer.ariaSnapshot()).toContain('agnostic-ai Companion development build')
})

test('the 432px footer leaves only its search summary to shorten', async ({ page }) => {
  await openPanel(page, 'mailbox-claims')
  const footer = page.locator('.foot')
  await expect(footer.locator('#companion-version-text')).toHaveText('v0.101.0')
  const fixed = ['#places', '#companion-version', '#mailbox-open-claims', '#menu-button'].map(id => footer.locator(id))
  for (const item of fixed) await expect(item).toBeVisible()
  const widths = await Promise.all(fixed.map(async item => (await item.boundingBox())!.width))
  const summary = footer.locator('#summary')
  await expect(summary).toBeEmpty()

  await page.getByLabel('Search every conversation').fill('Review')
  await expect(summary).toHaveText('1 match')
  await expect(summary).toHaveCSS('text-overflow', 'ellipsis')
  expect(await summary.evaluate(node => node.scrollWidth > node.clientWidth)).toBe(true)
  const bounds = (await footer.boundingBox())!
  for (const [i, item] of fixed.entries()) {
    const box = (await item.boundingBox())!
    expect(box.width).toBe(widths[i])
    expect(box.x).toBeGreaterThanOrEqual(bounds.x)
    expect(box.x + box.width).toBeLessThanOrEqual(bounds.x + bounds.width)
  }
})

test('a long folder or subagent name shortens and leaves the age whole', async ({ page }) => {
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    const chat = (body.view as ConversationsView).conversations.find(({ id }) => id === 'long-1')!
    chat.configDir = '~/.claude-personal'
    chat.helpers = [{ tool: 'claude', id: 'long-kind', title: 'Read the logs', kind: 'the-subagent-that-reads-every-log-of-the-nightly-integration-run', state: 'working', updatedAt: chat.updatedAt }]
    await route.fulfill({ response, json: body })
  })
  await openPanel(page, 'long-names')
  await page.getByRole('button', { name: '▸ 1 subagent' }).click()
  const times = await page.locator('.row .meta, .helper-row .meta').evaluateAll((metas) => metas.map((meta) => {
    const time = meta.querySelector('.meta-time')
    const text = meta.querySelector('.meta-text')
    return {
      parts: [...meta.children].map((part) => part.className),
      age: time?.textContent,
      inside: time ? time.getBoundingClientRect().right <= meta.getBoundingClientRect().right + 0.5 : false,
      shortened: text ? text.scrollWidth > text.clientWidth : false,
    }
  }))
  expect(times).toEqual([
    { parts: ['meta-text', 'meta-config-dir', 'meta-time'], age: ' · 5m', inside: true, shortened: true },
    { parts: ['meta-text', 'meta-time'], age: ' · 5m', inside: true, shortened: true },
    { parts: ['meta-text', 'meta-time'], age: ' · 5m', inside: true, shortened: false },
    { parts: ['meta-text', 'meta-time'], age: ' · 1h', inside: true, shortened: false },
  ])
})

test('search, select and open names the chosen conversation', async ({ page }) => {
  await openPanel(page)
  await page.getByLabel('Search every conversation').fill('login')
  await expect(rows(page)).toHaveCount(1)
  await expect(row(page, 'Fix the login redirect')).toContainText('Cursor · shop · 3h')

  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toContainText('Fix the login redirect')
  const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await page.keyboard.press('Enter')
  expect((await opened).postDataJSON()).toEqual({ tool: 'cursor', id: 'active-1', title: 'Fix the login redirect' })
})

test('search explains branch and pull request matches and opens the selected chat', async ({ page }) => {
  await openPanel(page)
  const pull = 'https://github.com/example/shop/pull/42'
  const branch = 'branch:fix/checkout'
  await page.route('**/api/inbox?q=*', async (route) => {
    const url = new URL(route.request().url())
    const query = url.searchParams.get('q')
    url.search = ''
    const response = await route.fetch({ url: url.href })
    const body = await response.json()
    const view: ConversationsView = body.view
    for (const chat of view.conversations) {
      if (query === branch && chat.id === 'work-1') chat.searchMatch = 'branch'
      if (query === branch && chat.id === 'reply-1') chat.searchMatch = 'branchMention'
      if (query === pull && chat.id === 'work-1') chat.searchMatch = 'prMention'
    }
    view.conversations = view.conversations.filter(chat => chat.searchMatch)
    view.matches = view.conversations.length
    await route.fulfill({ response, json: body })
  })

  const search = page.getByLabel('Search every conversation')
  await search.fill(branch)
  const working = row(page, 'Refactor the search index')
  await expect(working).toContainText('Recorded branch')
  await expect(row(page, 'Draft the release notes')).toContainText('Branch mentioned')
  await expect(rows(page)).toHaveCount(2)

  await search.fill(pull)
  await expect(working).toContainText('Pull request mentioned')
  await expect(rows(page)).toHaveCount(1)
  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toContainText('Refactor the search index')
  const opened = page.waitForRequest(request => request.url().endsWith('/api/open'))
  await page.keyboard.press('Enter')
  expect((await opened).postDataJSON()).toEqual({ tool: 'claude', id: 'work-1', title: 'Refactor the search index' })
})

test('Tab from search focuses a conversation and Enter opens it after a refresh', async ({ page }) => {
  await openPanel(page)
  const target = row(page, 'Approve the database migration')
  await page.keyboard.press('Tab')
  await expect(target).toBeFocused()
  await expect(target).toHaveAttribute('aria-current', 'true')
  await expect(target).toHaveCSS('outline-width', '2px')

  const next = row(page, 'Draft the release notes')
  await page.keyboard.press('ArrowDown')
  await expect(next).toBeFocused()
  await page.keyboard.press('ArrowUp')
  await expect(target).toBeFocused()
  await next.hover()
  await expect(target).toHaveAttribute('aria-current', 'true')
  await expect(selected(page)).toHaveCount(1)
  await expect(target).toHaveCSS('background-color', 'rgba(242, 237, 229, 0.07)')
  await expect(next).toHaveCSS('background-color', 'rgba(242, 237, 229, 0.03)')

  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(row(page, 'Answer the review comments')).toBeVisible()
  await expect(target).toBeFocused()

  const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await page.keyboard.press('Enter')
  expect((await opened).postDataJSON()).toEqual({ tool: 'claude', id: 'waits-1', title: 'Approve the database migration' })
  await expect(page.getByLabel('New name')).toHaveCount(0)
})

test('the dashboard keeps its icon and leaves room for search beside the permissions shield', async ({ page }) => {
  const dashboard = page.getByRole('button', { name: 'Open the dashboard' })
  const search = page.getByLabel('Search every conversation')

  for (const fixture of ['mixed', 'auto-approvals']) {
    await openPanel(page, fixture)
    await expect(page.locator('#permissions')).toHaveCSS('width', '32px')
    await expect(dashboard).toHaveCSS('width', '32px')
    await expect(dashboard.locator('svg')).toBeVisible()
    await expect.poll(async () => (await search.boundingBox())?.width ?? 0).toBeGreaterThan(220)
    const openedDashboard = page.waitForRequest((request) => request.url().endsWith('/api/dashboard'))
    await dashboard.press('Enter')
    await openedDashboard
    await expect.poll(() => calledPaths(page)).toContain('/api/panel/hide')
    expect(await calledPaths(page)).not.toContain('/api/open')
  }
})

test('the search placeholder fits beside the permissions shield and the field keeps its full name', async ({ page }) => {
  const search = page.getByLabel('Search every conversation', { exact: true })
  const fits = () => search.evaluate((input: HTMLInputElement) => {
    const style = getComputedStyle(input)
    const context = document.createElement('canvas').getContext('2d')!
    context.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`
    const room = input.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight)
    return context.measureText(input.placeholder).width <= room
  })
  await openPanel(page, 'auto-approvals')
  await expect(search).toHaveAttribute('placeholder', 'Search every conversation')
  expect(await fits()).toBe(true)
})

/** Whether each corner of a 24 by 24 px square around the control's middle lands on the control. */
const hitsSquare = (target: Locator) => target.evaluate((node) => {
  const box = node.getBoundingClientRect()
  const x = box.left + box.width / 2
  const y = box.top + box.height / 2
  return [[-11.5, -11.5], [11.5, -11.5], [-11.5, 11.5], [11.5, 11.5], [0, 0]].every(([dx, dy]) => node.contains(document.elementFromPoint(x + dx, y + dy)))
})

test('each small button takes a pointer over at least 24 by 24 px', async ({ page }) => {
  const expectHits = async (targets: Locator) => {
    expect(await targets.count()).toBeGreaterThan(0)
    for (const target of await targets.all()) {
      await expect(target).toBeVisible()
      expect(await hitsSquare(target), await target.evaluate((node) => `${node.className}: ${node.textContent}`)).toBe(true)
    }
  }
  await openPanel(page, 'mixed')
  await expectHits(page.locator('.group-action'))
  await expectHits(page.locator('.place'))
  const marked = row(page, 'Plan the sync dry run')
  await marked.locator('.meta').hover({ position: { x: 4, y: 4 } })
  await expectHits(completeButton(marked))

  await openPanel(page, 'auto-approvals')
  await page.mouse.move(0, 0)
  await expectHits(page.locator('#permissions'))
  await expectHits(page.locator('.approved-toggle'))

  await openPanel(page, 'approvals')
  await page.mouse.move(0, 0)
  await expectHits(page.locator('.helpers-toggle'))

  await openPanel(page, 'mailbox-claims')
  await page.mouse.move(0, 0)
  await expectHits(page.locator('.claim-chip'))

  await openPanel(page, 'stuck-shells')
  await page.mouse.move(0, 0)
  await expectHits(page.locator('.shell-action'))
})

test('forward Tab reaches header and group controls after the initial jump to a row', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('Tab')
  await expect(row(page, 'Approve the database migration')).toBeFocused()

  const dashboard = page.getByRole('button', { name: 'Open the dashboard' })
  for (let step = 0; step < 40 && !(await dashboard.evaluate((button) => button === document.activeElement)); step += 1) {
    await page.keyboard.press('Tab')
  }
  await expect(dashboard).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(groupTitle(page, 'Needs you')).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('button', { name: 'Mark all as read' })).toBeFocused()
})

/** The selected row's box against the list and the group header stuck over it, read from the page. */
const selectedInView = (page: Page) => page.evaluate(() => {
  const list = document.getElementById('list')!
  const top = list.getBoundingClientRect().top
  const stuck = [...list.querySelectorAll('.group-head')].filter((head) => Math.abs(head.getBoundingClientRect().top - top) < 1).at(-1)
  const box = document.querySelector('.row[aria-current="true"]')!.getBoundingClientRect()
  const headBottom = stuck ? stuck.getBoundingClientRect().bottom : top
  return { title: document.querySelector('.row[aria-current="true"] .title')?.textContent, below: box.top >= headBottom - 0.5, above: box.bottom <= list.getBoundingClientRect().bottom + 0.5 }
})

test('Arrow Up through a long list keeps each selected row below the stuck group header', async ({ page }) => {
  await openPanel(page, 'many')
  const rows = await page.locator('#list .row').count()
  expect(rows).toBeGreaterThan(20)
  for (let step = 0; step < rows; step += 1) await page.keyboard.press('ArrowDown')
  await expect(page.locator('#list .row').last()).toHaveAttribute('aria-current', 'true')
  for (let step = 1; step < rows; step += 1) {
    await page.keyboard.press('ArrowUp')
    expect(await selectedInView(page)).toMatchObject({ below: true, above: true })
  }
  await expect(page.locator('#list .row').first()).toHaveAttribute('aria-current', 'true')
})

test('Page Down, Page Up and Cmd or Ctrl with the arrows or Home and End jump through the list', async ({ page }) => {
  await openPanel(page, 'many')
  const rows = page.locator('#list .row')
  const count = await rows.count()
  const at = () => page.evaluate(() => [...document.querySelectorAll('#list .row')].findIndex((node) => node.getAttribute('aria-current') === 'true'))
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  expect(await at()).toBe(1)

  await page.keyboard.press('PageDown')
  const paged = await at()
  expect(paged).toBeGreaterThan(2)
  expect(await selectedInView(page)).toMatchObject({ below: true, above: true })
  await page.keyboard.press('PageUp')
  expect(await at()).toBe(1)
  expect(await selectedInView(page)).toMatchObject({ below: true, above: true })

  await page.keyboard.press('Meta+ArrowDown')
  expect(await at()).toBe(count - 1)
  expect(await selectedInView(page)).toMatchObject({ below: true, above: true })
  await page.keyboard.press('Meta+ArrowUp')
  expect(await at()).toBe(0)
  await page.keyboard.press('Control+End')
  expect(await at()).toBe(count - 1)
  await page.keyboard.press('Control+Home')
  expect(await at()).toBe(0)
  expect(await selectedInView(page)).toMatchObject({ below: true, above: true })

  const search = page.getByLabel('Search every conversation')
  await search.fill('Conversation')
  await expect(rows.first()).toBeVisible()
  const before = await at()
  await search.press('End')
  expect(await search.evaluate((input: HTMLInputElement) => input.selectionStart)).toBe('Conversation'.length)
  await search.press('Home')
  expect(await search.evaluate((input: HTMLInputElement) => input.selectionStart)).toBe(0)
  expect(await at()).toBe(before)
})

test('Escape clears a search first and then closes the list', async ({ page }) => {
  await openPanel(page)
  const search = page.getByLabel('Search every conversation')
  const shown = rows(page)
  const total = await shown.count()
  await search.fill('login')
  await expect(shown).toHaveCount(1)

  await search.press('Escape')
  await expect(search).toHaveValue('')
  await expect(search).toBeFocused()
  await expect(shown).toHaveCount(total)
  expect(await calledPaths(page)).not.toContain('/api/panel/hide')

  await search.press('Escape')
  await expect.poll(() => calledPaths(page)).toContain('/api/panel/hide')
})

test('a row shows the agent\'s latest reply under its title, and a row without one shows none', async ({ page }) => {
  await openPanel(page)
  const waiting = row(page, 'Approve the database migration')
  await expect(waiting.locator('.text > :not(.actions)')).toHaveClass(['title', 'needs-reason is-waiting', 'reply', /meta/])
  await expect(waiting.locator('.reply')).toHaveText('Should I run the migration on the staging copy first?')
  await expect(row(page, 'Fix the login redirect').locator('.reply')).toHaveCount(0)
})

test('rename then Escape keeps the old name and gives the keys back to the list', async ({ page }) => {
  await openPanel(page)
  const renames: string[] = []
  page.on('request', (request) => {
    if (request.url().endsWith('/api/rename')) renames.push(request.url())
  })
  await row(page, 'Plan the sync dry run').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Rename…' })).toBeFocused()
  await page.getByRole('menuitem', { name: 'Rename…' }).press('Enter')

  const field = page.getByLabel('New name')
  await expect(field).toBeFocused()
  await expect(field).toHaveValue('Plan the sync dry run')
  await field.fill('Something else')
  await field.press('Escape')

  await expect(field).toHaveCount(0)
  await expect(row(page, 'Plan the sync dry run')).toBeVisible()
  expect(renames).toEqual([])
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
  const before = await selected(page).textContent()
  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).not.toHaveText(before ?? '')
})

const calledPaths = async (page: Page) => ((await (await page.request.get('/dev/calls')).json()) as { path: string }[]).map((call) => call.path)

test('a click on the name starts the rename and opens nothing; Escape cancels it', async ({ page }) => {
  await openPanel(page)
  const target = row(page, 'Plan the sync dry run')
  await target.hover()
  await expect(target.getByRole('button', { name: 'Rename', exact: true })).toHaveCount(0)
  const title = target.locator('.title')
  await title.hover()
  await expect(title).toHaveCSS('cursor', 'text')
  await expect(tooltip(page)).toHaveText(`${await target.getAttribute('data-tooltip')}\nClick to rename, or press F2`)
  await title.click()

  const field = page.getByLabel('New name')
  await expect(field).toBeFocused()
  await expect(field).toHaveValue('Plan the sync dry run')
  await expect(completeButton(target)).toHaveCount(0)
  const end = (await field.boundingBox())!
  expect(await page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.getAttribute('aria-label'), { x: end.x + end.width - 4, y: end.y + end.height / 2 })).toBe('New name')
  await field.click()
  await expect(field).toBeFocused()
  await field.fill('Something else')
  await field.press('Escape')

  await expect(field).toHaveCount(0)
  await expect(row(page, 'Plan the sync dry run')).toBeVisible()
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
  const calls = await calledPaths(page)
  expect(calls).not.toContain('/api/open')
  expect(calls).not.toContain('/api/panel/hide')
  expect(calls).not.toContain('/api/rename')
})

test('F2 renames the focused row or the row of a focused button', async ({ page }) => {
  await openPanel(page)
  const first = row(page, 'Approve the database migration')
  const field = page.getByLabel('New name')
  await page.keyboard.press('Tab')
  await expect(first).toBeFocused()
  await expect(first).toHaveAttribute('aria-keyshortcuts', 'F2')
  await page.keyboard.press('F2')
  await expect(field).toBeFocused()
  await expect(field).toHaveValue('Approve the database migration')
  await field.press('Escape')

  const target = row(page, 'Plan the sync dry run')
  await target.locator('.meta').hover({ position: { x: 4, y: 4 } })
  await completeButton(target).focus()
  await page.keyboard.press('F2')
  await expect(field).toBeFocused()
  await expect(field).toHaveValue('Plan the sync dry run')
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test.describe('with motion on', () => {
  // With reduced motion the buttons show at once, so there is no fade to click through.
  test.use({ contextOptions: { reducedMotion: 'no-preference' } })

  test('a click where a row button is still fading in opens the row and presses nothing', async ({ page }) => {
    await openPanel(page)
    await page.mouse.move(0, 0)
    const target = row(page, 'Plan the sync dry run')
    // The fade takes 120 ms, and a busy machine clicks later than that.
    await target.locator('.actions').evaluate((actions) => { actions.style.transitionDuration = '60s' })
    const box = (await completeButton(target).boundingBox())!
    const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
    await page.mouse.down()
    await page.mouse.up()
    await opened
    expect(await calledPaths(page)).not.toContain('/api/mark')
  })
})

test('a click on the name renames and Enter saves it', async ({ page }) => {
  await openPanel(page)
  await row(page, 'Plan the sync dry run').locator('.title').click()
  const field = page.getByLabel('New name')
  await field.fill('Ship the dry run')
  const renamed = page.waitForRequest((request) => request.url().endsWith('/api/rename'))
  await field.press('Enter')
  expect((await renamed).postDataJSON()).toMatchObject({ id: 'active-2', title: 'Ship the dry run' })
  expect(await calledPaths(page)).not.toContain('/api/open')
})

/** Whether the row's text column reaches the row's right padding, so no column is kept for buttons. */
const textSpansRow = async (target: Locator) => {
  const text = (await target.locator('.text').boundingBox())!
  const box = (await target.boundingBox())!
  return Math.abs(text.x + text.width - (box.x + box.width - 8)) <= 1
}

test('a row without buttons has no actions, and its text takes the full width', async ({ page }) => {
  await openPanel(page)
  const working = row(page, 'Refactor the search index')
  await expect(working.locator('.actions')).toHaveCount(0)
  expect(await textSpansRow(working)).toBe(true)
  await working.hover()
  expect(await textSpansRow(working)).toBe(true)
})

test('a row with buttons keeps its text full width at rest and lays the buttons over it on hover', async ({ page }) => {
  await openPanel(page)
  await page.mouse.move(0, 0)
  const target = row(page, 'Plan the sync dry run')
  await expect(target.locator('.actions')).toHaveCSS('opacity', '0')
  expect(await textSpansRow(target)).toBe(true)

  await target.locator('.meta').hover({ position: { x: 4, y: 4 } })
  const button = completeButton(target)
  await expect(button).toBeVisible()
  await expect(target.locator('.actions')).toHaveCSS('opacity', '1')
  expect(await textSpansRow(target)).toBe(true)
  const center = (await button.boundingBox())!
  expect(await page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.closest('button')?.getAttribute('aria-label'), { x: center.x + center.width / 2, y: center.y + center.height / 2 })).toMatch(/^Mark complete,/)
  const marked = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/mark')
  await button.click()
  await marked
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('a hovered row\'s buttons cover only its title line, so the shell and chip buttons under it stay clickable', async ({ page }) => {
  const topmost = (box: { x: number, y: number, width: number, height: number }) =>
    page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.closest('button')?.textContent, { x: box.x + box.width / 2, y: box.y + box.height / 2 })
  await openPanel(page, 'needs-reasons')
  const shells = row(page, 'Preview the reports page')
  await shells.locator('.meta').hover({ position: { x: 4, y: 4 } })
  await expect(completeButton(shells)).toBeVisible()
  const button = (await completeButton(shells).boundingBox())!
  expect(button.y + button.height).toBeLessThanOrEqual((await shells.locator('.title').boundingBox())!.y + 19)
  const stop = shells.getByRole('button', { name: /^Stop/ }).first()
  expect(await topmost((await stop.boundingBox())!)).toBe(await stop.textContent())

  await openPanel(page, 'mailbox-claims')
  const claimed = row(page, 'Review the parser')
  await claimed.locator('.meta').hover({ position: { x: 4, y: 4 } })
  const chip = claimed.locator('.claim-chip')
  const box = (await chip.boundingBox())!
  expect(await topmost({ ...box, x: box.x + box.width - 6, width: 0 })).toBe(await chip.textContent())
})

test('Enter on a focused header or footer button runs only that button, with a row selected', async ({ page }) => {
  for (const button of [
    page.getByRole('button', { name: 'Settings', exact: true }),
    page.getByRole('button', { name: 'Open the dashboard' }),
    page.getByRole('button', { name: 'Local', exact: true }),
  ]) {
    await openPanel(page)
    await page.keyboard.press('ArrowDown')
    await expect(selected(page)).toHaveCount(1)
    await button.press('Enter')
    expect(await calledPaths(page)).not.toContain('/api/open')
  }
  await expect(page.getByRole('button', { name: 'Local', exact: true })).toHaveAttribute('aria-pressed', 'true')

  await openPanel(page)
  await page.getByLabel('Search every conversation').fill('login')
  await page.keyboard.press('ArrowDown')
  await page.getByRole('button', { name: 'Clear the search' }).press('Enter')
  await expect(page.getByLabel('Search every conversation')).toHaveValue('')
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('the keys leave the list alone while the settings menu is open', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('ArrowDown')
  const before = await selected(page).textContent()
  await page.getByRole('button', { name: 'Settings', exact: true }).press('Enter')
  await expect(page.getByRole('region', { name: 'Settings', exact: true })).toBeVisible()

  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toHaveText(before ?? '')
  await page.getByLabel('Search every conversation').focus()
  await page.keyboard.press('Enter')
  expect(await calledPaths(page)).not.toContain('/api/open')

  await page.keyboard.press('Escape')
  await expect(page.getByRole('region', { name: 'Settings', exact: true })).toBeHidden()
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
})

test('the search takes at most 200 characters and keeps the rows', async ({ page }) => {
  await openPanel(page)
  const search = page.getByLabel('Search every conversation')
  await search.focus()
  await page.keyboard.insertText('login '.repeat(50))
  expect((await search.inputValue()).length).toBe(200)
  await expect(row(page, 'Fix the login redirect')).toBeVisible()
})

test('F2 renames the selected row and Enter saves the name', async ({ page }) => {
  await openPanel(page)
  await page.getByLabel('Search every conversation').fill('sync dry run')
  await expect(rows(page)).toHaveCount(1)
  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toContainText('Plan the sync dry run')
  await page.keyboard.press('F2')

  const field = page.getByLabel('New name')
  await expect(field).toBeFocused()
  await expect(field).toHaveValue('Plan the sync dry run')
  const renamed = page.waitForRequest((request) => request.url().endsWith('/api/rename'))
  await field.fill('Ship the dry run')
  await field.press('Enter')
  expect((await renamed).postDataJSON()).toMatchObject({ id: 'active-2', title: 'Ship the dry run' })
  await expect(field).toHaveCount(0)
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('a rename during a search asks the server for the search once', async ({ page }) => {
  await openPanel(page)
  await page.getByLabel('Search every conversation').fill('sync dry run')
  await expect(rows(page)).toHaveCount(1)
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('F2')
  const field = page.getByLabel('New name')
  await expect(field).toBeFocused()
  const searches: string[] = []
  let renamed = false
  page.on('request', (request) => {
    if (request.url().endsWith('/api/rename')) renamed = true
    else if (renamed && request.url().includes('/api/inbox?q=')) searches.push(request.url())
  })

  await field.fill('Ship the dry run')
  await field.press('Enter')
  await expect(field).toHaveCount(0)
  // Nothing on screen marks a second search, so give one time to start.
  await page.waitForTimeout(500)
  expect(searches).toHaveLength(1)
})

test('a click on the meta line or beside the name opens the chat', async ({ page }) => {
  for (const click of [
    clickRow,
    async (target: ReturnType<typeof row>) => {
      const title = (await target.locator('.title').boundingBox())!
      await page.mouse.click(title.x + title.width + 8, title.y + title.height / 2)
    },
  ]) {
    await openPanel(page)
    const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
    await click(row(page, 'Plan the sync dry run'))
    expect((await opened).postDataJSON()).toEqual({ tool: 'claude', id: 'active-2', title: 'Plan the sync dry run' })
    await expect(page.getByLabel('New name')).toHaveCount(0)
  }
})

test('a chat the server cannot rename keeps a plain name that opens it, and offers no rename', async ({ page }) => {
  await openPanel(page, 'approvals')
  const cloud = row(page, 'Release notes draft')
  const title = cloud.locator('.title')
  await expect(title).not.toHaveAttribute('data-tooltip')
  await expect(title).not.toHaveAttribute('role')
  await cloud.click({ button: 'right', position: { x: 4, y: 4 } })
  await expect(page.getByRole('menuitem', { name: 'Copy session ID' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Rename…' })).toBeHidden()
  await page.keyboard.press('Escape')
  await page.keyboard.press('F2')
  await expect(page.getByLabel('New name')).toHaveCount(0)
  const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await title.click()
  expect((await opened).postDataJSON()).toMatchObject({ tool: 'codex', id: 'approve-cloud' })
  await expect(page.getByLabel('New name')).toHaveCount(0)
})

test('a refused rename keeps the typed name in focus and says why', async ({ page }) => {
  await openPanel(page, 'rename-failure')
  await row(page, 'Plan the sync dry run').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Rename…' }).click()
  const field = page.getByLabel('New name')
  await field.fill('Ship the dry run')
  await field.press('Enter')

  await expect(page.getByText('agnostic-ai could not save the name: the marks file is read-only.')).toBeVisible()
  await expect(field).toBeFocused()
  await expect(field).toHaveValue('Ship the dry run')

  await field.press('Escape')
  await expect(row(page, 'Plan the sync dry run')).toBeVisible()
})

test('a rename accepts 120 emoji and keeps a longer draft for editing', async ({ page }) => {
  await openPanel(page)
  const target = row(page, 'Plan the sync dry run')
  await target.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Rename…' }).click()
  const field = page.getByLabel('New name')
  const emoji = String.fromCodePoint(0x1f642)
  const tooLong = emoji.repeat(121)
  await field.fill('')
  await page.keyboard.insertText(tooLong)
  await expect(field).toHaveValue(tooLong)
  await field.press('Enter')
  await expect(page.getByText('the name is longer than 120 characters')).toBeVisible()
  await expect(field).toBeFocused()
  await expect(field).toHaveValue(tooLong)

  const title = emoji.repeat(120)
  await field.fill(title)
  await field.press('Enter')
  await expect(row(page, title)).toHaveCount(1)
})

const completeButton = (target: Locator) => target.getByRole('button', { name: /^Mark complete,/ })
const groupTitle = (page: Page, name: string) => page.locator('.group-title').filter({ hasText: name })
const pinItem = (page: Page) => page.getByRole('menuitem', { name: 'Pin to top', exact: true })
const pinnedRows = (page: Page) => page.locator('#list .row.is-pinned')

test('pins an unread chat through the keyboard menu and unpins it from the title line', async ({ page }) => {
  await openPanel(page)
  const target = row(page, 'Draft the release notes')
  const marks = markBodies(page)
  await target.focus()
  await page.keyboard.press('Shift+F10')
  await page.keyboard.press('ArrowDown')
  await expect(page.getByRole('menuitem', { name: 'Rename…' })).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(pinItem(page)).toBeFocused()
  await page.keyboard.press('Escape')
  expect(marks).toEqual([])
  await expect(target).toBeFocused()

  await page.keyboard.press('ContextMenu')
  await pinItem(page).press('Enter')
  await expect(page.locator('#toast[role=status]')).toHaveText('Pinned.')
  await expect(page.locator('#list .group-title').first()).toHaveAttribute('data-group', 'pinned')
  await expect(target).toHaveCount(1)
  await expect(target).toHaveClass(/is-pinned/)
  await expect(target).toHaveClass(/needs-you/)
  await expect(target).toHaveAttribute('aria-description', /^Pinned\b/)
  await expect(target).toHaveAttribute('aria-current', 'true')
  await expect(target).toBeFocused()
  await expect(target.locator('.needs-reason')).toHaveText('New reply')
  expect(marks).toEqual([{ tool: 'codex', id: 'reply-1', as: 'pinned' }])

  await target.click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Unpin', exact: true })).toBeVisible()
  await expect(pinItem(page)).toBeHidden()
  await page.keyboard.press('Escape')
  await expect(target).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(completeButton(target)).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(target.getByRole('button', { name: 'Unpin: Draft the release notes' })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.locator('#toast[role=status]')).toHaveText('Unpinned.')
  await expect(target).toBeFocused()
  await expect(target).toHaveClass(/needs-you/)
  await expect(groupTitle(page, 'Pinned')).toHaveCount(0)
  expect(marks).toEqual([{ tool: 'codex', id: 'reply-1', as: 'pinned' }, { tool: 'codex', id: 'reply-1', as: 'unpinned' }])
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('the row menu moves with Home and End, and Tab or Escape gives the keys back to its row', async ({ page }) => {
  await openPanel(page)
  const target = row(page, 'Plan the sync dry run')
  const menu = page.getByRole('menu')
  const items = page.locator('#row-menu .menu-item:visible')
  await target.focus()
  await page.keyboard.press('Shift+F10')
  await expect(items.first()).toBeFocused()
  await page.keyboard.press('End')
  await expect(items.last()).toBeFocused()
  await page.keyboard.press('Home')
  await expect(items.first()).toBeFocused()

  await page.keyboard.press('Tab')
  await expect(menu).toBeHidden()
  await expect(target).toBeFocused()

  await page.keyboard.press('Shift+F10')
  await page.keyboard.press('Shift+Tab')
  await expect(menu).toBeHidden()
  await expect(target).toBeFocused()

  await page.keyboard.press('Shift+F10')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Escape')
  await expect(menu).toBeHidden()
  await expect(target).toBeFocused()
  await expect(target).toHaveAttribute('aria-current', 'true')
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('a long list error scrolls inside its note and leaves the footer and Settings in the window', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'long-list-failure' } })
  await page.clock.setFixedTime(NOW)
  await page.goto('/panel.html')
  const note = page.locator('#note')
  await expect(note).toContainText('permission denied')
  const fits = await note.evaluate((element) => ({
    scrolls: element.scrollHeight > element.clientHeight,
    wraps: element.scrollWidth <= element.clientWidth,
  }))
  expect(fits).toEqual({ scrolls: true, wraps: true })
  await expect(page.getByRole('region', { name: 'Notice' })).toHaveAttribute('tabindex', '0')
  await note.focus()
  await page.keyboard.press('PageDown')
  await expect.poll(() => note.evaluate((element) => element.scrollTop)).toBeGreaterThan(0)
  await expect(note).toBeFocused()
  await expect(page.getByRole('button', { name: 'Cloud', exact: true })).toBeInViewport()
  const settings = page.getByRole('button', { name: 'Settings', exact: true })
  await expect(settings).toBeInViewport()
  await settings.click()
  await expect(page.locator('#menu')).toBeVisible()
})

test('the version notice shows its command to select and copy', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await openPanel(page, 'version-note')
  const note = page.locator('#note')
  await expect(note.locator('#note-text')).toHaveText('This companion was built for agnostic-ai 0.80.0 and 0.81.0 is installed. Run this in a terminal to update the companion.')
  await expect(note.getByRole('status')).toHaveText(/update the companion\.\s+agnostic-ai companion install\s*$/)
  await expect(note).toHaveCSS('user-select', 'text')
  const command = note.locator('code')
  await expect(command).toHaveText('agnostic-ai companion install')
  await expect(command).toHaveClass('notice-command')
  await expect(command).toHaveCSS('user-select', 'text')

  await note.getByRole('button', { name: 'Copy install command' }).click()
  await expect(page.locator('#toast')).toHaveText('Copied agnostic-ai companion install. Paste it in a terminal.')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('agnostic-ai companion install')
})

test('a refresh keeps the version command selected for manual copying', async ({ page }) => {
  await page.clock.install()
  await openPanel(page, 'version-note')
  const command = page.locator('#note-command')
  await command.evaluate((element) => {
    window.getSelection()!.selectAllChildren(element)
  })
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe('agnostic-ai companion install')
  await page.clock.fastForward(31_000)
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe('agnostic-ai companion install')
})

test('a refused copy of the version notice command says to select it by hand', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: () => Promise.reject(new Error('Permission denied')) } })
  })
  await openPanel(page, 'version-note')
  await page.locator('#note').getByRole('button', { name: 'Copy install command' }).click()
  await expect(page.locator('#toast')).toHaveText('Could not copy it. Select the command above and copy it by hand.')
})

test('a list problem has no command to copy', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'list-failure' } })
  await page.goto('/panel.html')
  const note = page.locator('#note')
  await expect(note.getByRole('status')).toHaveText('agnostic-ai serve stopped before it listened: address already in use. Trying again.')
  await expect(page.locator('#permissions')).toHaveAccessibleName(/mode unavailable/)
  await expect(note.locator('code')).toBeHidden()
  await expect(note.getByRole('button')).toBeHidden()
  await expect(note).not.toHaveAttribute('tabindex')
})

test('a version notice that wraps to three lines keeps its Copy button in view', async ({ page }) => {
  await openPanel(page, 'version-note-prerelease')
  const note = page.locator('#note')
  const lines = await note.locator('#note-text').evaluate((text) => Math.round(text.getBoundingClientRect().height / parseFloat(getComputedStyle(text).lineHeight)))
  expect(lines).toBeGreaterThanOrEqual(3)
  const copy = note.getByRole('button', { name: 'Copy install command' })
  await expect(copy).toBeVisible()
  const shown = await note.evaluate((box) => {
    const button = box.querySelector('#note-copy')!.getBoundingClientRect()
    return { scrolls: box.scrollHeight > box.clientHeight, inside: button.bottom <= box.getBoundingClientRect().bottom }
  })
  expect(shown).toEqual({ scrolls: false, inside: true })
  await expect(note).not.toHaveAttribute('tabindex')
})

test('first-page pins include old chats, keep their child rows, and respect filters', async ({ page }) => {
  await openPanel(page, 'pins')
  const old = row(page, 'Cut the 1.0 release')
  await expect(old).toHaveClass(/is-quiet/)
  await expect(pinnedRows(page).locator('.title')).toHaveText(['Cut the 1.0 release', 'Review the hosted rollout', 'Fix the Windows smoke job'])
  const actions = row(page, 'Review the hosted rollout').locator('.actions')
  await expect(actions.locator('.action')).toHaveCount(2)
  await expect(actions).toHaveCSS('width', '24px')
  expect(await actions.evaluate((element) => getComputedStyle(element, '::before').display)).toBe('none')
  await expect(row(page, 'Check the release notes')).toHaveClass(/is-nested/)
  await row(page, 'Check the release notes').click({ button: 'right' })
  await expect(pinItem(page)).toBeHidden()
  await page.keyboard.press('Escape')
  await expect(row(page, 'Read the old archive')).toHaveCount(0)
  const first = (await (await page.request.get('/api/inbox')).json()).view
  expect(first.conversations.map(({ id }: { id: string }) => id)).toContain('pin-release')
  expect(first.next).toBeTruthy()
  const later = (await (await page.request.get('/api/inbox', { params: { before: first.next } })).json()).view
  expect(later.conversations.map(({ id }: { id: string }) => id)).toEqual(['pin-later-page'])

  await page.getByRole('button', { name: 'Cloud', exact: true }).click()
  await expect(pinnedRows(page).locator('.title')).toHaveText(['Review the hosted rollout'])
  await page.getByRole('button', { name: 'Local', exact: true }).click()
  await expect(pinnedRows(page).locator('.title')).toHaveText(['Cut the 1.0 release', 'Fix the Windows smoke job'])
  await page.getByLabel('Search every conversation').fill('draft the next release')
  await expect(row(page, 'Draft the next release')).toBeVisible()
  await expect(groupTitle(page, 'Pinned')).toHaveCount(0)
})

test('pins keep order through a new reply and completion, and an old unpin returns to Archived', async ({ page }) => {
  await openPanel(page, 'pins')
  const target = row(page, 'Draft the next release')
  const old = row(page, 'Cut the 1.0 release')
  await target.click({ button: 'right' })
  await pinItem(page).click()
  const order = ['Cut the 1.0 release', 'Review the hosted rollout', 'Fix the Windows smoke job', 'Draft the next release']
  await expect(pinnedRows(page).locator('.title')).toHaveText(order)
  expect((await page.request.post('/dev/write', { data: { tool: 'claude', id: 'pin-new' } })).ok()).toBe(true)
  await expect(target).toHaveClass(/needs-you/)
  await expect(pinnedRows(page).locator('.title')).toHaveText(order)
  await target.hover()
  await completeButton(target).click()
  await expect(target).toHaveClass(/is-quiet/)
  await expect(pinnedRows(page).locator('.title')).toHaveText(order)

  await old.getByRole('button', { name: 'Unpin: Cut the 1.0 release' }).click()
  await expect(groupTitle(page, 'Archived')).toHaveAttribute('aria-expanded', 'true')
  await expect(old).toBeFocused()
  await expect(old).not.toHaveClass(/is-pinned/)
  const current = (await (await page.request.get('/api/inbox')).json()).view
  expect(current.conversations.map(({ id }: { id: string }) => id)).not.toContain('pin-release')
  await page.reload()
  await expect(row(page, 'Draft the next release')).toHaveClass(/is-pinned.*is-quiet|is-quiet.*is-pinned/)
  await expect(old).toHaveCount(0)
})

async function holdUnpinReply(page: Page, withVersion: boolean) {
  let saved!: () => void
  const saving = new Promise<void>((done) => { saved = done })
  let release!: (version?: string) => void
  const held = new Promise<string | undefined>((done) => { release = done })
  await page.route('**/api/mark', async (route) => {
    if (route.request().postDataJSON().as !== 'unpinned') return route.continue()
    const response = await route.fetch()
    const headers = response.headers()
    if (!withVersion) delete headers['list-version']
    saved()
    const version = await held
    if (version) headers['list-version'] = version
    await route.fulfill({ response, headers })
  })
  return { saving, release }
}

for (const withVersion of [true, false]) {
  test(`a late old unpin cannot restore a chat hidden on a newer list (${withVersion ? 'with' : 'without'} version)`, async ({ page }) => {
    await openPanel(page, 'pins')
    const old = row(page, 'Cut the 1.0 release')
    const unpin = await holdUnpinReply(page, withVersion)
    await old.getByRole('button', { name: 'Unpin: Cut the 1.0 release' }).click()
    await unpin.saving
    const hidden = await page.request.post('/api/mark', { data: { tool: 'claude', id: 'pin-release', as: 'hidden' } })
    expect(hidden.ok()).toBe(true)
    unpin.release()
    await expect(page.locator('#toast[role=status]')).toHaveText('Unpinned.')
    await expect(old).toHaveCount(0)
  })
}

test('an unpin reply whose version already includes a hide cannot restore the old pin', async ({ page }) => {
  await openPanel(page, 'pins')
  const old = row(page, 'Cut the 1.0 release')
  const unpin = await holdUnpinReply(page, true)
  await old.getByRole('button', { name: 'Unpin: Cut the 1.0 release' }).click()
  await unpin.saving
  const hidden = await page.request.post('/api/mark', { data: { tool: 'claude', id: 'pin-release', as: 'hidden' } })
  expect(hidden.ok()).toBe(true)
  const version = hidden.headers()['list-version']
  expect(version).toBeTruthy()
  unpin.release(version)
  await expect(page.locator('#toast[role=status]')).toHaveText('Unpinned.')
  await expect(old).toHaveCount(0)
})

test('a late old unpin without a list version waits for the next updated list', async ({ page }) => {
  await openPanel(page, 'pins')
  const old = row(page, 'Cut the 1.0 release')
  const before = await (await page.request.get('/api/inbox')).json()
  let holdList = true
  await page.route('**/api/inbox', (route) => holdList ? route.fulfill({ json: before }) : route.continue())
  const unpin = await holdUnpinReply(page, false)
  await old.getByRole('button', { name: 'Unpin: Cut the 1.0 release' }).click()
  await unpin.saving
  unpin.release()
  await expect(page.locator('#toast[role=status]')).toHaveText('Unpinned.')
  await expect(old).toHaveClass(/is-pinned/)
  const olderPages: string[] = []
  page.on('request', (request) => {
    const url = new URL(request.url())
    const before = url.searchParams.get('before')
    if (url.pathname === '/api/inbox' && before) olderPages.push(before)
  })
  holdList = false
  expect((await page.request.post('/dev/write', { data: { tool: 'claude', id: 'pin-new' } })).ok()).toBe(true)
  await expect(old).not.toHaveClass(/is-pinned/)
  await expect(old).toBeFocused()
  const lastWritten = before.view.conversations.find(({ id }: { id: string }) => id === 'pin-release').updatedAt
  expect(olderPages).toEqual([new Date(Date.parse(lastWritten) + 1).toISOString()])
})

test('hiding a chat during a versionless unpin drops the pending row move', async ({ page }) => {
  await openPanel(page, 'pins')
  const old = row(page, 'Cut the 1.0 release')
  const before = await (await page.request.get('/api/inbox')).json()
  let holdList = true
  await page.route('**/api/inbox', (route) => holdList ? route.fulfill({ json: before }) : route.continue())
  const unpin = await holdUnpinReply(page, false)
  await old.getByRole('button', { name: 'Unpin: Cut the 1.0 release' }).click()
  await unpin.saving
  await old.click({ button: 'right' })
  const hidden = page.waitForResponse((reply) => reply.url().endsWith('/api/mark') && reply.request().postDataJSON().as === 'hidden')
  await page.getByRole('menuitem', { name: 'Hide from agnostic-ai', exact: true }).click()
  expect((await hidden).ok()).toBe(true)
  holdList = false
  unpin.release()
  await expect(page.locator('#toast[role=status]')).toHaveText('Unpinned.')
  await expect(old).toHaveCount(0)
})

test('a delayed unpin does not move focus after the place changes', async ({ page }) => {
  await openPanel(page, 'pins')
  const waits = row(page, 'Fix the Windows smoke job')
  const unpin = await holdUnpinReply(page, true)
  await waits.getByRole('button', { name: 'Unpin: Fix the Windows smoke job' }).click()
  await unpin.saving
  const local = page.getByRole('button', { name: 'Local', exact: true })
  await local.click()
  await expect(local).toHaveAttribute('aria-pressed', 'true')
  const search = page.getByLabel('Search every conversation')
  await search.focus()
  unpin.release()
  await expect(page.locator('#toast[role=status]')).toHaveText('Unpinned.')
  await expect(waits).not.toHaveClass(/is-pinned/)
  await expect(search).toBeFocused()
})

test('a delayed unpin leaves a newer keyboard selection in place', async ({ page }) => {
  await openPanel(page, 'pins')
  const old = row(page, 'Cut the 1.0 release')
  const unpin = await holdUnpinReply(page, true)
  await old.getByRole('button', { name: 'Unpin: Cut the 1.0 release' }).click()
  await unpin.saving
  const search = page.getByLabel('Search every conversation')
  await search.focus()
  await search.press('ArrowDown')
  const next = selected(page)
  const nextTitle = await next.locator('.title').textContent()
  expect(nextTitle).not.toBe('Cut the 1.0 release')
  unpin.release()
  await expect(page.locator('#toast[role=status]')).toHaveText('Unpinned.')
  await expect(next.locator('.title')).toHaveText(nextTitle!)
  await expect(search).toBeFocused()
})

test('a delayed unpin leaves the name field active when another row is renamed', async ({ page }) => {
  await openPanel(page, 'pins')
  const waits = row(page, 'Fix the Windows smoke job')
  const unpin = await holdUnpinReply(page, true)
  await waits.getByRole('button', { name: 'Unpin: Fix the Windows smoke job' }).click()
  await unpin.saving
  const field = page.getByLabel('New name')
  await row(page, 'Draft the next release').press('F2')
  await expect(field).toBeFocused()
  await field.fill('Draft the upcoming release')
  unpin.release()
  await expect(page.locator('#toast[role=status]')).toHaveText('Unpinned.')
  await expect(field).toBeFocused()
  await expect(field).toHaveValue('Draft the upcoming release')
  await field.press('Escape')
  await expect(waits).not.toHaveClass(/is-pinned/)
})

test('a refused pin leaves the chat in place and reports the error', async ({ page }) => {
  await openPanel(page, 'mark-failure')
  const target = row(page, 'Draft the release notes')
  await target.click({ button: 'right' })
  await pinItem(page).click()
  await expect(page.locator('#toast[role=alert]')).toContainText('the marks file is read-only')
  await expect(target).toHaveClass(/needs-you/)
  await expect(groupTitle(page, 'Pinned')).toHaveCount(0)
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('a mark error stays until dismissed by button or Escape, before Escape clears the search', async ({ page }) => {
  await page.clock.install({ time: NOW })
  await openPanel(page, 'mark-failure')
  const search = page.getByLabel('Search every conversation')
  await search.fill('Draft')
  const target = row(page, 'Draft the release notes')
  const error = page.locator('#toast[role=alert]')
  for (const dismiss of ['button', 'Escape']) {
    await target.click({ button: 'right' })
    await pinItem(page).click()
    await expect(error).toContainText('the marks file is read-only')
    await page.clock.fastForward(10_000)
    await expect(error).toBeVisible()
    if (dismiss === 'button') await error.getByRole('button', { name: 'Dismiss error' }).click()
    else await page.keyboard.press('Escape')
    await expect(error).toBeHidden()
    await expect(search).toHaveValue('Draft')
  }
  expect(await calledPaths(page)).not.toContain('/api/panel/hide')
})

test('an informational toast clears after 3.2 seconds', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-write'])
  await page.clock.install({ time: NOW })
  await openPanel(page)
  await row(page, 'Draft the release notes').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Copy session ID' }).click()
  const info = page.locator('#toast[role=status]')
  await expect(info).toHaveText('Session ID copied.')
  await expect(info).toBeVisible()
  await page.clock.fastForward(3200)
  await expect(info).toBeHidden()
})

test('the circle unfolds a pinned wait and Mark all as read keeps its pin', async ({ page }) => {
  await openPanel(page, 'pins')
  const target = row(page, 'Fix the Windows smoke job')
  const marks = markBodies(page)
  const header = groupTitle(page, 'Pinned')
  await header.click()
  await expect(header).toHaveAttribute('aria-expanded', 'false')
  await expect(header.locator('.unread-count')).toHaveText('1 unread')
  expect((await page.request.post('/api/panel/toggle', { data: { jump: true } })).ok()).toBe(true)
  await expect(header).toHaveAttribute('aria-expanded', 'true')
  await expect(target).toHaveAttribute('aria-current', 'true')
  await expect(header.locator('../..')).toContainText('Mark all as read')
  await markAllRead(page).click()
  await expect(target).not.toHaveClass(/needs-you/)
  await expect(target).toHaveClass(/is-pinned/)
  expect(marks).toEqual([seen('codex', 'pin-waits')])
})

test('the paste picker shows live pins and leaves quiet pins out', async ({ page }) => {
  await openPanel(page, 'pins')
  await pressSendShortcut(page)
  await expect(pickBanner(page)).toBeVisible()
  await expect(groupTitle(page, 'Pinned')).toBeVisible()
  await expect(row(page, 'Fix the Windows smoke job')).toHaveClass(/is-pinned/)
  await expect(row(page, 'Cut the 1.0 release')).toHaveCount(0)
})

test('pinned mailbox rows can send and receive a handoff drag', async ({ page }) => {
  await openPanel(page, 'mailbox')
  const sender = row(page, 'Review the parser')
  const receiver = row(page, 'Draft the tests')
  for (const pin of [sender, receiver]) {
    await pin.click({ button: 'right' })
    await pinItem(page).click()
    await expect(pin).toHaveClass(/is-pinned/)
  }
  await dragRow(page, sender.locator('.meta'), receiver)
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
  await expect(page.locator('#mailbox-from')).toHaveText('Review the parser · Claude Code')
  await expect(mailboxType(page)).toHaveValue('handoff')
  expect((await calledPaths(page)).filter((path) => path === '/api/open' || path === '/api/mailbox/send')).toEqual([])
})

for (const [reducedMotion, animate] of [['no-preference', true], ['reduce', true], ['no-preference', false]] as const) {
  test(`pin movement respects the motion settings (${reducedMotion}, animate=${animate})`, async ({ page }) => {
    await page.emulateMedia({ reducedMotion })
    await page.addInitScript(() => {
      const animate = Element.prototype.animate
      Element.prototype.animate = function (this: Element, frames, options) {
        if (this instanceof HTMLElement && this.matches('.row')) {
          this.dataset.rowMove = String(typeof options === 'number' ? options : options?.duration)
        }
        return animate.call(this, frames, options)
      }
    })
    await openPanel(page)
    expect((await page.request.post('/dev/appearance', { data: { animate } })).ok()).toBe(true)
    await expect(page.locator('html')).toHaveAttribute('data-motion', animate ? 'on' : 'off')
    const target = row(page, 'Draft the release notes')
    await target.click({ button: 'right' })
    await pinItem(page).click()
    await expect(page.locator('#toast[role=status]')).toHaveText('Pinned.')
    const moved = page.locator('#list .row[data-row-move]')
    if (animate && reducedMotion === 'no-preference') {
      await expect(moved).toHaveCount(1)
      await expect(target).toHaveAttribute('data-row-move', '180')
    } else {
      await expect(moved).toHaveCount(0)
    }
  })
}

test('marking one chat complete shows a green tick, then archives it', async ({ page }) => {
  await openPanel(page)
  const target = row(page, 'Fix the login redirect')
  await target.hover()
  await completeButton(target).click()

  await expect(target.locator('.action.is-done')).toBeVisible()
  // Archived starts folded; its rows keep lifecycle actions in the menu.
  await expect(target).toBeHidden()
  await groupTitle(page, 'Archived').click()
  await expect(target.getByRole('button', { name: /^Hide from agnostic-ai,/ })).toHaveCount(0)
  await target.click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Hide from agnostic-ai', exact: true })).toBeVisible()
})

test('the row menu marks a chat complete with a tick and can return it to Active', async ({ page }) => {
  await openPanel(page)
  const marks = markBodies(page)
  const target = row(page, 'Fix the login redirect')
  await target.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Mark complete' }).click()

  await expect(target.locator('.action.is-done')).toBeAttached()
  await expect(target).toBeHidden()
  await groupTitle(page, 'Archived').click()
  await target.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Undo complete' }).click()
  await expect(completeButton(target)).toBeAttached()
  expect(marks).toEqual([
    { tool: 'cursor', id: 'active-1', as: 'completed' },
    { tool: 'cursor', id: 'active-1', as: 'open' },
  ])
})

test('the row menu of an archived chat undoes complete or hides it', async ({ page }) => {
  await openArchived(page)
  const marks = markBodies(page)
  await row(page, 'Tidy the old branches').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Mark complete' })).toBeHidden()
  await page.getByRole('menuitem', { name: 'Undo complete' }).click()
  // Closed and quiet for days, it stays under Archived, now without the mark to undo.
  await row(page, 'Tidy the old branches').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Undo complete' })).toBeHidden()
  await page.keyboard.press('Escape')

  await row(page, 'Sketch the pricing page').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Undo complete' })).toBeHidden()
  await page.getByRole('menuitem', { name: 'Hide from agnostic-ai' }).click()
  await expect(row(page, 'Sketch the pricing page')).toHaveCount(0)
  expect(marks).toEqual([
    { tool: 'claude', id: 'done-2', as: 'open' },
    { tool: 'claude', id: 'old-2', as: 'hidden' },
  ])
})

test('a chat waiting on a forgotten shell keeps its place and only offers Undo after completion', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const target = row(page, 'Preview the reporting changes')
  await target.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Mark complete' }).click()
  await expect(completeButton(target)).toHaveCount(0)
  await expect(target).toHaveClass(/needs-you/)

  await target.click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Mark complete' })).toBeHidden()
  await page.getByRole('menuitem', { name: 'Undo complete' }).click()
  await expect(completeButton(target)).toBeAttached()
})

test('a refused mark complete gives the tick back, keeps the row and says why', async ({ page }) => {
  await openPanel(page, 'mark-failure')
  const target = row(page, 'Fix the login redirect')
  await target.hover()
  await completeButton(target).click()

  await expect(page.getByRole('alert').filter({ hasText: 'agnostic-ai could not save the mark' })).toBeVisible()
  await expect(page.locator('#toast')).toHaveAttribute('data-tone', 'error')
  await expect(page.locator('#toast')).toHaveCSS('box-shadow', ALERT_RED)
  await expect(page.locator('#toast .tone-icon')).toBeVisible()
  await expect(target).toBeVisible()
  await expect(target.locator('.action.is-done')).toHaveCount(0)
})

test('mark all complete archives every active chat and shows no tick', async ({ page }) => {
  await openPanel(page)
  const ticks: number[] = []
  await page.exposeFunction('tickSeen', () => ticks.push(1))
  await page.evaluate(() => {
    const seen = new MutationObserver(() => {
      if (document.querySelector('.action.is-done')) (window as unknown as { tickSeen: () => void }).tickSeen()
    })
    seen.observe(document.getElementById('list')!, { subtree: true, attributes: true, attributeFilter: ['class'] })
  })
  const marks: string[] = []
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === '/api/mark') marks.push(new URL(request.url()).search)
  })
  await expect(groupTitle(page, 'Active')).toBeVisible()
  await page.getByRole('button', { name: 'Mark all complete' }).click()

  await expect(groupTitle(page, 'Active')).toHaveCount(0)
  expect(ticks).toHaveLength(0)
  // Only the last mark waits for the list read after it.
  expect(marks.length).toBeGreaterThan(1)
  expect(marks).toEqual([...marks.slice(0, -1).map(() => '?read=later'), ''])
})

const RESUME = "cd '/Users/you/Code/agnostic-ai' && claude --resume active-2"
const notice = (page: Page) => page.getByRole('region', { name: 'Why it did not open' })

const noticeCard = (page: Page) => page.locator('#notice')

/** An error notice has a red border and a warning icon, and is read out as an alert that starts with what it is about. */
async function expectErrorNotice(page: Page, label: string) {
  await expect(noticeCard(page)).toHaveAttribute('data-tone', 'error')
  await expect(noticeCard(page)).toHaveCSS('box-shadow', ALERT_RED)
  await expect(noticeCard(page).locator('.tone-icon')).toBeVisible()
  await expect(noticeCard(page).getByRole('alert')).toContainText(label)
  await expect(noticeCard(page).getByRole('status')).toHaveCount(0)
}

/** An info notice keeps the neutral card: no red, no icon, and it waits its turn to be read. */
async function expectInfoNotice(page: Page, label: string) {
  await expect(noticeCard(page)).toHaveAttribute('data-tone', 'info')
  await expect(noticeCard(page)).not.toHaveCSS('box-shadow', ALERT_RED)
  await expect(noticeCard(page).locator('.tone-icon')).toBeHidden()
  await expect(noticeCard(page).getByRole('status')).toContainText(label)
  await expect(noticeCard(page).getByRole('alert')).toHaveCount(0)
}

async function openFailing(page: Page, fixture: string) {
  await openPanel(page, fixture)
  await clickRow(row(page, 'Plan the sync dry run'))
  await expect(notice(page)).toBeVisible()
}

test('a failed open keeps its reason on screen, with no copy button when the server sent no command', async ({ page }) => {
  await openFailing(page, 'open-failure')
  await expect(notice(page)).toContainText('Codex runs in an app that cannot be brought forward. Open it from the Codex app.')
  await expect(notice(page).getByRole('button', { name: 'Copy resume command' })).toHaveCount(0)
  await expectErrorNotice(page, 'Why it did not open')
  await expect(selected(page)).toContainText('Plan the sync dry run')
  // The toast this replaces was gone after 3.2 seconds.
  await page.waitForTimeout(3_500)
  await expect(notice(page)).toBeVisible()
  // The panel hides when it loses focus; showing it again keeps the notice.
  expect((await page.request.post('/api/panel/show')).ok()).toBe(true)
  await expect(notice(page)).toBeVisible()
  // Only the return from the failed open keeps its row highlighted.
  await expect(selected(page)).toHaveCount(0)

  const opens: string[] = []
  page.on('request', (request) => {
    if (request.url().endsWith('/api/open')) opens.push(request.url())
  })
  await notice(page).getByRole('button', { name: 'Dismiss' }).press('Enter')
  await expect(notice(page)).toBeHidden()
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
  expect(opens).toEqual([])
})

type PanelCalls = Window & { panelCalls: string[] }

for (const timing of ['immediate', 'late']) {
  test(`a guessed Codex tab leaves the list closed until reopened (${timing})`, async ({ page }) => {
    const title = 'Migrate the billing tables'
    const message = 'Switched to the only matching Codex tab in Ghostty. The session could not be confirmed.'
    let settled = false
    await page.addInitScript(() => {
      const calls: string[] = []
      const panel = window as unknown as PanelCalls
      panel.panelCalls = calls
      const fetchFirst = window.fetch
      window.fetch = (input, init) => {
        const path = String(input)
        if (path.startsWith('/api/panel/')) calls.push(path)
        return fetchFirst(input, init)
      }
    })
    await page.route('**/api/open', (route) => timing === 'late'
      ? route.fulfill({ status: 202, json: { pending: true, message: 'Still opening.' } })
      : route.fulfill({ json: { opened: true, guessed: true, message } }))
    await page.route('**/api/open/late', (route) => settled
      ? route.fulfill({ json: { id: 1, title, guessed: true, message } })
      : route.fulfill({ status: 204 }))
    const initialRead = page.waitForResponse((response) => response.url().endsWith('/api/open/late'))
    await openPanel(page, 'needs-reasons')
    await initialRead

    const lateRead = timing === 'late' ? page.waitForResponse((response) => response.url().endsWith('/api/open/late')) : undefined
    await clickRow(row(page, title))
    if (lateRead) {
      await lateRead
      settled = true
      expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
    }

    // The preview keeps the hidden window's document available. Wait for the notice before checking its calls.
    await expect(noticeCard(page)).toContainText(message)
    expect(await page.evaluate(() => (window as unknown as PanelCalls).panelCalls)).toEqual(['/api/panel/hide'])

    await showAgain(page)
    await expectInfoNotice(page, 'Possible Codex tab')
    await expect(noticeCard(page)).toContainText(message)
  })
}

test('an open the server is slow to answer hides the list and shows no failure', async ({ page }) => {
  await openPanel(page, 'slow-open')
  const answer = page.waitForResponse((response) => response.url().endsWith('/api/open'))
  await clickRow(row(page, 'Plan the sync dry run'))
  expect((await answer).status()).toBe(202)
  // Nothing on screen marks an answer the panel ignored, so give it time to wrongly come back.
  await page.waitForTimeout(300)

  const calls = await calledPaths(page)
  expect(calls).toContain('/api/panel/hide')
  expect(calls).not.toContain('/api/panel/show')
  await expect(notice(page)).toBeHidden()
})

const LATE_RESUME = "cd '/Users/you/Code/agnostic-ai' && claude --resume done-2"

/** Opens "Tidy the old branches", which the companion answers as still opening. */
async function openSlowly(page: Page) {
  await openArchived(page, 'late-open-failure')
  const answer = page.waitForResponse((response) => response.url().endsWith('/api/open'))
  // The panel asks once for a late failure after it handled the answer, so later reads are its own.
  const handled = page.waitForResponse((response) => response.url().endsWith('/api/open/late'))
  await clickRow(row(page, 'Tidy the old branches'))
  expect((await answer).status()).toBe(202)
  await handled
}

/** Ends the open answered as still opening, with the fixture's late failure. */
async function settleLateOpen(page: Page) {
  expect(await (await page.request.post('/dev/settle-late-opens')).json()).toEqual({ settled: 1 })
}

/** Shows the list again, as a click on the circle does, and waits for the panel to ask for a late failure. */
async function showAgain(page: Page) {
  const asked = page.waitForResponse((response) => response.url().endsWith('/api/open/late'))
  expect((await page.request.post('/api/panel/show')).ok()).toBe(true)
  await asked
}

async function expectLateFailure(page: Page) {
  await expect(notice(page)).toContainText('Tidy the old branches: macOS blocked opening Terminal.')
  await expect(notice(page)).toContainText(LATE_RESUME)
  await expect(notice(page).getByRole('button', { name: 'Copy resume command' })).toBeVisible()
  await expectErrorNotice(page, 'Why it did not open')
}

test('a late open failure that lands while the list shows appears at once', async ({ page }) => {
  await openSlowly(page)
  await showAgain(page)
  await expect(notice(page)).toBeHidden()

  await settleLateOpen(page)
  await expectLateFailure(page)
  expect(await calledPaths(page)).toContain('/api/panel/show')
})

test('a late open failure shows after the page reloaded during the wait', async ({ page }) => {
  await openSlowly(page)
  await page.reload()
  await expect(page.locator('#list .row, #list > .empty').first()).toBeVisible()
  await settleLateOpen(page)

  await showAgain(page)
  await expectLateFailure(page)
})

test('a late open failure shows with a search typed', async ({ page }) => {
  await openSlowly(page)
  await page.getByLabel('Search every conversation').fill('branches')
  await expect(rows(page)).toHaveCount(1)
  await settleLateOpen(page)

  await showAgain(page)
  await expectLateFailure(page)
})

test('a late open failure survives the list opening through the send shortcut', async ({ page }) => {
  await openSlowly(page)
  await settleLateOpen(page)
  await expectLateFailure(page)

  await pressSendShortcut(page)
  await expect(pickBanner(page)).toBeVisible()
  await expectLateFailure(page)
})

test('a send made while an open was still opening does not drop its late failure', async ({ page }) => {
  await openSlowly(page)
  await page.keyboard.press('Meta+Shift+KeyV')
  await expect(pickBanner(page)).toBeVisible()
  const sent = page.waitForResponse((response) => response.url().endsWith('/api/send'))
  await page.keyboard.press('Enter')
  expect((await sent).ok()).toBe(true)
  await settleLateOpen(page)

  await showAgain(page)
  await expectLateFailure(page)
})

test('a notice shown and dismissed while an open was still opening does not drop its late failure', async ({ page }) => {
  await openArchived(page, 'held-late-open-failure')
  const answer = page.waitForResponse((response) => response.url().endsWith('/api/open'))
  await clickRow(row(page, 'Tidy the old branches'))
  await expect.poll(async () => (await calledPaths(page)).includes('/api/open')).toBe(true)
  await row(page, 'Bump the Go version').click({ button: 'right' })
  await deleteItem(page).click()
  await expectErrorNotice(page, 'Why it cannot be deleted')
  expect(await (await page.request.post('/dev/release-opens')).json()).toEqual({ released: 1 })
  expect((await answer).status()).toBe(202)
  await noticeCard(page).getByRole('button', { name: 'Dismiss' }).click()
  await expect(noticeCard(page)).toBeHidden()

  await settleLateOpen(page)
  await expectLateFailure(page)
})

type HeldOpens = Window & { releaseOpens: () => void; inboxesHandled: number }

/** Holds the page's view of each /api/open answer until releaseOpens, and counts the inbox events the page handled. */
function holdOpenAnswers() {
  const held: (() => void)[] = []
  const page = window as unknown as HeldOpens
  page.releaseOpens = () => held.splice(0).forEach((release) => release())
  page.inboxesHandled = 0
  const fetchFirst = window.fetch
  window.fetch = async (input, init) => {
    const response = await fetchFirst(input, init)
    if (String(input).endsWith('/api/open')) await new Promise<void>((resolve) => held.push(resolve))
    return response
  }
  const listen = EventSource.prototype.addEventListener
  EventSource.prototype.addEventListener = function (this: EventSource, type: string, listener: EventListener, options?: boolean | AddEventListenerOptions) {
    if (type !== 'message') return listen.call(this, type, listener, options)
    listen.call(this, type, (event: Event) => {
      listener.call(this, event)
      if (JSON.parse((event as MessageEvent).data).name === 'inbox') page.inboxesHandled += 1
    }, options)
  } as typeof listen
}

test('a late open failure that lands before the panel read its open\'s answer still shows', async ({ page }) => {
  await page.addInitScript(holdOpenAnswers)
  await openArchived(page, 'late-open-failure')
  const answer = page.waitForResponse((response) => response.url().endsWith('/api/open'))
  await clickRow(row(page, 'Tidy the old branches'))
  expect((await answer).status()).toBe(202)
  const handled = await page.evaluate(() => (window as unknown as HeldOpens).inboxesHandled)

  await settleLateOpen(page)
  await page.waitForFunction((before) => (window as unknown as HeldOpens).inboxesHandled > before, handled)
  await page.evaluate(() => (window as unknown as HeldOpens).releaseOpens())
  await expectLateFailure(page)
})

test('a dismissed late open failure stays gone', async ({ page }) => {
  await openSlowly(page)
  await settleLateOpen(page)
  await expectLateFailure(page)

  const dismissed = page.waitForResponse((response) => response.url().endsWith('/api/open/late/dismiss'))
  await notice(page).getByRole('button', { name: 'Dismiss' }).click()
  expect((await dismissed).status()).toBe(204)
  await showAgain(page)
  await page.waitForTimeout(300)
  await expect(noticeCard(page)).toBeHidden()
  expect((await page.request.get('/api/open/late')).status()).toBe(204)
})

test('a newer open drops a late open failure', async ({ page }) => {
  await openSlowly(page)
  await settleLateOpen(page)
  await expectLateFailure(page)

  const answer = page.waitForResponse((response) => response.url().endsWith('/api/open'))
  await clickRow(row(page, 'Sketch the pricing page'))
  expect((await answer).status()).toBe(202)
  await expect(noticeCard(page)).toBeHidden()
  expect((await page.request.get('/api/open/late')).status()).toBe(204)
  await showAgain(page)
  await page.waitForTimeout(300)
  await expect(noticeCard(page)).toBeHidden()
})

test('a newer notice wins while it shows, and the late open failure follows once it is dismissed', async ({ page }) => {
  await openSlowly(page)
  await row(page, 'Bump the Go version').click({ button: 'right' })
  await deleteItem(page).click()
  await expectErrorNotice(page, 'Why it cannot be deleted')
  await settleLateOpen(page)

  await showAgain(page)
  // Nothing on screen marks a failure the panel held back, so give it time to wrongly show one.
  await page.waitForTimeout(300)
  await expectErrorNotice(page, 'Why it cannot be deleted')
  await expect(noticeCard(page)).not.toContainText('macOS blocked opening Terminal.')

  await noticeCard(page).getByRole('button', { name: 'Dismiss' }).click()
  await expectLateFailure(page)
})

test('the next open replaces the notice', async ({ page }) => {
  await openFailing(page, 'resume-failure')
  await expect(notice(page)).toContainText(RESUME)

  expect((await page.request.post('/dev/fixture', { data: { name: 'open-failure' } })).ok()).toBe(true)
  await clickRow(row(page, 'Fix the login redirect'))
  await expect(notice(page)).toContainText('Codex runs in an app that cannot be brought forward.')
  await expect(notice(page).getByRole('button', { name: 'Copy resume command' })).toHaveCount(0)

  expect((await page.request.post('/dev/fixture', { data: { name: 'mixed' } })).ok()).toBe(true)
  await clickRow(row(page, 'Fix the login redirect'))
  await expect(notice(page)).toBeHidden()
})

test('a held failed open that answers after a newer open leaves the newer notice alone', async ({ page }) => {
  await openPanel(page, 'held-open-failure')
  const heldAnswer = page.waitForResponse((response) => response.url().endsWith('/api/open') && response.request().postDataJSON().id === 'active-2')
  await clickRow(row(page, 'Plan the sync dry run'))
  // The preview holds this open under its fixture before the switch below.
  await expect.poll(async () => (await (await page.request.get('/dev/calls')).json()).some((call: { path: string }) => call.path === '/api/open')).toBe(true)

  expect((await page.request.post('/api/panel/show')).ok()).toBe(true)
  expect((await page.request.post('/dev/fixture', { data: { name: 'open-failure' } })).ok()).toBe(true)
  await clickRow(row(page, 'Fix the login redirect'))
  await expect(notice(page)).toContainText('Codex runs in an app that cannot be brought forward.')

  expect(await (await page.request.post('/dev/release-opens')).json()).toEqual({ released: 1 })
  expect((await (await heldAnswer).json()).command).toBe(RESUME)
  // Nothing on screen marks an answer the panel ignored, so give it time to wrongly show one.
  await page.waitForTimeout(300)
  await expect(notice(page)).toContainText('Codex runs in an app that cannot be brought forward.')
  await expect(notice(page)).not.toContainText(RESUME)
  await expect(notice(page).getByRole('button', { name: 'Copy resume command' })).toHaveCount(0)
})

for (const [title, id, archived] of [
  ['Draft the release notes', 'reply-1'],
  ['Refactor the search index', 'work-1'],
  ['Bump the Go version', 'done-3', true],
  ['Write the onboarding guide', 'cloud-1'],
] as const) {
  test(`Copy session ID copies the exact row ID for ${title}`, async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    if (archived) await openArchived(page)
    else await openPanel(page)
    const chat = row(page, title)
    const item = page.getByRole('menuitem', { name: 'Copy session ID' })
    const menu = page.getByRole('menu', { name: 'Conversation' })
    await chat.click({ button: 'right' })
    await expect(item).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(menu).toBeHidden()
    await chat.click({ button: 'right' })
    await item.press('Enter')

    await expect(menu).toBeHidden()
    await expect(page.locator('#toast[role=status]')).toHaveText('Session ID copied.')
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(id)
    expect((await calledPaths(page)).filter((path) => path === '/api/mark' || path === '/api/open')).toEqual([])
  })
}

test('Copy session ID shows an error when the clipboard refuses', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: () => Promise.reject(new Error('Write permission denied.')) } })
  })
  await openPanel(page)
  await row(page, 'Draft the release notes').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Copy session ID' }).click()

  await expect(page.getByRole('menu', { name: 'Conversation' })).toBeHidden()
  await expect(page.locator('#toast[data-tone=error]')).toHaveText('Could not copy the session ID.')
  expect((await calledPaths(page)).filter((path) => path === '/api/mark' || path === '/api/open')).toEqual([])
})

test('copies the Claude Code cloud resume command without opening or marking the chat', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await openPanel(page, 'shared')
  const item = page.getByRole('menuitem', { name: 'Copy resume command' })
  await row(page, 'Write the onboarding guide').click({ button: 'right' })
  await item.press('Enter')

  await expect(page.getByRole('menu', { name: 'Conversation' })).toBeHidden()
  await expect(page.locator('#toast[role=status]')).toHaveText('Resume command copied. Paste it in a terminal.')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('claude --teleport session_cloud-3')
  expect((await calledPaths(page)).filter((path) => path === '/api/mark' || path === '/api/open')).toEqual([])

  await row(page, 'Review the payment retries').click({ button: 'right' })
  await expect(item).toBeHidden()
  await expect(page.getByRole('menuitem', { name: 'Open on claude.ai' })).toBeVisible()
})

const mailboxTarget = '0199a2b4-5c1e-7d30-9f2a-3b6c8d1e4f50'
const mailboxThread = (page: Page) => page.getByRole('region', { name: 'Thread with Draft the tests' })
const mailboxSummary = (page: Page) => page.getByRole('button', { name: 'Open thread with Draft the tests', exact: true })

const mailboxSend = (page: Page) => page.getByRole('button', { name: /^Send( to .+)?$/ })
const mailboxTo = (page: Page) => page.getByRole('combobox', { name: 'To', exact: true })
const mailboxType = (page: Page) => page.getByRole('combobox', { name: 'Type', exact: true })
const mailboxTargetLabel = 'Draft the tests · Codex · agnostic-ai'

async function chooseMailboxTarget(page: Page) {
  await mailboxTo(page).selectOption({ label: mailboxTargetLabel })
}

async function openThreadMore(thread: Locator) {
  const more = thread.locator('.mailbox-more')
  await expect(more.locator('summary')).toBeVisible()
  if (await more.getAttribute('open') === null) await more.locator('summary').click()
}

async function threadControl(thread: Locator, action: string) {
  const control = thread.locator('[data-mailbox-control="' + action + '"]')
  await expect(control).toHaveCount(1)
  if (!await control.isVisible()) await openThreadMore(thread)
  return control
}

async function composeMailbox(page: Page, sender = 'Review the parser') {
  await row(page, sender).click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Message another session…' }).click()
  await expect(page.getByRole('form', { name: 'Message another session' })).toBeVisible()
}

async function askMailbox(page: Page, text = 'Is the parser ready?') {
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await mailboxType(page).selectOption('question')
  await page.getByLabel('Message', { exact: true }).fill(text)
  await mailboxSend(page).click()
  await expect(mailboxSummary(page)).toBeVisible()
}

async function replyInMailbox(page: Page, text: string) {
  await (await threadControl(mailboxThread(page), 'reply')).click()
  await page.getByLabel('Message', { exact: true }).fill(text)
  await mailboxSend(page).click()
}

test('Escape keeps a mailbox draft for the same sender until it is sent', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await mailboxType(page).selectOption('question')
  const message = 'Is the parser ready?\nCan I start the tests?'
  await page.getByLabel('Message', { exact: true }).fill(message)
  await page.keyboard.press('Escape')

  await composeMailbox(page, 'Draft the tests')
  await expect(mailboxType(page)).toHaveValue('handoff')
  await expect(page.getByLabel('Note (optional)')).toHaveValue('')
  await page.keyboard.press('Escape')

  await composeMailbox(page)
  await expect(page.locator('#toast')).toHaveText('Draft restored.')
  await expect(mailboxType(page)).toHaveValue('question')
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
  await expect(page.getByLabel('Message', { exact: true })).toHaveValue(message)
  await mailboxSend(page).click()
  await expect(mailboxSummary(page)).toBeVisible()
  await composeMailbox(page)
  await expect(mailboxType(page)).toHaveValue('handoff')
  await expect(page.getByLabel('Note (optional)')).toHaveValue('')
})

test('Cancel keeps a mailbox reply separate from a new message by the same sender', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  await mailboxSummary(page).click()
  await (await threadControl(mailboxThread(page), 'reply')).click()
  await mailboxType(page).selectOption('finding')
  await page.getByLabel('Message', { exact: true }).fill('The parser drops the final line.')
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await page.keyboard.press('Escape')

  await composeMailbox(page)
  await expect(mailboxType(page)).toHaveValue('handoff')
  await expect(page.getByLabel('Note (optional)')).toHaveValue('')
  await page.keyboard.press('Escape')
  await mailboxSummary(page).click()
  await (await threadControl(mailboxThread(page), 'reply')).click()
  await expect(mailboxType(page)).toHaveValue('finding')
  await expect(page.getByLabel('Message', { exact: true })).toHaveValue('The parser drops the final line.')
})

test('sends a question to a pasted session ID and shows the thread under both sessions', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await expect(page.locator('.mailbox-summary')).toHaveCount(0)
  const send = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await composeMailbox(page)
  await page.getByRole('button', { name: 'Enter an ID instead' }).click()
  await page.getByLabel('Session ID', { exact: true }).fill(mailboxTarget)
  await expect(page.locator('#mailbox-target-status')).toHaveText('Found: Draft the tests · Codex.')
  await mailboxType(page).selectOption('question')
  await page.getByLabel('Message', { exact: true }).fill('Is the parser ready?')
  await page.getByRole('button', { name: 'Send to Draft the tests' }).click()
  expect((await send).postDataJSON()).toMatchObject({ to: { tool: 'codex', id: mailboxTarget }, type: 'question', body: 'Is the parser ready?' })
  await expect(page.locator('#toast')).toHaveText('Message waiting in the thread with Draft the tests.')
  await expect(mailboxSummary(page)).toContainText('Question sent to Draft the tests')
  await expect(page.getByRole('button', { name: 'Open thread with Review the parser', exact: true })).toContainText('Automatic delivery could not be checked.')
  await mailboxSummary(page).press('Enter')
  await expect(mailboxThread(page)).toContainText('Review the parser · Question · Waiting for delivery')
  await expect(mailboxThread(page)).toContainText('Is the parser ready?')
  expect((await calledPaths(page)).filter((path) => ['/api/open', '/api/mark', '/api/panel/hide', '/api/mailbox/stage'].includes(path))).toEqual([])
})

async function waitingDeliverySetup(page: Page, setup: string, recipientLive?: boolean) {
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    const data = await response.json()
    for (const conversation of data.view.conversations) {
      for (const thread of conversation.threads ?? []) {
        if (thread.waitingMessage) Object.assign(thread.waitingMessage, { setup, recipientLive })
      }
    }
    await route.fulfill({ response, json: data })
  })
}

for (const [setup, next, canPaste] of [
  ['auto', 'Automatic delivery is configured. Type a prompt in Draft the tests.', false],
  ['off', 'Automatic delivery is off.', true],
  ['trust', 'Open /hooks in Codex and trust the mailbox hooks', false],
  ['disabled', 'Open /hooks in Codex and enable the mailbox hooks', false],
  ['unknown', 'Automatic delivery could not be checked.', true],
] as const) {
  test(`both mailbox rows and the thread explain waiting delivery (${setup})`, async ({ page }) => {
    await waitingDeliverySetup(page, setup)
    await openPanel(page, 'mailbox')
    await askMailbox(page)
    const sender = mailboxSummary(page)
    const receiver = page.getByRole('button', { name: 'Open thread with Review the parser', exact: true })
    await expect(sender).toContainText('Question sent to Draft the tests')
    await expect(receiver).toContainText('Question from Review the parser')
    for (const summary of [sender, receiver]) {
      await expect(summary).toContainText(next)
      const paste = summary.locator('..').getByRole('button', { name: 'Paste into chat', exact: true })
      await expect(paste).toHaveCount(canPaste ? 1 : 0)
    }

    await sender.focus()
    if (canPaste) {
      await page.keyboard.press('Tab')
      await expect(sender.locator('..').getByRole('button', { name: 'Paste into chat', exact: true })).toBeFocused()
      await page.keyboard.press('Shift+Tab')
      await expect(sender).toBeFocused()
    }
    await page.keyboard.press('Space')
    const thread = mailboxThread(page)
    await expect(thread.locator('#mailbox-details-meta')).toContainText('Question from Review the parser to Draft the tests.')
    await expect(thread.locator('#mailbox-details-meta')).toContainText(next)
    expect((await calledPaths(page)).filter((path) => ['/api/open', '/api/panel/hide', '/api/mailbox/stage'].includes(path))).toEqual([])
    if (setup === 'off') {
      await expect(thread).toContainText('builtins: [mailbox]')
      const docs = page.waitForRequest((request) => request.url().endsWith('/api/docs'))
      await thread.getByRole('button', { name: 'Turn on automatic delivery' }).click()
      expect((await docs).postDataJSON()).toEqual({ path: '/docs/mailbox/#deliver-with-the-next-prompt' })
    }
  })
}

test('a row pastes the waiting message without opening its thread', async ({ page }) => {
  await waitingDeliverySetup(page, 'off')
  await openPanel(page, 'mailbox-handoff')
  await askMailbox(page)
  const paste = mailboxSummary(page).locator('..').getByRole('button', { name: 'Paste into chat', exact: true })
  const staged = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/stage'))
  await paste.click()
  expect((await staged).postDataJSON()).toEqual({ thread: expect.any(String), n: 1, how: 'type' })
  await expect(paste).toHaveCount(0)
  await expect(mailboxThread(page)).toBeHidden()
  expect((await calledPaths(page)).filter((path) => ['/api/open', '/api/panel/hide', '/api/mailbox/stage'].includes(path)))
    .toEqual(['/api/mailbox/stage', '/api/panel/hide'])
})

test('a stopped receiver offers Copy message from either row and the thread', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await waitingDeliverySetup(page, 'off', false)
  await openPanel(page, 'mailbox')
  await askMailbox(page, 'Run the CSV tests after resuming.')

  const sender = mailboxSummary(page)
  const receiver = page.getByRole('button', { name: 'Open thread with Review the parser', exact: true })
  for (const summary of [sender, receiver]) {
    await expect(summary).toContainText('Copy the message to paste after you resume Draft the tests.')
    await expect(summary.locator('..').getByRole('button', { name: 'Copy message', exact: true })).toBeVisible()
    await expect(summary.locator('..').getByRole('button', { name: 'Paste into chat', exact: true })).toHaveCount(0)
  }
  await sender.press('Enter')
  const thread = mailboxThread(page)
  await expect(thread.locator('#mailbox-details-meta')).toContainText('Copy the message to paste after you resume Draft the tests.')
  await expect(thread.getByRole('button', { name: 'Copy message', exact: true })).toBeVisible()
  await expect(thread.locator('[data-mailbox-control^="type-"]')).toHaveCount(0)
  await thread.getByRole('button', { name: 'Hide thread card' }).click()

  const copy = sender.locator('..').getByRole('button', { name: 'Copy message', exact: true })
  await copy.press('Enter')
  await expect(copy).toHaveCount(0)
  await expect(sender).toBeFocused()
  await expect(page.locator('#toast')).toContainText('copied')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('Run the CSV tests after resuming.')
  expect((await calledPaths(page)).filter((path) => ['/api/open', '/api/panel/hide'].includes(path))).toEqual([])
})

test('thread delivery controls use each message receiver when messages go both ways', async ({ page }) => {
  await waitingDeliverySetup(page, 'off', true)
  await page.route('**/api/mailbox/threads?*', async (route) => {
    const response = await route.fetch()
    const data = await response.json()
    for (const thread of data.threads) {
      const [message] = thread.messages
      thread.messages.push({ ...message, n: 2, from: { ...message.to, by: 'human' }, to: message.from })
    }
    await route.fulfill({ response, json: data })
  })
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  await mailboxSummary(page).click()

  const thread = mailboxThread(page)
  await expect(thread.locator('#mailbox-thread-actions > .mailbox-send')).toHaveAttribute('data-mailbox-control', 'type-1')
  await expect(await threadControl(thread, 'copy-2')).toBeVisible()
  await expect(thread.locator('[data-mailbox-control="type-2"]')).toHaveCount(0)
})

test('delayed row Copy preserves focus on another thread control', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await waitingDeliverySetup(page, 'off', false)
  let allowConfirm = () => {}
  const blocked = new Promise<void>((resolve) => { allowConfirm = resolve })
  await page.route('**/api/mailbox/stage', async (route) => {
    if (route.request().postDataJSON().confirm) await blocked
    await route.continue()
  })
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  const copy = mailboxSummary(page).locator('..').getByRole('button', { name: 'Copy message', exact: true })
  const other = page.getByRole('button', { name: 'Open thread with Review the parser', exact: true })
  const confirming = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/stage') && request.postDataJSON().confirm === true)
  try {
    await copy.press('Enter')
    await confirming
    await other.focus()
  } finally {
    allowConfirm()
  }
  await expect(copy).toHaveCount(0)
  await expect(other).toBeFocused()
})

test('the thread describes and pastes the first queued message after another is queued again', async ({ page }) => {
  await waitingDeliverySetup(page, 'auto')
  await openPanel(page, 'mailbox-queue-order')
  await expect(mailboxSummary(page)).toContainText('Finding from Draft the tests')
  await expect(mailboxSummary(page).locator('..').getByRole('button', { name: 'Paste into chat' })).toHaveCount(0)
  await mailboxSummary(page).click()
  const thread = mailboxThread(page)
  const primary = thread.locator('#mailbox-thread-actions > .mailbox-send')
  await expect(primary).toHaveAttribute('data-mailbox-control', 'type-2')
  await expect(thread.locator('#mailbox-details-meta')).toContainText('Message 2. Finding from Draft the tests to Review the parser.')
  await expect(thread.locator('#mailbox-details-meta')).toContainText('Automatic delivery is configured. Type a prompt in Review the parser.')
  const staged = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/stage'))
  await primary.click()
  expect((await staged).postDataJSON()).toEqual({ thread: expect.any(String), n: 2, how: 'type' })
})

test('chooses a mailbox target from a row without opening it and keeps the message keyboard usable', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toContainText('Review the parser')
  await page.keyboard.press('Shift+F10')
  for (let step = 0; step < 4; step += 1) await page.keyboard.press('ArrowDown')
  await expect(page.getByRole('menuitem', { name: 'Message another session…' })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(row(page, 'Draft the tests')).toHaveClass(/is-mailbox-receivable/)
  await expect(row(page, 'Review the parser').locator('.mailbox-tag')).toHaveText('From')
  await clickRow(row(page, 'Draft the tests'))
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
  await expect(row(page, 'Draft the tests').locator('.mailbox-tag')).toHaveText('To')
  await expect(page.getByRole('button', { name: 'Send to Draft the tests' })).toBeFocused()
  await mailboxType(page).selectOption('finding')
  const field = page.getByLabel('Message', { exact: true })
  await field.fill('First finding')
  await field.press('End')
  await field.press('Enter')
  await field.press('ArrowUp')
  await expect(field).toHaveValue('First finding\n')
  await mailboxSend(page).press('Enter')
  await expect(mailboxSummary(page)).toContainText('Finding')
  const calls = await calledPaths(page)
  expect(calls).not.toContain('/api/open')
  expect(calls).not.toContain('/api/mark')
})

test('a mailbox refusal shows its guard, reason and next step and keeps the draft', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await composeMailbox(page)
  await page.getByRole('button', { name: 'Enter an ID instead' }).click()
  await page.getByLabel('Session ID', { exact: true }).fill('4e8b1c2d-9a3f-4b6e-8c7d-1f2a3b4c5d6e')
  await expect(page.locator('#mailbox-target-status')).toHaveText('No session in the list has this ID. It may not be loaded yet.')
  await expect(page.locator('#mailbox-arrival')).toBeHidden()
  await mailboxType(page).selectOption('question')
  await page.getByLabel('Message', { exact: true }).fill('Still here')
  await page.getByRole('button', { name: 'Send', exact: true }).click()
  await expect(page.locator('#toast[data-tone=error]')).toContainText('guard: unknown-session')
  await expect(page.locator('#toast')).toContainText('Choose a local session')
  await expect(page.getByLabel('Message', { exact: true })).toHaveValue('Still here')
  await expect(page.locator('.mailbox-summary')).toHaveCount(0)
})

test('names both ends of a new message and sends the chosen tool and ID', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await composeMailbox(page)
  const form = page.getByRole('form', { name: 'Message another session' })
  await expect(page.locator('#mailbox-from')).toHaveText('Review the parser · Claude Code')
  await expect(mailboxTo(page)).toHaveValue('')
  await expect(mailboxSend(page)).toHaveText('Send')
  await expect(mailboxSend(page)).toBeDisabled()
  await expect(form).toContainText("Hand this session's task to the other session.")
  await expect(page.locator('#mailbox-arrival')).toBeHidden()
  await chooseMailboxTarget(page)
  await expect(form).toContainText("Hand this session's task to Draft the tests.")
  await expect(page.locator('#mailbox-arrival')).toHaveText('This waits in the thread. With the mailbox built-in on, Draft the tests gets it with its next prompt, after its current work.')
  await page.getByRole('combobox', { name: 'Type', exact: true }).selectOption('finding')
  await expect(form).toContainText('Tell Draft the tests what you found. It can reply or close the thread.')
  await page.getByLabel('Message', { exact: true }).fill('The parser is ready.')
  const send = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await page.getByRole('button', { name: 'Send to Draft the tests' }).click()
  expect((await send).postDataJSON()).toMatchObject({ to: { tool: 'codex', id: mailboxTarget }, type: 'finding' })
  await expect(page.locator('#toast')).toHaveText('Message waiting in the thread with Draft the tests.')
  await expect(row(page, 'Draft the tests')).not.toHaveClass(/is-mailbox-receivable/)
  await expect(page.locator('.mailbox-tag')).toHaveCount(0)
})

test('the chosen mailbox receiver stays chosen when the list refreshes, even after it leaves the list', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await page.request.post('/dev/fixture', { data: { name: 'mailbox-handoff' } })
  await expect(mailboxTo(page).locator('option')).toHaveCount(3)
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
  await page.request.post('/dev/fixture', { data: { name: 'mailbox-alone' } })
  await expect(row(page, 'Draft the tests')).toHaveCount(0)
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
  await expect(mailboxTo(page)).toBeEnabled()
  await mailboxType(page).selectOption('question')
  await page.getByLabel('Message', { exact: true }).fill('Still there?')
  const send = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await page.getByRole('button', { name: 'Send to Draft the tests' }).click()
  expect((await send).postDataJSON()).toMatchObject({ to: { tool: 'codex', id: mailboxTarget } })
})

test('groups mailbox receivers, says when an archived one gets the message and checks a typed ID', async ({ page }) => {
  await openPanel(page, 'mailbox-receivers')
  await composeMailbox(page)
  const groups = await mailboxTo(page).locator('optgroup').evaluateAll((boxes) =>
    boxes.map((box) => [(box as HTMLOptGroupElement).label, [...box.querySelectorAll('option')].map((option) => option.textContent)]))
  expect(groups).toEqual([
    ['Working', ['Draft the tests · Codex · agnostic-ai']],
    ['Active', ['Draft the docs · Claude Code · agnostic-ai']],
    ['Archived · gets it when resumed', ['Handle the conflict · Codex · agnostic-ai']],
  ])
  await mailboxTo(page).selectOption({ label: 'Handle the conflict · Codex · agnostic-ai' })
  await expect(page.locator('#mailbox-arrival')).toHaveText('This waits in the thread. With the mailbox built-in on, Handle the conflict gets it when it is resumed.')

  await page.getByRole('button', { name: 'Enter an ID instead' }).click()
  const id = page.getByLabel('Session ID', { exact: true })
  const status = page.locator('#mailbox-target-status')
  await id.fill(mailboxTarget)
  await expect(status).toHaveText('Two sessions use this ID. Choose from the list.')
  await expect(mailboxSend(page)).toBeDisabled()
  await id.fill(mailboxSource)
  await expect(status).toHaveText('That is the sending session.')
  await expect(mailboxSend(page)).toBeDisabled()
  await id.fill(mailboxThird)
  await expect(status).toHaveText('Found: Handle the conflict · Codex.')
  await expect(page.getByRole('button', { name: 'Send to Handle the conflict' })).toBeEnabled()
  await page.getByRole('button', { name: 'Choose from the list' }).click()
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxThird}`)
})

test('with nobody to message the receiver list is empty and an ID can still be typed', async ({ page }) => {
  await openPanel(page, 'mailbox-alone')
  await composeMailbox(page)
  await expect(mailboxTo(page)).toBeDisabled()
  await expect(mailboxTo(page)).toContainText('No other local Claude Code or Codex sessions')
  await expect(page.getByRole('form', { name: 'Message another session' })).toContainText('Start another session, or enter an ID.')
  await expect(mailboxSend(page)).toHaveText('Send')
  await expect(mailboxSend(page)).toBeDisabled()
  await page.getByRole('button', { name: 'Enter an ID instead' }).click()
  await page.getByLabel('Session ID', { exact: true }).fill(mailboxTarget)
  await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeEnabled()
})

test('a mailbox reply names the other session and offers no receiver choice', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  await mailboxSummary(page).click()
  await (await threadControl(mailboxThread(page), 'reply')).click()
  const form = page.getByRole('form', { name: 'Reply to Draft the tests' })
  await expect(form).toBeVisible()
  await expect(page.locator('#mailbox-to-name')).toHaveText('Draft the tests · Codex · agnostic-ai')
  await expect(mailboxTo(page)).toBeHidden()
  await expect(mailboxType(page)).toHaveValue('question')
  await expect(page.getByRole('button', { name: 'Enter an ID instead' })).toBeHidden()
  await expect(row(page, 'Draft the tests')).not.toHaveClass(/is-mailbox-receivable/)
  await expect(page.locator('#mailbox-arrival')).toContainText('Draft the tests gets it with its next prompt, after its current work.')
  await expect(page.getByRole('button', { name: 'Send to Draft the tests' })).toBeEnabled()
})

test('pause refuses a mailbox reply in one click and resume allows the draft', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  await mailboxSummary(page).click()
  await (await threadControl(mailboxThread(page), 'pause')).click()
  await expect(mailboxThread(page).getByRole('button', { name: 'Resume thread' })).toBeVisible()
  await replyInMailbox(page, 'Wait for me.')
  await expect(page.locator('#toast[data-tone=error]')).toContainText('guard: paused')
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(mailboxThread(page)).toContainText('Refused (guard: paused)')
  await (await threadControl(mailboxThread(page), 'resume')).click()
  await expect(mailboxThread(page).getByRole('button', { name: 'Paste into chat' })).toBeVisible()
  await replyInMailbox(page, 'Ready now.')
  await expect(mailboxThread(page)).toContainText('Ready now.')
  await expect(mailboxSummary(page)).not.toContainText('of 8 messages')
})

test('a thread prioritizes pasteable messages while automatic delivery holds a reservation', async ({ page }) => {
  await waitingDeliverySetup(page, 'auto')
  const reset = await page.request.post('/dev/fixture', { data: { name: 'mailbox' } })
  expect(reset.ok()).toBe(true)
  await page.clock.install({ time: NOW })
  await page.goto('/panel.html')
  await askMailbox(page)

  await page.route('**/api/mailbox/threads?*', async (route) => {
    const response = await route.fetch()
    const data = await response.json()
    for (const thread of data.threads) {
      const [message] = thread.messages
      thread.messages = [
        { ...message, state: 'reserved', reservedAt: NOW.toISOString() },
        { ...message, n: 2, body: 'A later message.' },
      ]
    }
    await route.fulfill({ response, json: data })
  })
  await mailboxSummary(page).click()
  const thread = mailboxThread(page)
  const primary = thread.locator('#mailbox-thread-actions > .mailbox-send')
  await expect(primary).toHaveAttribute('data-mailbox-control', 'type-2')
  await expect(thread.locator('#mailbox-details-meta')).toContainText('Automatic delivery could not be checked.')
  await expect(thread.locator('[data-mailbox-control="type-1"]')).toHaveCount(0)
  await page.clock.fastForward('01:01')
  await expect(primary).toHaveAttribute('data-mailbox-control', 'type-1')
  await expect(thread.locator('#mailbox-details-meta')).toContainText('Automatic delivery could not be checked.')
})

test('Tab reaches the mailbox history so the keyboard can scroll through older messages', async ({ page }) => {
  await openPanel(page, 'mailbox-cap')
  await mailboxSummary(page).press('Enter')
  const thread = mailboxThread(page)
  await expect(thread.getByText('Parser question 8')).toBeVisible()
  await thread.getByRole('button', { name: 'Hide thread card' }).press('Tab')
  const messages = thread.getByRole('region', { name: 'Messages', exact: true })
  await expect(messages).toBeFocused()
  await expect(messages).toHaveCSS('outline-width', '2px')
  await page.keyboard.press('End')
  await expect(thread.getByText('Parser question 8')).toBeInViewport()
  await page.keyboard.press('Home')
  await expect(thread.getByText('Parser question 1')).toBeInViewport()
})

test('the message after the mailbox cap is refused, and Allow 8 more raises the cap', async ({ page }) => {
  await openPanel(page, 'mailbox-cap')
  await expect(mailboxSummary(page)).toContainText('Open it to allow more.')
  await mailboxSummary(page).click()
  await expect(mailboxThread(page)).toContainText('Choose Allow 8 more to reply.')
  await replyInMailbox(page, 'One more?')
  await expect(page.locator('#toast[data-tone=error]')).toContainText('guard: cap')
  await expect(page.locator('#toast')).toContainText('raise the limit')
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(mailboxThread(page)).toContainText('Refused (guard: cap)')
  await (await threadControl(mailboxThread(page), 'raise-cap')).click()
  await expect(mailboxThread(page).getByText(/reached its .* limit/)).toBeHidden()
  await replyInMailbox(page, 'One more.')
  await expect(mailboxThread(page)).toContainText('One more.')
})

test('closing a capped mailbox accepts one done notice and drains it on copy', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await openPanel(page, 'mailbox-cap')
  await mailboxSummary(page).click()
  await (await threadControl(mailboxThread(page), 'close')).click()
  await expect(mailboxSummary(page)).toContainText('Automatic delivery could not be checked.')
  await (await threadControl(mailboxThread(page), 'copy-9')).click()
  await expect(mailboxSummary(page)).toContainText('Done · This thread has ended.')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('"type":"done"')
})

test('stop confirms and cancels waiting mailbox messages', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  await mailboxSummary(page).click()
  const thread = mailboxThread(page)
  const paste = thread.getByRole('button', { name: 'Paste into chat' })
  await expect(paste).toHaveClass(/mailbox-send/)
  await expect(thread.getByRole('button')).toHaveCount(2)
  await expect(thread.locator('.mailbox-more > summary')).toBeVisible()
  await expect(thread.getByRole('button', { name: 'Hide thread card' })).toHaveAttribute('title', 'Hides this card and leaves the thread running.')
  await paste.focus()
  await page.keyboard.press('Tab')
  const more = thread.locator('.mailbox-more > summary')
  await expect(more).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(thread.getByRole('button', { name: 'Finish thread' })).toHaveAttribute('title', /final done message/)
  await expect(thread.getByRole('button', { name: 'Cancel thread…', exact: true })).toHaveAttribute('title', /cancels waiting messages/)
  for (const button of ['Reply', 'Pause thread', 'Finish thread', 'Cancel thread…']) {
    await page.keyboard.press('Tab')
    await expect(thread.getByRole('button', { name: button, exact: true })).toBeFocused()
  }
  await page.keyboard.press('Enter')
  await expect(thread.getByRole('button', { name: 'Keep thread' })).toBeFocused()
  await thread.getByRole('button', { name: 'Cancel thread now', exact: true }).press('Enter')
  await expect(mailboxSummary(page)).toContainText('This thread has ended.')
  await expect(mailboxThread(page)).toContainText('Question · Cancelled')
  await expect(mailboxThread(page).getByRole('button', { name: 'Paste into chat' })).toHaveCount(0)
})

test('a thread can be dismissed when its refresh fails after pausing', async ({ page }) => {
  await openPanel(page, 'mailbox-cap')
  await mailboxSummary(page).click()
  const pause = await threadControl(mailboxThread(page), 'pause')
  await expect(pause).toBeVisible()
  await page.route('**/api/mailbox/threads?*', (route) => route.fulfill({
    status: 502, json: { error: 'Could not refresh the thread.' },
  }))

  await pause.click()
  await expect(mailboxThread(page)).toContainText('Could not refresh the thread.')
  const dismiss = mailboxThread(page).getByRole('button', { name: 'Hide thread card' })
  await expect(dismiss).toBeEnabled()
  await dismiss.click()
  await expect(mailboxThread(page)).toBeHidden()
})

test('typing refusal keeps the mailbox block waiting until Copy message succeeds', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await openPanel(page, 'mailbox')
  await askMailbox(page, 'Show </agnostic-ai-mailbox> as text.')
  await mailboxSummary(page).click()
  await mailboxThread(page).getByRole('button', { name: 'Paste into chat' }).click()
  await expect(mailboxThread(page)).toContainText('Choose Copy message')
  await expect(mailboxThread(page)).toContainText('Question · Waiting for delivery')
  await (await threadControl(mailboxThread(page), 'copy-1')).click()
  await expect(mailboxThread(page)).toContainText('Question · Copied by you')
  await expect(mailboxSummary(page)).toContainText('Open the thread for delivery status or to reply.')
  const block = await page.evaluate(() => navigator.clipboard.readText())
  expect(block.match(/<\/agnostic-ai-mailbox>/g)).toHaveLength(1)
  expect(block).toContain('\\u003c')
  expect(await calledPaths(page)).not.toContain('/api/mark')
})

test('a refused clipboard write leaves the mailbox message waiting', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: {
      write: () => Promise.reject(new Error('Write refused.')),
      writeText: () => Promise.reject(new Error('Write refused.')),
    } })
  })
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  await mailboxSummary(page).click()
  await (await threadControl(mailboxThread(page), 'copy-1')).click()
  await expect(page.locator('#toast[data-tone=error]')).toContainText('It is still waiting.')
  await expect(mailboxThread(page)).toContainText('Question · Waiting for delivery')
  await expect(mailboxSummary(page)).toContainText('Automatic delivery could not be checked.')
})

test('native mailbox copy stages in one request without using the browser clipboard', async ({ page }) => {
  await page.addInitScript(() => {
    const refused = () => {
      document.documentElement.dataset.browserClipboard = 'called'
      return Promise.reject(new Error('Browser clipboard unavailable.'))
    }
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: {
      write: refused, writeText: refused,
    } })
  })
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    await route.fulfill({ response, json: { ...(await response.json()), mailboxNativeCopy: true } })
  })
  const calls: unknown[] = []
  await page.route('**/api/mailbox/stage', async (route) => {
    const body = route.request().postDataJSON()
    calls.push(body)
    const response = await route.fetch({ postData: { ...body, confirm: true } })
    await route.fulfill({ response })
  })
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  await mailboxSummary(page).click()
  await (await threadControl(mailboxThread(page), 'copy-1')).click()
  await expect(mailboxThread(page)).toContainText('Question · Copied by you')
  await expect(page.locator('html')).not.toHaveAttribute('data-browser-clipboard', 'called')
  expect(calls).toEqual([{ thread: expect.any(String), n: 1, how: 'copy' }])
})

test('a mailbox typing receipt failure warns that text was already typed', async ({ page }) => {
  await page.route('**/api/mailbox/stage', (route) => route.fulfill({ json: {
    staged: false, typed: true, message: 'The text was typed. Check that session before trying again.',
  } }))
  await openPanel(page, 'mailbox')
  await askMailbox(page)
  await mailboxSummary(page).click()
  await mailboxThread(page).getByRole('button', { name: 'Paste into chat' }).click()
  await expect(mailboxThread(page)).toContainText('The text was typed. Check that session before trying again.')
  await expect(mailboxThread(page)).not.toContainText('Choose Copy message')
  await expect(mailboxThread(page)).toContainText('Question · Waiting for delivery')
})

test('an unreadable mailbox thread leaves the rest of the list available', async ({ page }) => {
  await openPanel(page, 'mailbox-warning')
  await expect(page.getByText('One mailbox thread could not be read.')).toBeVisible()
  await expect(row(page, 'Review the parser')).toBeVisible()
})

const reviewCommit = '1'.repeat(40)
const reviewBase = '2'.repeat(40)
const reviewWorktree = '/Users/you/Code/agnostic-ai'

async function chooseReviewRequest(page: Page) {
  await page.getByRole('combobox', { name: 'Type', exact: true }).selectOption('review_request')
  await expect(page.getByLabel('Base branch or commit')).toBeVisible()
}

test('a mailbox review request has no message field and carries only the previewed refs', async ({ page }) => {
  await openPanel(page, 'mailbox-review')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await page.getByLabel('Note (optional)', { exact: true }).fill('My earlier opinion must stay in the draft.')
  await chooseReviewRequest(page)
  await expect(page.getByLabel('Message', { exact: true })).toBeHidden()
  await expect(page.getByLabel('Base branch or commit')).toHaveValue(reviewBase)

  const preview = page.getByRole('group', { name: 'Resolved review' })
  await expect(preview).toContainText(reviewWorktree)
  await expect(preview).toContainText(reviewCommit)
  await expect(preview).toContainText(reviewBase)
  await expect(preview).toContainText('2 changed paths')
  await expect(preview).toContainText('2 uncommitted files are outside this review.')
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await mailboxSend(page).press('Enter')
  const request = (await sent).postDataJSON()
  expect(request).not.toHaveProperty('body')
  expect(request.refs).toEqual({ worktree: reviewWorktree, commit: reviewCommit, base: reviewBase })
  await expect(mailboxSummary(page)).toContainText('Review request')
  await mailboxSummary(page).click()
  await expect(mailboxThread(page)).toContainText(reviewCommit)
  await expect(mailboxThread(page)).toContainText('2 changed paths')
})

test('a mailbox review compares models across tools and leaves missing models unknown', async ({ page }) => {
  await openPanel(page, 'mailbox-review')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await chooseReviewRequest(page)
  await page.getByLabel('Sending model (optional)').fill('Model A')
  const comparison = page.getByRole('status').filter({ hasText: /Sending: Model A/ })
  await expect(comparison).toContainText('Reviewing: model unknown')
  await expect(comparison).not.toContainText('same model')
  await page.getByLabel('Reviewing model (optional)').fill('model a')
  await expect(comparison).toContainText('Both sessions state the same model.')
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await mailboxSend(page).click()
  expect((await sent).postDataJSON().models).toEqual({ from: 'Model A', to: 'model a' })
  await mailboxSummary(page).click()
  await expect(mailboxThread(page)).toContainText('Both sessions state the same model.')
})

test('restoring a review draft rechecks its references and keeps its typed recipient and model', async ({ page }) => {
  await openPanel(page, 'mailbox-review')
  await composeMailbox(page)
  await page.getByRole('button', { name: 'Enter an ID instead' }).click()
  const recipient = page.getByLabel('Session ID', { exact: true })
  await recipient.fill(mailboxTarget)
  await chooseReviewRequest(page)
  await expect(page.getByLabel('Base branch or commit')).toHaveValue(reviewBase)
  const model = page.getByLabel('Reviewing model (optional)')
  await model.fill('Model B')
  await page.keyboard.press('Escape')

  const reread = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/refs'))
  await composeMailbox(page)
  expect((await reread).postDataJSON().base).toBe(reviewBase)
  await expect(recipient).toHaveValue(mailboxTarget)
  await expect(model).toHaveValue('Model B')
  await expect(mailboxSend(page)).toBeEnabled()
})

test('a mailbox review without a default base asks for an explicit base before sending', async ({ page }) => {
  await openPanel(page, 'mailbox-review-no-base')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await chooseReviewRequest(page)
  const base = page.getByLabel('Base branch or commit')
  const send = mailboxSend(page)
  await expect(base).toHaveValue('')
  await expect(page.getByText(/guard: refs.*Name a base/)).toBeVisible()
  await expect(send).toBeDisabled()
  await base.fill('main')
  await expect(page.getByRole('group', { name: 'Resolved review' })).toContainText(reviewBase)
  await expect(send).toBeEnabled()
})

test('a mailbox review keeps its fields stable until a delayed send refusal returns', async ({ page }) => {
  let refuse!: () => void
  const refusal = new Promise<void>((resolve) => { refuse = resolve })
  await page.route('**/api/mailbox/send', async (route) => {
    await refusal
    await route.fulfill({ status: 422, json: { guard: 'refs', error: 'The pinned references are unavailable.' } })
  })
  await openPanel(page, 'mailbox-review')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await chooseReviewRequest(page)
  const base = page.getByLabel('Base branch or commit')
  const send = mailboxSend(page)
  await expect(base).toHaveValue(reviewBase)
  const requested = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await send.click()
  await requested
  try {
    await expect(base).toBeDisabled()
    await expect(page.getByRole('combobox', { name: 'Type', exact: true })).toBeDisabled()
    await expect(page.getByLabel('Reviewing model (optional)')).toBeDisabled()
  } finally {
    refuse()
  }
  await expect(page.getByText(/guard: refs.*The pinned references are unavailable/)).toBeVisible()
  await expect(base).toBeEnabled()
  await expect(base).toHaveValue(reviewBase)
  await expect(send).toBeEnabled()
})

test('a previous mailbox send cannot enable a new draft before its refs resolve', async ({ page }) => {
  await openPanel(page, 'mailbox-review')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await chooseReviewRequest(page)
  await expect(page.getByLabel('Base branch or commit')).toHaveValue(reviewBase)

  let releaseList!: () => void
  const heldList = new Promise<void>((resolve) => { releaseList = resolve })
  await page.route('**/api/inbox', async (route) => {
    await heldList
    await route.continue()
  })
  await mailboxSend(page).click()
  await expect(page.getByRole('form', { name: 'Message another session' })).toBeHidden()
  await composeMailbox(page)
  await chooseMailboxTarget(page)

  let releaseRefs!: () => void
  const heldRefs = new Promise<void>((resolve) => { releaseRefs = resolve })
  await page.route('**/api/mailbox/refs', async (route) => {
    await heldRefs
    await route.continue()
  })
  try {
    await chooseReviewRequest(page)
    await expect(mailboxSend(page)).toBeDisabled()
    releaseList()
    await expect(mailboxSummary(page)).toBeVisible()
    await expect(mailboxSend(page)).toBeDisabled()
  } finally {
    releaseList()
    releaseRefs()
  }
  await expect(mailboxSend(page)).toBeEnabled()
})

test('a late mailbox refs response cannot replace a newer preview', async ({ page }) => {
  let requestArrived!: () => void
  const slowRequest = new Promise<void>((resolve) => { requestArrived = resolve })
  let release!: () => void
  const slowResponse = new Promise<void>((resolve) => { release = resolve })
  await page.route('**/api/mailbox/refs', async (route) => {
    const { base } = route.request().postDataJSON()
    if (base === 'slow') {
      requestArrived()
      await slowResponse
      await route.fulfill({ json: { worktree: '/old-worktree', commit: '4'.repeat(40), base: '5'.repeat(40), paths: [], uncommitted: 0 } })
      return
    }
    if (base === 'fresh') {
      await route.fulfill({ json: { worktree: '/new-worktree', commit: '6'.repeat(40), base: '7'.repeat(40), paths: [], uncommitted: 0 } })
      return
    }
    await route.continue()
  })
  await openPanel(page, 'mailbox-review')
  await composeMailbox(page)
  await chooseReviewRequest(page)
  const base = page.getByLabel('Base branch or commit')
  await expect(base).toHaveValue(reviewBase)
  const canceled = page.waitForEvent('requestfailed', (request) =>
    request.url().endsWith('/api/mailbox/refs') && request.postDataJSON().base === 'slow',
  )
  await base.fill('slow')
  await slowRequest
  await expect(mailboxSend(page)).toBeDisabled()
  await base.fill('fresh')
  await canceled
  const preview = page.getByRole('group', { name: 'Resolved review' })
  await expect(preview).toContainText('/new-worktree')
  release()
  await expect(preview).not.toContainText('/old-worktree')
})

const handoffWorktree = '/Users/you/Code/agnostic-ai'
const handoffPath = 'internal/mailbox/handoff.go'
const mailboxSource = '84fc6d21-820c-4c88-9729-ff8ee40de1f3'
const mailboxThird = 'e50eac57-0dcd-4089-bd24-6c95d4171790'

const fileClaims = (page: Page) => page.getByRole('region', { name: /^Files? claim/ })
const claimsButton = (page: Page) => page.getByRole('button', { name: /^File claims/ })
const CLAIM_HELP = 'A file claim notes which session works on which paths. It does not block edits.'
const receiverThread = (page: Page) => page.getByRole('region', { name: 'Thread with Review the parser' })

const claimedFilesDetails = (page: Page) => page.getByText('Also give claimed files (optional)', { exact: true })

test('expanding claimed files keeps the mailbox actions and conversation list in the panel', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await claimedFilesDetails(page).press('Enter')

  const cancel = page.getByRole('button', { name: 'Cancel', exact: true })
  await expect(mailboxSend(page)).toBeInViewport({ ratio: 1 })
  await expect(cancel).toBeInViewport({ ratio: 1 })
  await expect(row(page, 'Review the parser')).toBeInViewport({ ratio: 1 })

  await cancel.press('Tab')
  await expect(mailboxSend(page)).toBeFocused()
  expect(await page.locator('#card').evaluate((card) => card.scrollTop)).toBe(0)
})

test('a new mailbox handoff sends only the receiver and shows the saved note', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await openPanel(page, 'mailbox-handoff')
  let worktreeLookups = 0
  await page.route(`**/api/mailbox/claims?tool=claude&id=${mailboxSource}`, (route) => {
    worktreeLookups++
    return route.continue()
  })
  await composeMailbox(page)
  const composer = page.getByRole('form', { name: 'Message another session' })
  await expect(mailboxType(page)).toHaveValue('handoff')
  await expect(composer.getByRole('textbox', { name: 'Note (optional)', exact: true })).toHaveValue('')
  await expect(composer.getByLabel('Worktree', { exact: true })).toBeHidden()
  await expect(claimedFilesDetails(page)).toBeVisible()
  await chooseMailboxTarget(page)
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await mailboxSend(page).click()
  expect((await sent).postDataJSON()).toEqual({
    from: { tool: 'claude', id: mailboxSource }, to: { tool: 'codex', id: mailboxTarget }, type: 'handoff',
  })
  await expect(page.locator('#toast')).toHaveText('Handoff waiting for Draft the tests, with the note feat-mailbox.md.')
  expect(worktreeLookups).toBe(0)
  const claimList = await page.request.get('/api/mailbox/claims')
  expect((await claimList.json()).claims).toEqual([])
  await page.getByRole('button', { name: 'Open thread with Review the parser', exact: true }).click()
  await expect(receiverThread(page)).toContainText('Handoff · Waiting for delivery')
  const thread = receiverThread(page)
  await expect(thread.getByText(handoffWorktree, { exact: true })).toBeHidden()
  await thread.getByText('Handoff details', { exact: true }).click()
  await expect(thread.getByText(handoffWorktree, { exact: true })).toBeVisible()
  await expect(thread).toContainText('feat/mailbox')
  const hash = thread.getByText(reviewCommit.slice(0, 7), { exact: true })
  await expect(hash).toHaveAttribute('title', reviewCommit)
  await expect(hash).toHaveCSS('white-space', 'nowrap')
  await (await threadControl(thread, 'copy-commit-1')).click()
  await expect(thread.getByRole('status')).toHaveText('Full commit hash copied.')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(reviewCommit)
  await expect(receiverThread(page).getByText(`${handoffWorktree}/app`, { exact: true })).toBeVisible()
  await expect(receiverThread(page)).toContainText(`${handoffWorktree}/app/.agnostic-ai/local/handoffs/feat-mailbox.md`)
  await expect(receiverThread(page).getByRole('button', { name: 'Accept files', exact: true })).toHaveCount(0)
})

test('a handoff without a saved note skips the note row', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await mailboxSend(page).click()
  await mailboxSummary(page).click()
  const thread = mailboxThread(page)
  await thread.getByText('Handoff details', { exact: true }).click()
  await expect(thread.getByText('Commit', { exact: true })).toBeVisible()
  await expect(thread.getByText('Note', { exact: true })).toHaveCount(0)
})

test('a handoff excludes paths when their disclosure is closed', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await claimedFilesDetails(page).click()
  const composer = page.getByRole('form', { name: 'Message another session' })
  await composer.getByLabel('Paths, one per line').fill(handoffPath)
  await mailboxType(page).selectOption('question')
  await mailboxType(page).selectOption('handoff')
  await expect(composer.getByLabel('Paths, one per line')).toBeHidden()
  await claimedFilesDetails(page).click()
  await expect(composer.getByLabel('Paths, one per line')).toHaveValue('')
  await composer.getByLabel('Paths, one per line').fill(handoffPath)
  await claimedFilesDetails(page).click()
  await expect(composer.getByLabel('Paths, one per line')).toBeHidden()

  const sent = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await mailboxSend(page).click()
  expect((await sent).postDataJSON()).toEqual({
    from: { tool: 'claude', id: mailboxSource }, to: { tool: 'codex', id: mailboxTarget }, type: 'handoff',
  })
})

type Point = { x: number, y: number }
const handoffPreview = (page: Page) => page.locator('.handoff-preview')
const HANDOFF_CALLS = ['/api/mailbox/send', '/api/open', '/api/mark']

async function middleOf(target: Locator): Promise<Point> {
  const box = await target.boundingBox()
  expect(box).not.toBeNull()
  return { x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 }
}

/** Presses on `from`, moves past the drag distance, then onto `to`; releases unless told to hold. */
async function dragRow(page: Page, from: Locator | Point, to: Locator | Point, { release = true } = {}) {
  const start = 'x' in from ? from : await middleOf(from)
  await page.mouse.move(start.x, start.y)
  await page.mouse.down()
  await page.mouse.move(start.x + 12, start.y + 6, { steps: 4 })
  const end = 'x' in to ? to : await middleOf(to.locator('.meta'))
  await page.mouse.move(end.x, end.y, { steps: 8 })
  if (release) await page.mouse.up()
}

/** The handoff calls made since the fixture was chosen: a drop alone must make none. */
async function handoffCalls(page: Page) {
  return (await calledPaths(page)).filter((path) => HANDOFF_CALLS.includes(path))
}

async function expectListUntouched(page: Page) {
  await expect(page.getByRole('form', { name: 'Message another session' })).toBeHidden()
  await expect(handoffPreview(page)).toBeHidden()
  await expect(page.locator('.row.is-mailbox-receivable, .row.is-mailbox-from, .row.is-mailbox-to')).toHaveCount(0)
  await expect(page.locator('.mailbox-tag')).toHaveCount(0)
  await expect(page.locator('#card')).not.toHaveClass(/is-handing-off/)
}

test('dragging a session onto another opens the handoff form with both ends chosen and sends nothing', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await dragRow(page, row(page, 'Review the parser').locator('.meta'), row(page, 'Draft the tests'), { release: false })
  await expect(handoffPreview(page)).toHaveText(`Hand off to ${mailboxTargetLabel}`)
  await expect(row(page, 'Review the parser')).toHaveClass(/is-mailbox-from/)
  await expect(row(page, 'Draft the tests')).toHaveClass(/is-mailbox-receivable/)
  await expect(row(page, 'Draft the tests')).toHaveClass(/is-mailbox-to/)
  await page.mouse.up()

  await expect(page.getByRole('form', { name: 'Message another session' })).toBeVisible()
  await expect(handoffPreview(page)).toBeHidden()
  await expect(page.locator('#mailbox-from')).toHaveText('Review the parser · Claude Code')
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
  await expect(mailboxTo(page).locator('option:checked')).toHaveText(mailboxTargetLabel)
  await expect(mailboxType(page)).toHaveValue('handoff')
  await expect(page.getByRole('button', { name: 'Send to Draft the tests' })).toBeFocused()
  await expect(row(page, 'Review the parser').locator('.mailbox-tag')).toHaveText('From')
  await expect(row(page, 'Draft the tests').locator('.mailbox-tag')).toHaveText('To')
  expect(await handoffCalls(page)).toEqual([])
})

test('a dropped handoff keeps the dismissed draft on cancel and clears it after sending', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await composeMailbox(page)
  await claimedFilesDetails(page).click()
  const paths = page.getByRole('form', { name: 'Message another session' }).getByLabel('Paths, one per line')
  await paths.fill(handoffPath)
  await page.keyboard.press('Escape')

  await dragRow(page, row(page, 'Review the parser').locator('.meta'), row(page, 'Draft the tests'))
  await expect(paths).toBeHidden()
  await page.keyboard.press('Escape')
  await composeMailbox(page)
  await expect(paths).toBeVisible()
  await expect(paths).toHaveValue(handoffPath)
  await expect(mailboxTo(page)).toHaveValue('')
  await page.keyboard.press('Escape')

  await dragRow(page, row(page, 'Review the parser').locator('.meta'), row(page, 'Draft the tests'))
  await mailboxSend(page).click()
  await expect(mailboxSummary(page)).toBeVisible()
  await composeMailbox(page)
  await expect(paths).toBeHidden()
  await claimedFilesDetails(page).click()
  await expect(paths).toHaveValue('')
})

test('a dropped handoff sends once on Send, with the note, and nothing on Cancel', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await dragRow(page, row(page, 'Review the parser').locator('.meta'), row(page, 'Draft the tests'))
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expectListUntouched(page)
  expect(await handoffCalls(page)).toEqual([])

  await dragRow(page, row(page, 'Review the parser').locator('.meta'), row(page, 'Draft the tests'))
  const composer = page.getByRole('form', { name: 'Message another session' })
  await composer.getByRole('textbox', { name: 'Note (optional)', exact: true }).fill('Finish the parser tests.')
  await claimedFilesDetails(page).click()
  await expect(composer.getByLabel('Paths, one per line')).toBeVisible()
  await claimedFilesDetails(page).click()
  await expect(composer.getByLabel('Paths, one per line')).toBeHidden()
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await mailboxSend(page).click()
  expect((await sent).postDataJSON()).toEqual({
    from: { tool: 'claude', id: mailboxSource }, to: { tool: 'codex', id: mailboxTarget }, type: 'handoff', body: 'Finish the parser tests.',
  })
  await expect(page.locator('#toast')).toHaveText('Handoff waiting for Draft the tests, with the note feat-mailbox.md.')
  expect(await handoffCalls(page)).toEqual(['/api/mailbox/send'])
})

test('a drag dropped on itself, outside the list, or after Escape opens and sends nothing', async ({ page }) => {
  await openPanel(page, 'mailbox')
  const source = row(page, 'Review the parser')

  await dragRow(page, source.locator('.meta'), source, { release: false })
  await expect(handoffPreview(page)).toBeHidden()
  await page.mouse.up()
  await expectListUntouched(page)

  await dragRow(page, source.locator('.meta'), await middleOf(page.getByLabel('Search every conversation')))
  await expectListUntouched(page)

  await dragRow(page, source.locator('.meta'), row(page, 'Draft the tests'), { release: false })
  await expect(handoffPreview(page)).toBeVisible()
  await page.keyboard.down('Escape')
  await expectListUntouched(page)
  await page.keyboard.down('Escape')
  await page.keyboard.up('Escape')
  await page.mouse.up()
  await expectListUntouched(page)
  await expect(page.getByLabel('Search every conversation')).toBeVisible()
  expect(await calledPaths(page)).not.toContain('/api/panel/hide')
  expect(await handoffCalls(page)).toEqual([])

  await composeMailbox(page)
  await expect(page.locator('#mailbox-from')).toHaveText('Review the parser · Claude Code')
})

test('a drag from the name or a row button starts no rename and fires no button', async ({ page }) => {
  await openPanel(page, 'mailbox')
  const source = row(page, 'Review the parser')
  await dragRow(page, source.locator('.title'), row(page, 'Draft the tests'))
  await expect(page.locator('.rename')).toHaveCount(0)
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()

  await source.hover()
  await dragRow(page, completeButton(source), await middleOf(page.getByLabel('Search every conversation')))
  await expectListUntouched(page)
  expect(await handoffCalls(page)).toEqual([])
})

test('only a mailbox session drags, and a drop goes to the exact tool and ID', async ({ page }) => {
  await openPanel(page, 'mailbox-receivers')
  await dragRow(page, row(page, 'Ask in the cloud').locator('.meta'), row(page, 'Draft the tests'), { release: false })
  await expect(page.locator('#card')).not.toHaveClass(/is-handing-off/)
  await expect(handoffPreview(page)).toBeHidden()
  await page.mouse.up()
  await expectListUntouched(page)

  await dragRow(page, row(page, 'Review the parser').locator('.meta'), row(page, 'Ask in the cloud'), { release: false })
  await expect(row(page, 'Ask in the cloud')).not.toHaveClass(/is-mailbox-receivable/)
  await expect(handoffPreview(page)).toBeHidden()
  await page.mouse.up()
  await expectListUntouched(page)
  expect(await handoffCalls(page)).toEqual([])

  await dragRow(page, row(page, 'Review the parser').locator('.meta'), row(page, 'Draft the docs'))
  await expect(mailboxTo(page)).toHaveValue(`claude:${mailboxTarget}`)
  await expect(page.getByRole('button', { name: 'Send to Draft the docs' })).toBeFocused()
})

test('a drag refreshes its preview and refuses a receiver that leaves the list', async ({ page }) => {
  await openPanel(page, 'mailbox')
  const target = row(page, 'Draft the tests')
  await dragRow(page, row(page, 'Review the parser').locator('.meta'), target, { release: false })
  await expect(handoffPreview(page)).toHaveText(`Hand off to ${mailboxTargetLabel}`)

  const renamed = await page.request.post('/api/rename', { data: { tool: 'codex', id: mailboxTarget, title: 'Update the tests' } })
  expect(renamed.ok()).toBe(true)
  await expect(handoffPreview(page)).toHaveText('Hand off to Update the tests · Codex · agnostic-ai')

  expect((await page.request.post('/dev/fixture', { data: { name: 'mailbox-alone' } })).ok()).toBe(true)
  await expect(handoffPreview(page)).toBeHidden()
  await expect(target).toHaveCount(1)
  await expect(target).not.toHaveClass(/is-mailbox-receivable|is-mailbox-to/)
  await page.mouse.up()
  await expectListUntouched(page)
  await expect(target).toHaveCount(0)
})

test('a drag cancels when its sender leaves the list', async ({ page }) => {
  await openPanel(page, 'mailbox')
  const source = row(page, 'Draft the tests')
  const target = row(page, 'Review the parser')
  await dragRow(page, source.locator('.meta'), target, { release: false })
  await expect(handoffPreview(page)).toBeVisible()
  await expect(target).toHaveClass(/is-mailbox-receivable/)

  expect((await page.request.post('/dev/fixture', { data: { name: 'mailbox-alone' } })).ok()).toBe(true)
  await expectListUntouched(page)
  await page.keyboard.press('Escape')
  await page.mouse.up()

  await expectListUntouched(page)
  await expect(source).toHaveCount(0)
  expect(await calledPaths(page)).not.toContain('/api/panel/hide')
  expect(await handoffCalls(page)).toEqual([])
})

test('a file or text dropped from another app opens no form and makes no call', async ({ page }) => {
  await openPanel(page, 'mailbox')
  const dropped = await page.evaluateHandle(() => {
    const data = new DataTransfer()
    data.setData('text/plain', 'Review the parser')
    data.items.add(new File(['notes'], 'notes.md', { type: 'text/markdown' }))
    return data
  })
  for (const kind of ['dragenter', 'dragover', 'drop']) await row(page, 'Draft the tests').dispatchEvent(kind, { dataTransfer: dropped })
  await expectListUntouched(page)
  expect(await handoffCalls(page)).toEqual([])
})

test('a pressed row cancels the browser drag, and a press that barely moves still opens the row', async ({ page }) => {
  await openPanel(page, 'mailbox')
  const start = await middleOf(row(page, 'Review the parser').locator('.meta'))
  await page.mouse.move(start.x, start.y)
  await page.mouse.down()
  const nativeDrag = await row(page, 'Review the parser').locator('.meta').evaluate((node) => {
    const event = new DragEvent('dragstart', { bubbles: true, cancelable: true })
    node.dispatchEvent(event)
    return event.defaultPrevented
  })
  expect(nativeDrag).toBe(true)
  await page.mouse.move(start.x + 2, start.y + 1)
  const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await page.mouse.up()
  expect((await opened).postDataJSON()).toMatchObject({ tool: 'claude', id: mailboxSource })
  await expectListUntouched(page)
})

test('a held request keeps its text selectable on a row that drags', async ({ page }) => {
  await openPanel(page, 'companion-approve')
  const text = row(page, 'Clean the build folder').locator('.held-text').first()
  const box = (await text.boundingBox())!
  await page.mouse.move(box.x + 2, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.move(box.x + box.width - 2, box.y + box.height / 2, { steps: 8 })
  await expect(page.locator('#card')).not.toHaveClass(/is-handing-off/)
  await page.mouse.up()
  expect(await page.evaluate(() => getSelection()?.toString() ?? '')).not.toBe('')
  await expectListUntouched(page)
})

test('F2 during a drag starts no rename, and the drop still opens the form', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await dragRow(page, row(page, 'Review the parser').locator('.meta'), row(page, 'Draft the tests'), { release: false })
  await expect(handoffPreview(page)).toBeVisible()
  await page.keyboard.press('F2')
  await expect(page.locator('.rename')).toHaveCount(0)
  await page.mouse.up()
  await expect(page.locator('.rename')).toHaveCount(0)
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
})

test('a list scrolled under a still pointer moves the drop target, and a drag keeps the scroll', async ({ page }) => {
  await openPanel(page, 'many')
  const list = page.locator('#list')
  await list.hover()
  await page.mouse.wheel(0, 200)
  await expect.poll(() => list.evaluate((node) => node.scrollTop)).toBeGreaterThan(0)
  const draggable = list.locator('.row').filter({ visible: true }).filter({ hasText: /Claude Code|Codex/ })
  const top = (await list.boundingBox())!.y + 40
  const points: Point[] = []
  for (let at = 0; points.length < 3; at += 1) {
    const point = await middleOf(draggable.nth(at).locator('.meta'))
    if (point.y > top) points.push(point)
  }
  const point = points[2]
  await dragRow(page, points[0], point, { release: false })
  await expect(page.locator('#card')).toHaveClass(/is-handing-off/)
  const first = await page.evaluate(({ x, y }) => (document.elementFromPoint(x, y)?.closest('.row') as HTMLElement | null)?.dataset.key, point)
  await list.evaluate((node) => { node.scrollTop += 240 })
  await expect.poll(() => page.evaluate(({ x, y }) => {
    const under = document.elementFromPoint(x, y)?.closest('.row') as HTMLElement | null
    const marked = document.querySelector<HTMLElement>('.row.is-mailbox-to')?.dataset.key ?? null
    const expected = under?.classList.contains('is-mailbox-receivable') ? under.dataset.key : null
    return { under: under?.dataset.key, matches: marked === expected }
  }, point)).toEqual({ under: expect.not.stringMatching(`^${first}$`), matches: true })
  const scrolled = await list.evaluate((node) => node.scrollTop)
  await page.keyboard.press('Escape')
  await page.mouse.up()
  await expectListUntouched(page)
  expect(await list.evaluate((node) => node.scrollTop)).toBe(scrolled)
})

async function offerHandoff(page: Page) {
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await claimedFilesDetails(page).click()
  const composer = page.getByRole('form', { name: 'Message another session' })
  await expect(composer.getByLabel('Worktree', { exact: true })).toHaveValue(handoffWorktree)
  await composer.getByLabel('Paths, one per line').fill(handoffPath)
  await page.getByLabel('Note (optional)', { exact: true }).fill('Please finish the handoff implementation.')
  await page.getByRole('button', { name: 'Claim these paths' }).click()
  await expect(page.locator('#toast')).toContainText('Paths claimed.')
  await mailboxSend(page).click()
  await expect(mailboxSummary(page)).toContainText('Handoff')
}

test('a mailbox handoff uses the Git root when the sending session is in a subdirectory', async ({ page }) => {
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    const envelope = await response.json()
    const source = envelope.view.conversations.find(({ id }: { id: string }) => id === mailboxSource)
    source.folder = `${handoffWorktree}/internal/mailbox`
    await route.fulfill({ response, json: envelope })
  })
  await page.route(`**/api/mailbox/claims?tool=claude&id=${mailboxSource}`, (route) =>
    route.fulfill({ json: { worktree: handoffWorktree, claims: [], conflicts: [] } }))
  await openPanel(page, 'mailbox-handoff')
  await composeMailbox(page)
  await claimedFilesDetails(page).click()
  const composer = page.getByRole('form', { name: 'Message another session' })
  await expect(composer.getByLabel('Worktree', { exact: true })).toHaveValue(handoffWorktree)
  await composer.getByLabel('Paths, one per line').fill(handoffPath)
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/claim'))
  const claim = composer.getByRole('button', { name: 'Claim these paths' })
  await claim.click()
  expect((await sent).postDataJSON()).toMatchObject({ worktree: handoffWorktree, paths: [handoffPath] })
  await expect(page.locator('#toast')).toHaveText('Paths claimed.')
  await expect(claim).toBeEnabled()
})

test('an explicit mailbox handoff worktree wins over a pending lookup', async ({ page }) => {
  let release!: () => void
  const held = new Promise<void>((resolve) => { release = resolve })
  const endpoint = `**/api/mailbox/claims?tool=claude&id=${mailboxSource}`
  await page.route(endpoint, async (route) => {
    await held
    await route.fulfill({ json: { worktree: '/late-worktree', claims: [], conflicts: [] } })
  })
  await openPanel(page, 'mailbox-handoff')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  const started = page.waitForRequest((request) => request.url().includes('/api/mailbox/claims?'))
  const type = mailboxType(page)
  await claimedFilesDetails(page).press('Enter')
  await started
  const composer = page.getByRole('form', { name: 'Message another session' })
  await expect(composer.getByRole('button', { name: 'Claim these paths' })).toBeDisabled()
  await expect(mailboxSend(page)).toBeEnabled()
  await composer.getByLabel('Paths, one per line').fill(handoffPath)
  await expect(mailboxSend(page)).toBeDisabled()
  const worktree = composer.getByLabel('Worktree', { exact: true })
  const canceled = page.waitForEvent('requestfailed', (request) => request.url().includes('/api/mailbox/claims?'))
  await worktree.fill('/chosen-worktree')
  await canceled
  release()
  await type.selectOption('question')
  await type.selectOption('handoff')
  await claimedFilesDetails(page).click()
  await expect(worktree).toHaveValue('/chosen-worktree')
  await expect(composer.getByRole('button', { name: 'Claim these paths' })).toBeEnabled()
})

test('typing a handoff worktree replaces a suggestion that arrived after focus', async ({ page }) => {
  let release!: () => void
  const held = new Promise<void>((resolve) => { release = resolve })
  await page.route(`**/api/mailbox/claims?tool=claude&id=${mailboxSource}`, async (route) => {
    await held
    await route.continue()
  })
  await openPanel(page, 'mailbox-handoff')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  const composer = page.getByRole('form', { name: 'Message another session' })
  const worktree = composer.getByLabel('Worktree', { exact: true })
  try {
    await claimedFilesDetails(page).click()
    await worktree.focus()
    await expect(worktree).toBeFocused()
    await expect(worktree).toHaveValue('')
  } finally {
    release()
  }
  await expect(worktree).toHaveValue(handoffWorktree)
  const files = { worktree: '/chosen-worktree', paths: [handoffPath] }
  await page.keyboard.insertText(files.worktree)
  await composer.getByLabel('Paths, one per line').fill(handoffPath)

  const claim = page.waitForRequest('**/api/mailbox/claim')
  await composer.getByRole('button', { name: 'Claim these paths' }).click()
  expect((await claim).postDataJSON()).toMatchObject(files)
  const sent = page.waitForRequest('**/api/mailbox/send')
  await mailboxSend(page).click()
  expect((await sent).postDataJSON()).toMatchObject({ type: 'handoff', gives: files })
  await expect(mailboxSummary(page)).toContainText('Handoff')
})

test('a mailbox handoff moves no claim until the receiver accepts', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/send'))
  await offerHandoff(page)
  expect((await sent).postDataJSON()).toMatchObject({
    type: 'handoff', body: 'Please finish the handoff implementation.', gives: { worktree: handoffWorktree, paths: [handoffPath] },
  })
  const claims = await page.request.get('/api/mailbox/claims')
  expect((await claims.json()).claims).toMatchObject([{ owner: { id: mailboxSource }, paths: [handoffPath] }])
  await mailboxSummary(page).click()
  await expect(mailboxThread(page)).toContainText('Handoff · Waiting for delivery · Offered')
  await expect(mailboxThread(page).getByRole('button', { name: 'Accept files', exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'Open thread with Review the parser', exact: true }).click()
  await receiverThread(page).getByRole('button', { name: 'Accept files', exact: true }).click()
  await expect(receiverThread(page)).toContainText('Accepted')
  const moved = await page.request.get('/api/mailbox/claims')
  expect((await moved.json()).claims).toMatchObject([{ owner: { id: mailboxTarget }, paths: [handoffPath] }])
})

test('declining a mailbox handoff leaves ownership with the sender', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await offerHandoff(page)
  await page.getByRole('button', { name: 'Open thread with Review the parser', exact: true }).click()
  await (await threadControl(receiverThread(page), 'decline-1')).click()
  await expect(receiverThread(page)).toContainText('Declined')
  const retained = await page.request.get('/api/mailbox/claims')
  expect((await retained.json()).claims).toMatchObject([{ owner: { id: mailboxSource }, paths: [handoffPath] }])
})

test('a mailbox handoff conflict names the holder on both sessions', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await offerHandoff(page)
  expect((await page.request.post('/api/mailbox/release', { data: {
    tool: 'claude', id: mailboxSource, worktree: handoffWorktree, paths: [handoffPath],
  } })).ok()).toBe(true)
  expect((await page.request.post('/api/mailbox/claim', { data: {
    tool: 'codex', id: mailboxThird, worktree: handoffWorktree, paths: [handoffPath],
  } })).ok()).toBe(true)
  const recipient = page.getByRole('button', { name: 'Open thread with Review the parser', exact: true })
  await recipient.click()
  await receiverThread(page).getByRole('button', { name: 'Accept files', exact: true }).click()
  await expect(page.locator('#toast[data-tone=error]')).toContainText('guard: ownership')
  for (const summary of [mailboxSummary(page), recipient]) {
    await expect(summary).toContainText('Path conflict')
    await expect(summary).toContainText(handoffPath)
    await expect(summary).toContainText('Handle the conflict')
  }
  const retained = await page.request.get('/api/mailbox/claims')
  expect((await retained.json()).claims).toMatchObject([{ owner: { id: mailboxThird }, paths: [handoffPath] }])
})

test('closing a mailbox thread keeps its file claim until Release', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await offerHandoff(page)
  await mailboxSummary(page).click()
  await (await threadControl(mailboxThread(page), 'close')).click()
  await expect(mailboxSummary(page)).toContainText('Automatic delivery could not be checked.')
  await claimsButton(page).click()
  await expect(fileClaims(page)).toContainText(handoffPath)
  await fileClaims(page).getByRole('button', { name: 'Release', exact: true }).click()
  await expect(fileClaims(page)).not.toContainText(handoffPath)
  await expect(fileClaims(page)).toContainText('No claims left.')
  await expect(claimsButton(page)).toBeHidden()
  const released = await page.request.get('/api/mailbox/claims')
  expect((await released.json()).claims).toEqual([])
})

test('the global mailbox claims card releases a stale owner with no conversation row', async ({ page }) => {
  await openPanel(page, 'mailbox-stale-claim')
  await expect(row(page, 'Handle the conflict')).toHaveCount(0)
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 1 path, 1 stale')
  await expect(claimsButton(page)).toHaveClass(/is-warning/)
  await claimsButton(page).click()
  const gone = fileClaims(page).getByRole('region', { name: 'Session gone' })
  await expect(gone).toContainText(handoffPath)
  await expect(gone.getByRole('button', { name: 'Release all' })).toHaveCount(0)
  let finishReads!: () => void
  const heldReads = new Promise<void>((resolve) => { finishReads = resolve })
  const claimsURL = '**/api/mailbox/claims'
  await page.route(claimsURL, async (route) => {
    await heldReads
    await route.continue()
  })
  try {
    const reading = page.waitForRequest(claimsURL)
    const superseded = page.waitForEvent('requestfailed', async (request) => request === (await reading))
    await gone.getByRole('button', { name: 'Release', exact: true }).press('Enter')
    await reading
    // A new inbox version aborts the post-release read before either read can render.
    expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
    await superseded
  } finally {
    finishReads()
  }
  await expect(fileClaims(page)).toContainText('No claims left.')
  await expect(fileClaims(page).getByRole('button', { name: 'Dismiss file claims' })).toBeFocused()
  await expect(claimsButton(page)).toBeHidden()
})

test('Release all frees every claim of a gone session in one click', async ({ page }) => {
  await openPanel(page, 'mailbox-stale-claims')
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 2 paths, 2 stale')
  await claimsButton(page).click()
  const gone = fileClaims(page).getByRole('region', { name: 'Session gone' })
  await expect(gone.getByRole('article')).toHaveCount(2)
  await gone.getByRole('button', { name: 'Release all' }).click()
  await expect(fileClaims(page)).toContainText('No claims left.')
  expect((await (await page.request.get('/api/mailbox/claims')).json()).claims).toEqual([])
})

test('Release all frees more claims than one request takes, in batches', async ({ page }) => {
  await openPanel(page, 'mailbox-many-stale-claims')
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 250 paths, 250 stale')
  await claimsButton(page).click()
  const releases: Array<{ paths: string[], gone: boolean }> = []
  page.on('request', (request) => { if (request.url().endsWith('/api/mailbox/release')) releases.push(request.postDataJSON()) })
  await fileClaims(page).getByRole('button', { name: 'Release all' }).click()
  await expect(fileClaims(page)).toContainText('No claims left.')
  expect(releases.map((ask) => [ask.paths.length, ask.gone])).toEqual([[200, true], [50, true]])
  await expect(claimsButton(page)).toBeHidden()
})

test('a Release all that fails after an earlier batch says how far it got', async ({ page }) => {
  await openPanel(page, 'mailbox-many-stale-claims')
  let sent = 0
  await page.route('**/api/mailbox/release', async (route) => {
    sent++
    if (sent === 2) {
      await route.fulfill({ status: 422, json: { error: 'Not sent (guard: ownership). Those claims changed since the list was read.\nReload the file claims and try again.', guard: 'ownership' } })
      return
    }
    await route.continue()
  })
  await claimsButton(page).click()
  await fileClaims(page).getByRole('button', { name: 'Release all' }).click()
  await expect(page.locator('#toast')).toContainText('Released 200 of 250 paths.')
  await expect(page.locator('#toast')).toContainText('Those claims changed since the list was read.')
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 50 paths, 50 stale')
})

test('Dismiss clears a refused claim from the footer and keeps the holder\'s claim', async ({ page }) => {
  await openPanel(page, 'mailbox-claim-conflict')
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 1 path, 1 conflict')
  await expect(claimsButton(page)).toHaveClass(/is-warning/)
  await claimsButton(page).click()
  await fileClaims(page).getByRole('button', { name: 'Dismiss', exact: true }).click()
  await expect(page.locator('#toast')).toContainText('Conflict dismissed.')
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 1 path')
  await expect(claimsButton(page)).not.toHaveClass(/is-warning/)
  await page.reload()
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 1 path')
  await expect(claimsButton(page)).not.toHaveClass(/is-warning/)
  const left = await (await page.request.get('/api/mailbox/claims')).json()
  expect(left.conflicts).toEqual([])
  expect(left.claims).toMatchObject([{ owner: { id: '0199a2b4-5c1e-7d30-9f2a-3b6c8d1e4f50' }, paths: ['internal/mailbox/handoff.go'] }])
})

test('the footer card declines a refused handoff whose chats left the list', async ({ page }) => {
  await openPanel(page, 'mailbox-orphan-handoff-conflict')
  await expect(claimsButton(page)).toHaveClass(/is-warning/)
  await claimsButton(page).click()
  await expect(fileClaims(page).getByRole('button', { name: 'Dismiss', exact: true })).toHaveCount(0)
  const declined = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/handoff'))
  await fileClaims(page).getByRole('button', { name: 'Decline offer', exact: true }).click()
  expect((await declined).postDataJSON()).toEqual({ thread: 'th_20261107_00000009', n: 1, action: 'decline' })
  await expect(page.locator('#toast')).toContainText('Handoff declined.')
  await expect(claimsButton(page)).toBeHidden()
  const left = await (await page.request.get('/api/mailbox/claims')).json()
  expect(left.conflicts).toEqual([])
})

test('with no claims the footer shows no File claims button', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await expect(page.locator('#mailbox-open-claims')).toBeHidden()
  await expect(page.locator('#mailbox-open-claims')).toHaveCSS('display', 'none')
})

test('the row menu groups chat actions and explains every visible item', async ({ page }) => {
  await openPanel(page, 'mailbox-claims')
  await row(page, 'Review the parser').click({ button: 'right' })
  const menu = page.getByRole('menu', { name: 'Conversation' })
  const labels = await menu.getByRole('menuitem').allTextContents()
  expect(labels.slice(-4)).toEqual(['Mark complete', 'Message another session…', 'Note files this chat is working on…', 'Copy session ID'])
  for (const item of await menu.getByRole('menuitem').all()) await expect(item).toHaveAttribute('title', /.+\.$/)
  await expect(menu.getByRole('separator')).toHaveCount(2)
})

for (const [name, action] of [
  ['the footer claims button', (page: Page) => claimsButton(page).click()],
  ['a file claim chip', (page: Page) => page.getByRole('button', { name: '2 paths claimed by Review the parser' }).click()],
  ['a thread', (page: Page) => mailboxSummary(page).click()],
  ['a conversation menu', (page: Page) => row(page, 'Review the parser').locator('.meta').click({ button: 'right' })],
] as const) {
  test(`opening ${name} explains how to leave the message form`, async ({ page }) => {
    await openPanel(page, 'mailbox-claims')
    if (name === 'a thread') await askMailbox(page)
    await composeMailbox(page)

    await action(page)

    await expect(page.getByRole('alert')).toHaveText('Finish or cancel the mailbox message first.')
    await expect(page.getByRole('form', { name: 'Message another session' })).toBeVisible()
  })
}

test('the file note action explains claims, links the docs, and records paths from a row', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await row(page, 'Review the parser').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Note files this chat is working on…' }).click()
  const card = page.getByRole('region', { name: 'Files claimed by Review the parser' })
  await expect(card).toContainText(CLAIM_HELP)
  await expect(card).toContainText('This session has no claims yet.')
  await expect(page.getByText('No file claims.')).toHaveCount(0)
  const help = card.getByRole('button', { name: 'Open the docs: Mailbox: Hand off files' })
  await expect(help).toHaveAttribute('title', 'Open the docs: Mailbox: Hand off files')
  const opened = page.waitForRequest((request) => request.url().endsWith('/api/docs'))
  await help.click()
  expect((await opened).postDataJSON()).toEqual({ path: '/docs/mailbox/#hand-off-files' })

  await card.getByLabel('Worktree', { exact: true }).fill(handoffWorktree)
  await card.getByLabel('Paths, one per line').fill(`${handoffPath}\ninternal/mailbox/claims.go`)
  await card.getByRole('button', { name: 'Claim paths', exact: true }).click()
  await expect(card).toContainText(handoffPath)
  await expect(claimsButton(page)).toHaveText('File claims 2')
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 2 paths')
  const chip = row(page, 'Review the parser').locator('.meta .claim-chip')
  await expect(chip).toHaveAccessibleName('2 paths claimed by Review the parser')
  await expect(page.locator('.mailbox-threads').getByRole('button', { name: /claim/ })).toHaveCount(0)

  await card.getByRole('button', { name: 'Dismiss file claims' }).click()
  await chip.click()
  await expect(card).toBeVisible()
  await expect(card.getByRole('article')).toHaveCount(2)
  await expect(card).toContainText(handoffPath)
  await expect(card).toContainText('internal/mailbox/claims.go')
  await expect(card.getByRole('article').first()).toContainText(/Claimed by you, \d\d:\d\d/)
  await card.getByRole('button', { name: 'Release', exact: true }).first().click()
  await expect(card.getByRole('article')).toHaveCount(1)
  await expect(chip).toHaveText('1 path claimed')
  await expect(claimsButton(page)).toHaveText('File claims 1')
  await card.getByRole('button', { name: 'Release', exact: true }).click()
  await expect(card).toContainText('This session has no claims yet.')
  await expect(chip).toHaveCount(0)
  await expect(claimsButton(page)).toBeHidden()
})

test('a claim an agent made says so', async ({ page }) => {
  await openPanel(page, 'mailbox-claims')
  await expect(claimsButton(page)).toHaveText('File claims 3')
  await row(page, 'Draft the tests').getByRole('button', { name: '1 path claimed by Draft the tests' }).click()
  const card = page.getByRole('region', { name: 'Files claimed by Draft the tests' })
  await expect(card.getByRole('article')).toContainText('Claimed by the agent')
  await expect(card.getByRole('article')).toContainText('companion/frontend/panel.js')
})

const conflictPath = 'internal/mailbox/handoff.go'
const titled = (page: Page, title: string) => page.locator('#list .row').filter({ has: page.locator('.title').getByText(title, { exact: true }) })

test('a path conflict shows on both rows, under Needs you, until the requester dismisses it', async ({ page }) => {
  await openPanel(page, 'mailbox-claim-conflict')
  const holder = titled(page, 'Draft the tests')
  const requester = titled(page, 'Review the parser')
  await expect(holder.getByRole('button', { name: `Review the parser wants ${conflictPath}, which this session claims` })).toBeVisible()
  await expect(requester.getByRole('button', { name: `${conflictPath} is claimed by Draft the tests` })).toBeVisible()
  await expect(page.getByRole('button', { name: /^Needs you/ })).toContainText('2')
  await expect(claimsButton(page)).toHaveAccessibleName('File claims: 1 path, 1 conflict')
  await expect(claimsButton(page)).toHaveClass(/is-warning/)

  await requester.getByRole('button', { name: `${conflictPath} is claimed by Draft the tests` }).click()
  const card = page.getByRole('region', { name: 'Files claimed by Review the parser' })
  await expect(card).toContainText(conflictPath)
  await card.getByRole('button', { name: 'Dismiss', exact: true }).click()
  await expect(page.locator('#toast')).toContainText('Conflict dismissed.')
  await expect(holder.locator('.needs-reason.is-conflict')).toHaveCount(0)
  await expect(requester.locator('.needs-reason.is-conflict')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Needs you/ })).toContainText('1')
  await expect(claimsButton(page)).not.toHaveClass(/is-warning/)
})

test('the holder releasing the path clears the conflict on both rows', async ({ page }) => {
  await openPanel(page, 'mailbox-claim-conflict')
  const holder = titled(page, 'Draft the tests')
  await holder.locator('.needs-reason.is-conflict').click()
  const card = page.getByRole('region', { name: 'Files claimed by Draft the tests' })
  await expect(card.getByRole('button', { name: 'Dismiss', exact: true })).toHaveCount(0)
  await card.getByRole('button', { name: 'Release', exact: true }).click()
  await expect(page.locator('.needs-reason.is-conflict')).toHaveCount(0)
  await expect(claimsButton(page)).toBeHidden()
  await expect(page.getByRole('button', { name: /^Working/ })).toContainText('1')
})

test('the handoff form explains file claims under its paths', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await composeMailbox(page)
  await chooseMailboxTarget(page)
  await claimedFilesDetails(page).click()
  const composer = page.getByRole('form', { name: 'Message another session' })
  await expect(composer.getByLabel('Paths, one per line')).toHaveAccessibleDescription(new RegExp(CLAIM_HELP.replace(/\./g, '\\.')))
  await expect(composer.getByRole('button', { name: 'Open the docs: Mailbox: Hand off files' })).toBeVisible()
})

test('copy resume command writes the exact command and says so', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await openFailing(page, 'resume-failure')
  await expect(notice(page)).toContainText('macOS blocked opening Terminal.')
  await expect(notice(page)).toContainText(RESUME)

  await notice(page).getByRole('button', { name: 'Copy resume command' }).press('Enter')
  await expect(notice(page)).toContainText('Copied. Paste it in a terminal.')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(RESUME)
})

test('a refused clipboard says so and keeps the notice', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: () => Promise.reject(new Error('Write permission denied.')) } })
  })
  await openFailing(page, 'resume-failure')

  await notice(page).getByRole('button', { name: 'Copy resume command' }).click()
  await expect(notice(page)).toContainText('Could not copy it. Select the command above and copy it by hand.')
  await expect(notice(page).getByRole('button', { name: 'Copy resume command' })).toBeVisible()
})

for (const settle of ['resolve', 'reject'] as const) {
  test(`a copy that settles (${settle}) after the next open leaves the new notice alone`, async ({ page }) => {
    await page.addInitScript(() => {
      const pending: { resolve: () => void; reject: (error: Error) => void }[] = []
      Object.assign(window, { pendingCopies: pending })
      Object.defineProperty(navigator, 'clipboard', {
        value: { writeText: () => new Promise<void>((resolve, reject) => pending.push({ resolve, reject })) },
      })
    })
    await openFailing(page, 'resume-failure')
    await notice(page).getByRole('button', { name: 'Copy resume command' }).click()
    await expect.poll(() => page.evaluate(() => (window as unknown as { pendingCopies: unknown[] }).pendingCopies.length)).toBe(1)

    expect((await page.request.post('/dev/fixture', { data: { name: 'open-failure' } })).ok()).toBe(true)
    await clickRow(row(page, 'Fix the login redirect'))
    await expect(notice(page)).toContainText('Codex runs in an app that cannot be brought forward.')

    await page.evaluate((how) => {
      const copy = (window as unknown as { pendingCopies: { resolve: () => void; reject: (error: Error) => void }[] }).pendingCopies[0]
      if (how === 'resolve') copy.resolve()
      else copy.reject(new Error('Write permission denied.'))
    }, settle)
    await page.waitForTimeout(200)
    await expect(notice(page)).not.toContainText('Copied')
    await expect(notice(page)).not.toContainText('Could not copy it')
  })
}

const needsYou = (page: Page) => page.locator('.row.needs-you')

for (const [kind, title, id, tool] of [
  ['a wait', 'Approve the database migration', 'waits-1', 'claude'],
  ['an unread reply', 'Draft the release notes', 'reply-1', 'codex'],
] as const) {
  test(`mark as read from the row menu takes ${kind} out of Needs you without opening it`, async ({ page }) => {
    await openPanel(page)
    const opens: string[] = []
    page.on('request', (request) => {
      if (request.url().endsWith('/api/open')) opens.push(request.url())
    })
    await expect(needsYou(page)).toHaveCount(2)
    const marked = page.waitForRequest((request) => request.url().endsWith('/api/mark'))
    await row(page, title).click({ button: 'right' })
    await page.getByRole('menuitem', { name: 'Mark as read' }).click()
    expect((await marked).postDataJSON()).toEqual({ tool, id, as: 'seen' })

    await expect(needsYou(page)).toHaveCount(1)
    await expect(needsYou(page).filter({ hasText: title })).toHaveCount(0)
    await expect(row(page, title)).toBeVisible()
    await expect(page.getByRole('menu', { name: 'Conversation' })).toBeHidden()
    expect(opens).toEqual([])
  })
}

test('the row menu offers Mark as read only on a row that needs you', async ({ page }) => {
  await openPanel(page)
  await row(page, 'Plan the sync dry run').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Rename…' })).toBeFocused()
  await expect(page.getByRole('menuitem', { name: 'Mark as read' })).toBeHidden()
})

for (const [change, as] of [
  ['leaves Needs you', 'seen'],
  ['leaves the list', 'hidden'],
] as const) {
  test(`the row menu closes when its row ${change} while it is open`, async ({ page }) => {
    await openPanel(page)
    const marks: unknown[] = []
    page.on('request', (request) => {
      if (new URL(request.url()).pathname === '/api/mark') marks.push(request.postDataJSON())
    })
    await row(page, 'Approve the database migration').click({ button: 'right' })
    await expect(page.getByRole('menuitem', { name: 'Mark as read' })).toBeFocused()

    const changed = await page.request.post('/api/mark', { data: { tool: 'claude', id: 'waits-1', as } })
    expect(changed.ok()).toBe(true)

    await expect(page.getByRole('menu', { name: 'Conversation' })).toBeHidden()
    expect(marks).toEqual([])
  })
}

for (const [tool, title] of [
  ['Claude Code', 'Clean the build folder'],
  ['Codex', 'Rename the config keys'],
] as const) {
  for (const mark of ['read', 'complete'] as const) {
    test(`a ${tool} request held for the companion stays in Needs you after Mark ${mark}`, async ({ page }) => {
      await openPanel(page, 'companion-approve')
      const held = row(page, title)
      await expect(needsYou(page)).toHaveCount(3)
      // The list closes the row menu when it scrolls, so the row is in view before the menu opens.
      await held.scrollIntoViewIfNeeded()
      let markAnswered = false
      page.on('response', (reply) => {
        if (new URL(reply.url()).pathname === '/api/mark') markAnswered = true
      })
      const marked = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/mark')
      const reread = page.waitForResponse((reply) => new URL(reply.url()).pathname === '/api/inbox' && markAnswered)
      if (mark === 'read') {
        await held.locator('.meta').click({ button: 'right' })
        await page.getByRole('menuitem', { name: 'Mark as read' }).click()
      } else {
        await held.locator('.meta').hover()
        await completeButton(held).click()
      }
      expect((await marked).postDataJSON()).toMatchObject({ as: mark === 'read' ? 'seen' : 'completed' })
      // Wait for the list the page reads after the mark, or a row that stayed could not be told from one not yet moved.
      await reread
      // A completed row keeps its tick for a moment, then the list read after the mark draws it again.
      await expect(held).not.toHaveClass(/is-completing/)
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))

      await expect(needsYou(page).filter({ hasText: title })).toHaveCount(1)
      await expect(needsYou(page)).toHaveCount(3)
      await expect(held.getByRole('button', { name: /^Approve/ })).toBeVisible()
      await expect(held.getByRole('button', { name: /^Deny/ })).toBeVisible()
    })
  }
}

test('a failed mark as read keeps the row in Needs you and says why', async ({ page }) => {
  await openPanel(page, 'mark-failure')
  await row(page, 'Draft the release notes').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Mark as read' }).click()

  await expect(page.getByRole('alert').filter({ hasText: 'agnostic-ai could not save the mark' })).toBeVisible()
  await expect(needsYou(page).filter({ hasText: 'Draft the release notes' })).toBeVisible()
})

const markAllRead = (page: Page) => page.getByRole('button', { name: 'Mark all as read' })

/** The bodies of every /api/mark the page sends, in order. */
function markBodies(page: Page) {
  const marks: unknown[] = []
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === '/api/mark') marks.push(request.postDataJSON())
  })
  return marks
}

const seen = (tool: string, id: string) => ({ tool, id, as: 'seen' })

test('mark all as read marks every Needs you row from the keyboard, and the circle follows', async ({ page, context }) => {
  await openPanel(page, 'needs-you')
  const bubble = await context.newPage()
  await bubble.goto('/index.html')
  await expect(bubble.locator('#bubble')).toHaveAttribute('aria-label', 'Conversations: 1 waiting for you, 3 unread')
  const marks = markBodies(page)
  const opens: string[] = []
  page.on('request', (request) => {
    if (request.url().endsWith('/api/open')) opens.push(request.url())
  })

  // A highlighted row must not open when Enter presses the header button.
  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toHaveCount(1)
  await expect(markAllRead(page)).toHaveCount(1)
  await markAllRead(page).focus()
  await page.keyboard.press('Enter')

  await expect(groupTitle(page, 'Needs you')).toHaveCount(0)
  expect(opens).toEqual([])
  expect(marks).toEqual([seen('claude', 'wait-2'), seen('codex', 'reply-2'), seen('cursor', 'reply-3'), seen('claude', 'cloud-2')])
  await expect(bubble.locator('#bubble')).toHaveAttribute('aria-label', 'Conversations: none needs you')

  // A new message brings a chat back.
  expect((await page.request.post('/dev/write', { data: { tool: 'codex', id: 'reply-2' } })).ok()).toBe(true)
  await expect(needsYou(page)).toHaveCount(1)
  await expect(needsYou(page)).toContainText('Split the parser module')
  await expect(bubble.locator('#bubble')).toHaveAttribute('aria-label', 'Conversations: 1 unread')
})

test('mark all as read on Local leaves the cloud chat in Needs you', async ({ page }) => {
  await openPanel(page, 'needs-you')
  const marks = markBodies(page)
  await page.getByRole('button', { name: 'Local', exact: true }).click()
  await expect(needsYou(page)).toHaveCount(3)
  await markAllRead(page).click()

  await expect(groupTitle(page, 'Needs you')).toHaveCount(0)
  expect(marks).toEqual([seen('claude', 'wait-2'), seen('codex', 'reply-2'), seen('cursor', 'reply-3')])
  await page.getByRole('button', { name: 'All', exact: true }).click()
  await expect(needsYou(page)).toHaveCount(1)
  await expect(needsYou(page)).toContainText('Write the support guide')
})

test('mark all as read during a search marks only the matching rows', async ({ page }) => {
  await openPanel(page, 'needs-you')
  const marks = markBodies(page)
  await page.getByLabel('Search every conversation').fill('parser')
  await expect(rows(page)).toHaveCount(2)
  await markAllRead(page).click()

  await expect(groupTitle(page, 'Needs you')).toHaveCount(0)
  expect(marks).toEqual([seen('codex', 'reply-2'), seen('cursor', 'reply-3')])
  await page.getByLabel('Search every conversation').fill('')
  await expect(needsYou(page)).toHaveCount(2)
})

test('mark all as read skips a row that got a new message after it was drawn', async ({ page }) => {
  await openPanel(page, 'needs-you')
  const marks = markBodies(page)
  let first = true
  await page.route('**/api/mark*', async (route) => {
    if (first) {
      first = false
      // Split the parser module gets a new message while the first mark is on its way.
      expect((await page.request.post('/dev/write', { data: { tool: 'codex', id: 'reply-2' } })).ok()).toBe(true)
      await expect(row(page, 'Split the parser module')).toContainText('now')
    }
    await route.continue()
  })
  await markAllRead(page).click()

  await expect(needsYou(page)).toHaveCount(1)
  await expect(needsYou(page)).toContainText('Split the parser module')
  expect(marks).toEqual([seen('claude', 'wait-2'), seen('cursor', 'reply-3'), seen('claude', 'cloud-2')])
})

test('mark all as read leaves a row that a new search took out of the list', async ({ page }) => {
  await openPanel(page, 'needs-you')
  const marks = markBodies(page)
  let release: () => void = () => {}
  const held = new Promise<void>((done) => { release = done })
  let first = true
  await page.route('**/api/mark*', async (route) => {
    if (first) {
      first = false
      await held
    }
    await route.continue()
  })
  const search = page.getByLabel('Search every conversation')
  await search.fill('parser')
  await expect(rows(page)).toHaveCount(2)
  await markAllRead(page).click()
  await expect.poll(() => marks.length).toBe(1)

  await search.fill('schema')
  await expect(rows(page)).toHaveCount(1)
  release()

  await search.fill('')
  await expect(needsYou(page)).toHaveCount(3)
  expect(marks).toEqual([seen('codex', 'reply-2')])
  await expect(needsYou(page).filter({ hasText: 'Review the parser tests' })).toHaveCount(1)
})

test('a second press while mark all as read runs starts no second run', async ({ page }) => {
  await openPanel(page, 'needs-you')
  const marks = markBodies(page)
  let release: () => void = () => {}
  const held = new Promise<void>((done) => { release = done })
  let first = true
  await page.route('**/api/mark*', async (route) => {
    if (first) {
      first = false
      await held
    }
    await route.continue()
  })
  await markAllRead(page).click()
  await expect.poll(() => marks.length).toBe(1)
  await markAllRead(page).click()
  release()

  await expect(groupTitle(page, 'Needs you')).toHaveCount(0)
  expect(marks).toEqual([seen('claude', 'wait-2'), seen('codex', 'reply-2'), seen('cursor', 'reply-3'), seen('claude', 'cloud-2')])
})

test('a failed mark all as read stops at the first refused mark, keeps the rows and says why', async ({ page }) => {
  await openPanel(page, 'needs-you-mark-failure')
  const marks = markBodies(page)
  await markAllRead(page).click()

  await expect(page.getByRole('alert').filter({ hasText: 'agnostic-ai could not save the mark' })).toBeVisible()
  await expect(needsYou(page)).toHaveCount(4)
  expect(marks).toEqual([seen('claude', 'wait-2')])
})

test('only Needs you offers mark all as read, and its rows do not repeat the header', async ({ page }) => {
  await openPanel(page)
  await expect(markAllRead(page)).toHaveCount(1)
  await expect(groupTitle(page, 'Needs you').locator('../..')).toContainText('Mark all as read')
  await expect(markAllRead(page)).toHaveAttribute('title', 'Mark each shown chat that needs you as read without opening it. A chat that waits on a permission or a path conflict still needs you.')
  await expect(groupTitle(page, 'Active').locator('../..')).toContainText('Mark all complete')
  await expect(groupTitle(page, 'Active').locator('../..')).not.toContainText('Mark all as read')

  await expect(row(page, 'Draft the release notes').locator('.needs-reason')).toHaveText('New reply')
  await expect(row(page, 'Approve the database migration').locator('.meta')).toHaveText('Claude Code · shop · 2m')
  await expect(row(page, 'Draft the release notes').locator('.meta')).toHaveText('Codex · Sol 6.2 · ultra · agnostic-ai · 12m')
  await expect(row(page, 'Refactor the search index').locator('.meta')).toHaveText('Claude Code · Opus 5.5 · high · agnostic-ai · now')
})

test('a row names the model and effort of its latest turn, and the folder outlasts the model in a narrow panel', async ({ page }) => {
  await openPanel(page)
  const working = row(page, 'Refactor the search index')
  await expect(working.locator('.meta-model')).toHaveText(' · Opus 5.5')
  await expect(working.locator('.meta-effort')).toHaveText(' · high')
  await expect(working).toHaveAttribute('data-tooltip', /\nModel claude-opus-5-5, high effort$/)
  await expect(working).toHaveAttribute('aria-description', /Model claude-opus-5-5, high effort/)
  await expect(row(page, 'Approve the database migration').locator('.meta-model')).toHaveCount(0)

  await page.setViewportSize({ width: 340, height: 624 })
  const folder = working.locator('.meta-text')
  const model = working.locator('.meta-model')
  const effort = working.locator('.meta-effort')
  const [folderBox, modelBox, modelScroll] = await Promise.all([
    folder.evaluate((node) => ({ shown: node.clientWidth, full: node.scrollWidth })),
    model.evaluate((node) => ({ shown: node.clientWidth, full: node.scrollWidth })),
    model.evaluate((node) => node.scrollWidth > node.clientWidth),
  ])
  expect(modelScroll, 'the model shortens first').toBe(true)
  expect(await effort.evaluate((node) => node.scrollWidth <= node.clientWidth), 'the effort stays whole').toBe(true)
  expect(folderBox.shown, `the folder keeps its width while the model shortens (model ${modelBox.shown}/${modelBox.full})`).toBe(folderBox.full)
})

test('a working subagent names its model and effort', async ({ page }) => {
  await openPanel(page, 'approvals')
  const parent = row(page, 'Rider lifecycle gaps in Notion')
  const subagent = page.locator('.helper-row').filter({ hasText: 'Read the rider pages' })
  await parent.getByRole('button', { name: '▸ 2 subagents' }).click()
  await expect(subagent.locator('.meta')).toContainText('Claude Code · Explore · Sonnet 5.5 · low')
  await expect(subagent).toHaveAttribute('title', /\nModel claude-sonnet-5-5, low effort$/)
})

test('a new list while navigating keeps the highlighted row', async ({ page }) => {
  await openPanel(page)
  for (let step = 0; step < 3; step += 1) await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toContainText('Refactor the search index')

  const arrived = await page.request.post('/dev/arrive')
  expect(arrived.ok()).toBe(true)
  await expect(row(page, 'Answer the review comments')).toBeVisible()
  await expect(selected(page)).toContainText('Refactor the search index')

  const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await page.keyboard.press('Enter')
  expect((await opened).postDataJSON()).toEqual({ tool: 'claude', id: 'work-1', title: 'Refactor the search index' })
})

test('a slower older search never replaces the newer one', async ({ page }) => {
  await openPanel(page, 'slow-search')
  const search = page.getByLabel('Search every conversation')
  const slowAsked = page.waitForRequest((request) => request.url().includes('q=release'))
  await search.fill('release')
  await slowAsked
  await search.fill('login')

  await expect(row(page, 'Fix the login redirect')).toBeVisible()
  // The slow fixture answers "release" 1.5 seconds after it was asked.
  await page.waitForTimeout(2_000)
  await expect(rows(page)).toHaveCount(1)
  await expect(row(page, 'Draft the release notes')).toHaveCount(0)
})

test('typing a search keeps the loaded rows that match until the server answers', async ({ page }) => {
  await openPanel(page, 'slow-search')
  const search = page.getByLabel('Search every conversation')
  const summary = page.locator('#summary')
  for (const typed of ['r', 're', 'release']) {
    await search.fill(typed)
    // Read at once: a retrying check could pass on the server's answer.
    expect(await row(page, 'Draft the release notes').count()).toBe(1)
    expect(await summary.textContent()).toBe('Searching…')
  }
  expect(await rows(page).count()).toBe(1)
  await expect(summary).toHaveText('1 match')

  await search.fill('releas')
  expect(await row(page, 'Draft the release notes').count()).toBe(1)
  expect(await summary.textContent()).toBe('Searching…')
  await expect(summary).toHaveText('1 match')
})

test('a pending search shows its message when no loaded row matches', async ({ page }) => {
  await openPanel(page, 'paged-search')
  await page.getByLabel('Search every conversation').fill('onboarding')
  expect(await rows(page).count()).toBe(0)
  expect(await page.locator('#list').textContent()).toContain('Searching…')
  await expect(row(page, 'Write the onboarding guide')).toBeVisible()
})

test('a first page with fewer matches than the list holds does not shrink it', async ({ page }) => {
  await openPanel(page, 'paged-search-loaded')
  await page.getByLabel('Search every conversation').fill('the')
  const shown = await rows(page).count()
  expect(shown).toBeGreaterThan(2)
  const secondPage = page.waitForRequest((request) => request.url().includes('q=the') && request.url().includes('before='))
  await secondPage
  await page.waitForTimeout(200)
  expect(await rows(page).count()).toBe(shown)
  await expect(page.locator('#summary')).toHaveText('8 matches')
  expect(await rows(page).count()).toBeGreaterThanOrEqual(shown)
})

test('Enter opens the selected row that still matches a pending search', async ({ page }) => {
  await openPanel(page, 'slow-search')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toContainText('Draft the release notes')
  await page.getByLabel('Search every conversation').fill('release')
  const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await page.keyboard.press('Enter')
  expect((await opened).postDataJSON()).toMatchObject({ id: 'reply-1' })
  await expect(page.locator('#summary')).toHaveText('Searching…')
})

test('a new search starts at the top of the list', async ({ page }) => {
  await openPanel(page, 'many')
  const list = page.locator('#list')
  await list.evaluate((element) => { element.scrollTop = 400 })
  await page.getByLabel('Search every conversation').fill('e')
  expect(await list.evaluate((element) => element.scrollTop)).toBe(0)
})

test('a search shows the newest matches while older weeks are still read', async ({ page }) => {
  await openPanel(page, 'paged-search')
  await page.getByLabel('Search every conversation').fill('the')

  // Eight matches come two per page, each page 0.6 seconds after the one before.
  await expect(row(page, 'Approve the database migration')).toBeVisible()
  await expect(row(page, 'Draft the release notes')).toHaveCount(0)
  // Not in the loaded list, and on the second page.
  await expect(row(page, 'Draft the release notes')).toBeVisible()
  expect(await page.locator('#summary').textContent()).toBe('Searching…')
  await expect(row(page, 'Sketch the pricing page')).toHaveCount(0)

  await expect(row(page, 'Sketch the pricing page')).toBeVisible()
  await expect(page.locator('#summary')).toHaveText('8 matches')
})

test('a search read again after a new list keeps its whole answer on screen', async ({ page }) => {
  await openPanel(page, 'paged-search')
  await page.getByLabel('Search every conversation').fill('the')
  await expect(page.locator('#summary')).toHaveText('8 matches')

  const readAgain = page.waitForResponse((response) => response.url().includes('q=the') && !response.url().includes('before='))
  await page.request.post('/dev/arrive')
  await readAgain
  // The first page is in; a partial draw would have dropped the older weeks by now.
  await page.waitForTimeout(300)
  expect(await row(page, 'Write the onboarding guide').count()).toBe(1)
  expect(await page.locator('#summary').textContent()).toBe('8 matches')
})

test('a search started again while older weeks load keeps the rows already shown', async ({ page }) => {
  await openPanel(page, 'paged-search')
  // A mark that names no list version reads the list again from the first page.
  await page.route('**/api/mark', (route) => route.fulfill({ status: 204 }))
  await page.getByLabel('Search every conversation').fill('the')
  await expect(row(page, 'Refactor the search index')).toBeVisible()
  await expect(page.locator('#summary')).toHaveText('Searching…')

  await row(page, 'Draft the release notes').click({ button: 'right' })
  const startedAgain = page.waitForResponse((response) => response.url().includes('q=the') && !response.url().includes('before='))
  await page.getByRole('menuitem', { name: 'Mark as read' }).click()
  await startedAgain
  // Its first page is in; a draw of that page alone would have dropped the second week, which holds this row, by now.
  await page.waitForTimeout(300)
  expect(await row(page, 'Draft the release notes').count()).toBe(1)

  await expect(row(page, 'Write the onboarding guide')).toBeVisible()
  await expect(page.locator('#summary')).toHaveText('8 matches')
})

test('a page of an older search never draws over a newer one', async ({ page }) => {
  await openPanel(page, 'paged-search')
  const search = page.getByLabel('Search every conversation')
  const olderPage = page.waitForRequest((request) => request.url().includes('q=the') && request.url().includes('before='))
  await search.fill('the')
  await olderPage
  await search.fill('login')

  await expect(row(page, 'Fix the login redirect')).toBeVisible()
  await expect(page.locator('#summary')).toHaveText('1 match')
  await page.waitForTimeout(1_500)
  await expect(rows(page)).toHaveCount(1)
})

test('an empty inbox says so', async ({ page }) => {
  await openPanel(page, 'empty')
  await expect(page.getByText('No conversations yet')).toBeVisible()
})

test('an empty place filter names the place, not an empty inbox', async ({ page }) => {
  await openPanel(page, 'mailbox-handoff')
  await page.getByRole('button', { name: 'Cloud', exact: true }).click()
  await expect(page.getByText('No cloud conversations')).toBeVisible()
  await expect(page.getByText('Choose All to see every conversation.')).toBeVisible()
  await expect(page.getByText('No conversations yet')).toHaveCount(0)
})

test('a missing cloud gets one quiet line and local rows still show', async ({ page }) => {
  await openPanel(page, 'cloud-failure')
  await expect(page.getByText('Claude Code cloud sessions could not be read: the sign-in expired.')).toBeVisible()
  await expect(row(page, 'Fix the login redirect')).toBeVisible()
})

test('folders with the same name show their parent, and the full path on hover', async ({ page }) => {
  await openPanel(page, 'duplicate-projects')
  await expect(row(page, 'Add rate limits')).toContainText(' · shop/api · ')
  await expect(row(page, 'Split the user routes')).toContainText(' · billing/api · ')
  await expect(row(page, 'Fix the health check')).toContainText(' · Work/api · ')
  await expect(row(page, 'Add rate limits')).toHaveAttribute('data-tooltip', 'Resume in Terminal\n/Users/you/Code/shop/api')
  await expect(row(page, 'Add rate limits')).toHaveAccessibleDescription('Resume in Terminal /Users/you/Code/shop/api')
})

test('a folder name no other row shares stays short', async ({ page }) => {
  await openPanel(page)
  await expect(row(page, 'Fix the login redirect')).toContainText('Cursor · shop · 3h')
})

test('the circle lock counts waiting chats and the accessible name includes unread replies', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'mixed' } })
  await page.goto('/')
  await expect(page.locator('#badge')).toHaveText('1')
  await expect(page.getByRole('button', { name: 'Conversations: 1 waiting for you, 1 unread' })).toBeVisible()
})

test('a row that waits for the person shows the circle\'s lock; an unread reply keeps a plain dot', async ({ page }) => {
  await openPanel(page)
  const waiting = row(page, 'Approve the database migration').locator('.state')
  await expect(waiting).toHaveClass('state is-blocked has-lock')
  await expect(waiting.locator('svg')).toBeVisible()
  await expect(waiting).toHaveCSS('background-color', 'rgb(240, 163, 94)')
  await expect(row(page, 'Draft the release notes').locator('.state svg')).toHaveCount(0)
})

test('a chat waiting for the person gives the circle a solid badge with a lock; unread replies alone do not', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'mixed' } })
  await page.goto('/')
  const badge = page.locator('#badge')
  await expect(badge).toHaveClass(/\bis-blocked\b/)
  await expect(badge.locator('.lock')).toBeVisible()
  await expect(badge).toHaveCSS('background-image', 'none')
  await expect(badge).toHaveCSS('background-color', 'rgb(240, 163, 94)')

  await page.request.post('/dev/fixture', { data: { name: 'duplicate-projects' } })
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Conversations: 1 unread' })).toBeVisible()
  await expect(badge).not.toHaveClass(/\bis-blocked\b/)
  await expect(badge.locator('.lock')).toBeHidden()
  await expect(badge).toHaveText('1')
})

test('in yolo an approved chat works on outside Needs you and the circle counts only what the gate left to the person', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'auto-approvals' } })
  await page.goto('/')
  await expect(page.locator('#badge')).toHaveText('2')
  await expect(page.getByRole('button', { name: 'Conversations: 2 waiting for you' })).toBeVisible()

  await openPanel(page, 'auto-approvals')
  await expect(page.locator('.row.needs-you .title')).toHaveText(['Ship the parser fix', 'Rename the config keys'])
  const working = row(page, 'Fix the flaky login test')
  await expect(working).not.toHaveClass(/\bneeds-you\b/)
  await expect(working.locator('.approval')).toHaveCount(0)
  await expect(working.locator('.approved-toggle')).toHaveText('▸ 3 approved for you')
})

test('a permission the gate left to the person names why, and a tool approvals do not reach says so', async ({ page }) => {
  await openPanel(page, 'auto-approvals')
  const push = row(page, 'Ship the parser fix')
  await expect(push.locator('.text > :not(.actions)')).toHaveClass(['title', 'reply is-approval', 'approval-reason', 'meta has-parts', 'approved'])
  await expect(push.locator('.approval-reason')).toHaveText('Always asks: publishing')
  await expect(push).toHaveAttribute('data-tooltip', /Always asks: publishing/)
  await expect(row(page, 'Rename the config keys').locator('.approval-reason')).toHaveText('Approvals not supported for Cursor')
})

test('"N approved for you" folds out the approved requests, newest first, and opens nothing', async ({ page }) => {
  await openPanel(page, 'auto-approvals')
  await row(page, 'Fix the flaky login test').getByRole('button', { name: '▸ 3 approved for you' }).click()
  const list = page.getByRole('list', { name: 'Approved for you' })
  await expect(list.locator('.approved-call')).toHaveText(['Bash go test ./internal/auth/...', 'Bash make lint', 'Bash'])
  await expect(row(page, 'Fix the flaky login test').getByRole('button', { name: '▾ 3 approved for you' })).toHaveAttribute('aria-expanded', 'true')
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('the approved list folds out inside its row, and the keys stay on the toggle', async ({ page }) => {
  await openPanel(page, 'auto-approvals')
  const working = row(page, 'Fix the flaky login test')
  await working.getByRole('button', { name: '▸ 3 approved for you' }).focus()
  await page.keyboard.press('Space')
  const open = working.getByRole('button', { name: '▾ 3 approved for you' })
  await expect(open).toBeFocused()
  await expect(working.getByRole('list', { name: 'Approved for you' })).toBeVisible()
  await page.keyboard.press('Enter')
  await expect(working.getByRole('button', { name: '▸ 3 approved for you' })).toBeFocused()
  await expect(page.getByRole('list', { name: 'Approved for you' })).toHaveCount(0)
})

test('folding a group by key keeps the keys on its title', async ({ page }) => {
  await openPanel(page, 'auto-approvals')
  await groupTitle(page, 'Needs you').focus()
  await page.keyboard.press('Enter')
  await expect(groupTitle(page, 'Needs you')).toBeFocused()
  await expect(groupTitle(page, 'Needs you')).toHaveAttribute('aria-expanded', 'false')
})

test('the shield opens Permissions at the active choice without changing the mode', async ({ page }) => {
  await openPanel(page, 'auto-approvals')
  const shield = page.locator('#permissions')
  await expect(shield).toHaveAccessibleName(/Permissions.*Auto-approve/)
  await expect(shield).toHaveAttribute('title', /Auto-approve/)
  await expect(shield.locator('.automatic')).not.toHaveCSS('display', 'none')
  await expect(shield).toHaveCSS('color', 'rgb(240, 163, 94)')
  await shield.press('Enter')
  const menu = page.locator('#menu')
  await expect(menu.getByRole('heading', { name: 'Permissions' })).toBeInViewport()
  await expect(menu.getByRole('radio', { name: 'Auto-approve' })).toBeFocused()
  await expect(shield).toHaveAttribute('aria-expanded', 'true')
  await page.keyboard.press('Escape')
  await expect(shield).toHaveAttribute('aria-expanded', 'false')
  await expect(shield).toHaveAttribute('data-mode', 'yolo')
  await shield.click()
  await menu.getByRole('radio', { name: 'Auto-review' }).click()
  await menu.getByRole('button', { name: 'Turn on' }).click()
  await expect(shield).toHaveCSS('color', 'rgb(92, 196, 255)')
  await expect(shield.locator('.review')).toBeVisible()
  await menu.getByRole('radio', { name: 'Supervised', exact: true }).click()
  await expect(shield).toHaveAttribute('data-mode', 'ask')
  await expect(shield.locator('.review')).toBeHidden()
  await expect(shield.locator('.automatic')).toHaveCSS('display', 'none')
})

test('under Needs you, permission waits come before a question', async ({ page }) => {
  await openPanel(page, 'approvals')
  await expect(page.locator('.row.needs-you .title')).toHaveText(['Refactor PRs', 'Webhooks v2 dashboard', 'Rider lifecycle gaps in Notion', 'Release notes draft', 'SFTP write: discussion'])
})

const deleteItem = (page: Page) => page.getByRole('menuitem', { name: 'Delete permanently…' })
const deleteDialog = (page: Page) => page.getByRole('alertdialog')

test('warns about forgotten shells and only stops the shell confirmed in the row menu', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const waiting = row(page, 'Preview the reporting changes')
  await expect(waiting.locator('.shell-text')).toHaveText('Faramir · 15h bash script…review.bash')
  await expect(waiting).toHaveClass(/needs-you/)
  // The row already says it waits on a shell, so it gains no line of its own above the shell.
  await expect(waiting.locator('.text > :not(.actions)')).toHaveClass(['title', 'needs-reason is-shell', 'meta has-parts', 'shell-warning'])
  const working = row(page, 'Refactor the search index')
  await expect(working.locator('.text > :not(.actions)')).toHaveClass(['title', 'meta has-parts', 'shells-lead', /shell-warning/, /shell-warning/])
  await expect(working.locator('.shells-lead')).toHaveText('2 shells are still running')
  await expect(working.locator('.shells-lead')).toHaveCSS('font-size', '11px')
  await expect(working.locator('.shell-text')).toHaveText(['1h npm run dev', 'Sweeper · 45m npm run watch'])
  await expect(working.locator('.shell-owner')).not.toHaveCSS('color', 'rgb(240, 163, 94)')

  const dialog = page.getByRole('alertdialog', { name: 'Stop shell?' })
  const stop = dialog.getByRole('button', { name: 'Stop shell' })
  const chooseShell = async () => {
    await working.click({ button: 'right' })
    await page.getByRole('menuitem', { name: 'Stop shell…' }).click()
    await expect(stop).toBeDisabled()
    await dialog.getByRole('combobox', { name: 'Choose a shell' }).selectOption({ label: 'Shell running for 1h: npm run dev (PID 840)' })
    await expect(dialog.locator('code')).toHaveText('npm run dev')
    await expect(dialog).toContainText('Running for 1h. This stops 3 processes.')
  }

  await chooseShell()
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeHidden()
  expect(await calledPaths(page)).not.toContain('/api/stop-shell')
  await expect(working.locator('.shell-warning')).toHaveCount(2)

  await chooseShell()
  const request = page.waitForRequest((request) => request.url().endsWith('/api/stop-shell'))
  await stop.click()
  expect((await request).postDataJSON()).toEqual({ tool: 'claude', id: 'shells-working', pid: 840, procStart: '2026-11-07T14:00:00.000Z' })
  await expect(dialog).toBeHidden()
  await expect(working.locator('.shell-text')).toHaveText(['Sweeper · 45m npm run watch', 'Shell stop sent. Processes still running (PIDs 841).'])
  await expectInfoNotice(page, 'Processes still running')
  await expect(noticeCard(page)).toContainText('Processes still running (PIDs 841).')
})

test('on a narrow row a long subagent name gives way, so each shell keeps the end that tells it apart', async ({ page }) => {
  await page.setViewportSize({ width: 300, height: 624 })
  await openPanel(page, 'stuck-shells')
  const owned = row(page, 'Rebuild the monthly reports')
  const commands = owned.locator('.shell-command')
  await expect(commands).toHaveText(['node bin…report1', 'node bin…report2'])
  // Compared in fractions of a pixel: the ellipsis cuts a command that misses its width by any amount.
  const cut = (node: Element) => {
    const range = document.createRange()
    range.selectNodeContents(node)
    return range.getBoundingClientRect().width - node.getBoundingClientRect().width
  }
  for (const command of await commands.all()) expect(await command.evaluate(cut)).toBeLessThanOrEqual(0.02)
  const names = owned.locator('.shell-owner-name')
  expect(await names.first().evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(true)
  await expect(owned.locator('.shell-owner').first()).toContainText('·')
  for (const stop of await owned.getByRole('button', { name: /^Stop shell: / }).all()) await expect(stop).toBeInViewport()
})

const shellDialog = (page: Page) => page.getByRole('alertdialog', { name: 'Stop shell?' })
const shellLine = (scope: Locator, command: string) => scope.locator('.shell-warning').filter({ hasText: command })
const keptShells = async (page: Page) => ((await (await page.request.get('/api/kept-shells')).json()) as { shells: { pid: number, keeps: number }[] }).shells

test('Stop on a shell line confirms that shell, and the line follows the stop', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const working = row(page, 'Refactor the search index')
  const dialog = shellDialog(page)
  const line = shellLine(working, 'npm run dev')
  const stopOnLine = working.getByRole('button', { name: 'Stop shell: npm run dev' })
  await expect(working.getByRole('button', { name: 'Keep running: npm run watch' })).toBeVisible()
  await expect(line).toHaveCSS('color', 'rgb(240, 163, 94)')
  await expect(stopOnLine).toHaveCSS('color', 'rgb(240, 163, 94)')

  await stopOnLine.click()
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('combobox', { name: 'Choose a shell' })).toBeHidden()
  await expect(dialog.locator('code')).toHaveText('npm run dev')
  await expect(dialog).toContainText('Running for 1h. This stops 3 processes.')
  await expect(dialog).toContainText('The agent is still working and may need this shell.')
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeHidden()
  await stopOnLine.click()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await stopOnLine.click()
  await page.mouse.click(5, 5)
  await expect(dialog).toBeHidden()
  const paths = await calledPaths(page)
  expect(paths).not.toContain('/api/stop-shell')
  expect(paths).not.toContain('/api/open')

  let answer!: () => void
  const answered = new Promise<void>((resolve) => { answer = resolve })
  await page.route('**/api/stop-shell', async (route) => {
    await answered
    await route.continue()
  })
  await stopOnLine.click()
  const request = page.waitForRequest((request) => request.url().endsWith('/api/stop-shell'))
  await dialog.getByRole('button', { name: 'Stop shell' }).click()
  expect((await request).postDataJSON()).toEqual({ tool: 'claude', id: 'shells-working', pid: 840, procStart: '2026-11-07T14:00:00.000Z' })
  await expect(working.locator('.shell-warning.is-stopping')).toHaveText('Stopping the shell…')
  await expect(working.locator('.shell-warning.is-stopping').getByRole('button')).toHaveCount(0)
  answer()
  const stopped = working.locator('.shell-warning.is-stopped')
  await expect(stopped).toHaveText('Shell stop sent. Processes still running (PIDs 841).')
  await expect(stopped).toHaveCSS('color', ALERT_RED)
  await expect(noticeCard(page)).toContainText('Processes still running (PIDs 841).')
})

test('Shift+Tab reaches the long shell command before confirming a stop', async ({ page }) => {
  const longCommand = 'printf ' + 'example-argument '.repeat(130) + 'last-example'
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    const data = await response.json()
    const waiting = data.view.conversations.find((chat: { id: string }) => chat.id === 'shell-blocked')
    waiting.stuckShells[0].command = longCommand
    await route.fulfill({ response, json: data })
  })
  await openPanel(page, 'stuck-shells')
  await row(page, 'Preview the reporting changes').getByRole('button', { name: /^Stop shell:/ }).press('Enter')
  const dialog = shellDialog(page)
  await dialog.getByRole('button', { name: 'Cancel' }).press('Shift+Tab')
  const command = dialog.getByRole('region', { name: 'Shell command' })
  await expect(command).toBeFocused()
  await expect(command).toHaveText(longCommand)
  await expect(command).toHaveCSS('outline-width', '2px')
  await page.keyboard.press('PageDown')
  await expect.poll(() => command.evaluate((node) => node.scrollTop)).toBeGreaterThan(0)
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  expect(await calledPaths(page)).not.toContain('/api/stop-shell')
})

test('a row waiting only on a shell shows a terminal, and its confirm has no working line', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const waiting = row(page, 'Preview the reporting changes')
  await expect(waiting.locator('.state.has-lock svg path')).toHaveAttribute('d', /^M3\.6 2\.5h8\.8/)
  await waiting.getByRole('button', { name: 'Stop shell: bash scripts/run-preview.bash' }).click()
  const dialog = shellDialog(page)
  await expect(dialog.locator('code')).toHaveText('bash scripts/run-preview.bash')
  await expect(dialog).not.toContainText('The agent is still working')
  await dialog.getByRole('button', { name: 'Stop shell' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.locator('.shell-warning.is-stopped')).toHaveText('Shell stopped.')
  await expect(page.locator('.shell-warning.is-stopped')).not.toHaveCSS('color', ALERT_RED)
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('a shell button keeps focus through a refresh, then its row takes focus when the button is gone', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const waiting = row(page, 'Preview the reporting changes')
  const keep = waiting.getByRole('button', { name: 'Keep running: bash scripts/run-preview.bash' })
  await keep.focus()
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(row(page, 'Answer the review comments')).toBeVisible()
  await expect(keep).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(keep).toHaveCount(0)
  await expect(waiting).toBeFocused()
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('Mark all as read keeps focus through a refresh and Enter marks the visible chats', async ({ page }) => {
  await openPanel(page, 'needs-you')
  const mark = markAllRead(page)
  await mark.focus()
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(row(page, 'Answer the review comments')).toBeVisible()
  await expect(mark).toBeFocused()
  await page.keyboard.press('Enter')
  await expect.poll(() => calledPaths(page)).toContain('/api/mark')
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('a list refresh that removes the focused control and its chat returns focus to search', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  await row(page, 'Preview the reporting changes').getByRole('button', { name: /^Keep running/ }).focus()
  expect((await page.request.post('/dev/fixture', { data: { name: 'empty' } })).ok()).toBe(true)
  await expect(page.getByText('No conversations yet')).toBeVisible()
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
})

test('Tab reaches the shell buttons, and Enter and Space press them without opening the chat', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const waiting = row(page, 'Preview the reporting changes')
  const keep = waiting.getByRole('button', { name: 'Keep running: bash scripts/run-preview.bash' })
  const stop = waiting.getByRole('button', { name: 'Stop shell: bash scripts/run-preview.bash' })
  await keep.focus()
  await page.keyboard.press('Tab')
  await expect(stop).toBeFocused()
  await page.keyboard.press('Space')
  await expect(shellDialog(page)).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(shellDialog(page)).toBeHidden()
  await keep.focus()
  await page.keyboard.press('Enter')
  await expect(groupTitle(page, 'Active')).toBeVisible()
  await expect(waiting).toBeFocused()
  await expect(row(page, 'Preview the reporting changes')).not.toHaveClass(/needs-you/)
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('Keep running quiets a shell for 30 minutes, then doubles the wait up to 4 hours', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'stuck-shells' } })
  expect(reset.ok()).toBe(true)
  await page.clock.install({ time: NOW })
  await page.goto('/panel.html')
  const waiting = row(page, 'Preview the reporting changes')
  await expect(waiting).toHaveClass(/needs-you/)

  const request = page.waitForRequest((request) => request.url().endsWith('/api/kept-shells/keep'))
  await waiting.getByRole('button', { name: 'Keep running: bash scripts/run-preview.bash' }).click()
  expect((await request).postDataJSON()).toEqual({ tool: 'claude', id: 'shell-blocked', pid: 531, procStart: '2026-11-07T00:30:00.000Z', wakeAt: expect.stringMatching(/^2026-11-07T16:00:00/), keeps: 1 })
  const line = shellLine(waiting, 'review.bash')
  await expect(line.locator('.shell-text')).toHaveText('Kept running · asks again in 30 min: bash script…review.bash')
  await expect(line).toHaveCSS('color', 'rgba(242, 237, 229, 0.62)')
  await expect(line.getByRole('button', { name: /^Keep running/ })).toHaveCount(0)
  await expect(line.getByRole('button', { name: 'Stop shell: bash scripts/run-preview.bash' })).toBeVisible()
  await expect(waiting).not.toHaveClass(/needs-you/)
  await expect(waiting.locator('.state.has-lock')).toHaveCount(0)
  expect(await calledPaths(page)).not.toContain('/api/open')

  for (const [waited, next] of [['30:00', '1 h'], ['01:00:00', '2 h'], ['02:00:00', '4 h'], ['04:00:00', '4 h']]) {
    await page.clock.fastForward(waited)
    await expect(waiting).toHaveClass(/needs-you/)
    await waiting.getByRole('button', { name: 'Keep running: bash scripts/run-preview.bash' }).click()
    await expect(line.locator('.shell-text')).toHaveText(`Kept running · asks again in ${next}: bash script…review.bash`)
  }
  expect((await keptShells(page))[0].keeps).toBe(5)
})

test('Keep until it ends shows once a kept shell asks again, and holds it with no wake time', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'stuck-shells' } })
  expect(reset.ok()).toBe(true)
  await page.clock.install({ time: NOW })
  await page.goto('/panel.html')
  const waiting = row(page, 'Preview the reporting changes')
  const line = shellLine(waiting, 'review.bash')
  await expect(line.getByRole('button', { name: /^Keep until it ends/ })).toHaveCount(0)
  await waiting.getByRole('button', { name: 'Keep running: bash scripts/run-preview.bash' }).click()

  await page.clock.fastForward('30:00')
  await expect(waiting).toHaveClass(/needs-you/)
  await expect(line).toHaveClass(/is-stacked/)
  const request = page.waitForRequest((request) => request.url().endsWith('/api/kept-shells/keep'))
  await line.getByRole('button', { name: 'Keep until it ends: bash scripts/run-preview.bash' }).click()
  expect((await request).postDataJSON()).toEqual({ tool: 'claude', id: 'shell-blocked', pid: 531, procStart: '2026-11-07T00:30:00.000Z', untilEnd: true, keeps: 2 })
  await expect(line.locator('.shell-text')).toHaveText('Kept running until it ends: bash script…review.bash')
  await expect(line.getByRole('button', { name: 'Stop shell: bash scripts/run-preview.bash' })).toBeVisible()
  await expect(line.getByRole('button', { name: /^Keep/ })).toHaveCount(0)
  await page.clock.fastForward('05:00:00')
  await expect(waiting).not.toHaveClass(/needs-you/)

  await waiting.click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Keep shell until it ends' })).toBeHidden()
  await page.getByRole('menuitem', { name: 'Ask about this shell again' }).click()
  await expect(waiting).toHaveClass(/needs-you/)
  expect(await keptShells(page)).toEqual([])
})

test('the row menu keeps a stuck shell until it ends', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const waiting = row(page, 'Preview the reporting changes')
  await waiting.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Keep shell until it ends' }).click()
  await expect(waiting).not.toHaveClass(/needs-you/)
  await expect(shellLine(waiting, 'review.bash').locator('.shell-text')).toHaveText('Kept running until it ends: bash script…review.bash')
  expect((await keptShells(page)).map((shell) => shell.pid)).toEqual([531])
})

test('Ask about this shell again brings the row back at once', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const waiting = row(page, 'Preview the reporting changes')
  await waiting.getByRole('button', { name: 'Keep running: bash scripts/run-preview.bash' }).click()
  await expect(waiting).not.toHaveClass(/needs-you/)
  await waiting.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Ask about this shell again' }).click()
  await expect(waiting).toHaveClass(/needs-you/)
  expect(await keptShells(page)).toEqual([])

  await row(page, 'Refactor the search index').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Ask about this shell again' })).toBeHidden()
})

test('stopping a kept shell drops its record', async ({ page }) => {
  await openPanel(page, 'stuck-shells')
  const working = row(page, 'Refactor the search index')
  await working.getByRole('button', { name: 'Keep running: npm run watch' }).click()
  await expect(shellLine(working, 'npm run watch')).toHaveClass(/is-kept/)
  // A kept shell says so on its own grey line; only the shell still asking is counted.
  await expect(working.locator('.shells-lead')).toHaveText('A shell is still running')
  await working.getByRole('button', { name: 'Stop shell: npm run watch' }).click()
  await shellDialog(page).getByRole('button', { name: 'Stop shell' }).click()
  await expect(working.locator('.shell-warning.is-stopped')).toHaveText('Shell stopped.')
  await expect.poll(() => keptShells(page)).toEqual([])

  const waiting = row(page, 'Preview the reporting changes')
  await waiting.getByRole('button', { name: 'Keep running: bash scripts/run-preview.bash' }).click()
  await expect(shellLine(waiting, 'review.bash')).toHaveClass(/is-kept/)
  await expect(waiting.locator('.shells-lead')).toHaveCount(0)
  await waiting.getByRole('button', { name: 'Stop shell: bash scripts/run-preview.bash' }).click()
  await shellDialog(page).getByRole('button', { name: 'Stop shell' }).click()
  await expect.poll(async () => (await keptShells(page)).map((shell) => shell.pid)).toEqual([])
})

async function openArchived(page: Page, fixture = 'archived') {
  await openPanel(page, fixture)
  await groupTitle(page, 'Archived').click()
  await expect(row(page, 'Tidy the old branches')).toBeVisible()
}

function deletesSent(page: Page) {
  const sent: unknown[] = []
  page.on('request', (request) => {
    if (request.url().endsWith('/api/delete')) sent.push(request.postDataJSON())
  })
  return sent
}

test('the row menu offers Delete permanently only on a chat under Archived', async ({ page }) => {
  await openArchived(page)
  for (const title of ['Tidy the old branches', 'Sketch the pricing page']) {
    await row(page, title).click({ button: 'right' })
    await expect(deleteItem(page)).toBeVisible()
    await page.keyboard.press('Escape')
  }

  await row(page, 'Write the migration guide').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Rename…' })).toBeFocused()
  await expect(deleteItem(page)).toBeHidden()
  await page.keyboard.press('Escape')
})

test('the delete confirmation names the chat and what goes, and Cancel or Escape sends nothing', async ({ page }) => {
  await openArchived(page)
  const sent = deletesSent(page)
  await row(page, 'Tidy the old branches').click({ button: 'right' })
  await deleteItem(page).click()

  await expect(deleteDialog(page)).toContainText('Delete "Tidy the old branches" permanently?')
  await expect(deleteDialog(page)).toContainText('Claude Code · agnostic-ai · 3d')
  await expect(deleteDialog(page)).toContainText('its transcript, its subagent transcripts, saved tool output, file backups and pasted images')
  await expect(deleteDialog(page)).toContainText('It cannot be undone.')
  await expect(deleteDialog(page).getByRole('button', { name: 'Cancel' })).toBeFocused()
  await deleteDialog(page).getByRole('button', { name: 'Cancel' }).click()
  await expect(deleteDialog(page)).toBeHidden()

  await row(page, 'Tidy the old branches').click({ button: 'right' })
  await deleteItem(page).click()
  await expect(deleteDialog(page)).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(deleteDialog(page)).toBeHidden()
  await expect(row(page, 'Tidy the old branches')).toBeVisible()
  expect(sent).toEqual([])
})

test('confirming a delete removes the row and says what it freed', async ({ page }) => {
  await openArchived(page)
  const sent = deletesSent(page)
  await row(page, 'Tidy the old branches').click({ button: 'right' })
  await deleteItem(page).click()
  await deleteDialog(page).getByRole('button', { name: 'Delete permanently' }).click()

  await expect(page.getByRole('status').filter({ hasText: 'Deleted. Freed 12 MB.' })).toBeVisible()
  await expect(row(page, 'Tidy the old branches')).toHaveCount(0)
  await expect(deleteDialog(page)).toBeHidden()
  expect(sent).toEqual([{ tool: 'claude', id: 'done-2' }])
})

test('a chat that went quiet on its own can be deleted through the same confirmation', async ({ page }) => {
  await openArchived(page)
  const sent = deletesSent(page)
  await row(page, 'Sketch the pricing page').click({ button: 'right' })
  await deleteItem(page).click()

  await expect(deleteDialog(page)).toContainText('Delete "Sketch the pricing page" permanently?')
  await expect(deleteDialog(page)).toContainText('It cannot be undone.')
  await deleteDialog(page).getByRole('button', { name: 'Delete permanently' }).click()

  await expect(page.getByRole('status').filter({ hasText: 'Deleted. Freed 12 MB.' })).toBeVisible()
  await expect(row(page, 'Sketch the pricing page')).toHaveCount(0)
  expect(sent).toEqual([{ tool: 'claude', id: 'old-2' }])
})

test('a delete that left something to tidy says so in a neutral notice, and a later failure turns it red', async ({ page }) => {
  await openArchived(page, 'delete-note')
  await row(page, 'Sketch the pricing page').click({ button: 'right' })
  await deleteItem(page).click()
  await deleteDialog(page).getByRole('button', { name: 'Delete permanently' }).click()

  await expect(noticeCard(page)).toContainText('Deleted. Freed 12 MB. Its marks could not be removed: the marks file is read-only.')
  await expectInfoNotice(page, 'What was not tidied')
  await expect(row(page, 'Sketch the pricing page')).toHaveCount(0)

  await row(page, 'Bump the Go version').click({ button: 'right' })
  await deleteItem(page).click()
  await expectErrorNotice(page, 'Why it cannot be deleted')
  await expect(noticeCard(page)).not.toContainText('What was not tidied')
})

test('a refused delete keeps the row and its reason stays on screen', async ({ page }) => {
  await openArchived(page, 'delete-failure')
  await row(page, 'Tidy the old branches').click({ button: 'right' })
  await deleteItem(page).click()
  await deleteDialog(page).getByRole('button', { name: 'Delete permanently' }).click()

  const reason = page.getByRole('region', { name: 'Why it was not deleted' })
  await expect(reason).toContainText('Deleted 1 of 4 locations, then stopped: permission denied. Still on disk:')
  await expectErrorNotice(page, 'Why it was not deleted')
  // The toast was gone after 3.2 seconds; the reason is not.
  await page.waitForTimeout(3_500)
  await expect(reason).toBeVisible()
  await expect(row(page, 'Tidy the old branches')).toBeVisible()
})

test('a chat the server cannot delete says why and sends nothing', async ({ page }) => {
  await openArchived(page)
  const sent = deletesSent(page)
  await row(page, 'Bump the Go version').click({ button: 'right' })
  await deleteItem(page).click()

  await expect(deleteDialog(page)).toBeHidden()
  await expect(page.getByRole('region', { name: 'Why it cannot be deleted' })).toContainText('Deleting Codex threads from here is not supported: Codex deletes a thread even while it is open.')
  await expectErrorNotice(page, 'Why it cannot be deleted')
  await expect(row(page, 'Bump the Go version')).toBeVisible()
  expect(sent).toEqual([])
})

const titles = (page: Page) => rows(page).locator('.title')
const nestedRows = (page: Page) => page.locator('.row.is-nested')

test('a chat started from another sits under it while both are in the same group, and is a normal row elsewhere', async ({ page }) => {
  await openPanel(page, 'nested')
  await expect(titles(page)).toHaveText([
    'Check the docs links', 'Approve the API change', 'Update the API docs',
    'Plan the docs site', 'Write the docs index', 'Draft the API guide', 'Try the API guide examples', 'Tidy the docs styles',
  ])
  await expect(nestedRows(page).locator('.title')).toHaveText(['Update the API docs', 'Write the docs index', 'Try the API guide examples'])
  await expect(groupTitle(page, 'Needs you').locator('.count')).toHaveText('3')
  await expect(row(page, 'Update the API docs')).toHaveAttribute('aria-description', /^Started from Approve the API change\n/)
  await expect(row(page, 'Check the docs links')).not.toHaveAttribute('aria-description', /Started from/)
  await expect(row(page, 'Write the docs index').getByRole('button')).toHaveCount(await row(page, 'Plan the docs site').getByRole('button').count())
  const indent = async (title: string) => (await row(page, title).locator('.state').boundingBox())!.x
  expect(await indent('Write the docs index')).toBeGreaterThan(await indent('Plan the docs site'))

  // The arrow keys follow the drawn order.
  for (const title of ['Check the docs links', 'Approve the API change', 'Update the API docs', 'Plan the docs site']) {
    await page.keyboard.press('ArrowDown')
    await expect(selected(page)).toContainText(title)
  }

  await page.getByRole('button', { name: 'Local', exact: true }).click()
  await expect(row(page, 'Try the API guide examples')).not.toHaveClass(/is-nested/)
  await page.getByRole('button', { name: 'All', exact: true }).click()

  await page.getByLabel('Search every conversation').fill('docs')
  await expect(titles(page)).toHaveText(['Check the docs links', 'Update the API docs', 'Plan the docs site', 'Write the docs index', 'Tidy the docs styles'])
  await expect(nestedRows(page).locator('.title')).toHaveText(['Write the docs index'])
})

test('archiving, renaming or hiding a parent never changes its child', async ({ page }) => {
  await openPanel(page, 'nested')
  await row(page, 'Approve the API change').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Rename…' }).click()
  await page.getByLabel('New name').fill('Approve the API field change')
  await page.getByLabel('New name').press('Enter')
  await expect(row(page, 'Update the API docs')).toHaveAttribute('aria-description', /^Started from Approve the API field change\n/)
  await expect(row(page, 'Update the API docs')).toHaveClass(/is-nested/)

  const parent = row(page, 'Plan the docs site')
  await parent.hover()
  await completeButton(parent).click()
  await expect(parent).toBeHidden()
  await expect(row(page, 'Write the docs index')).toBeVisible()
  await expect(row(page, 'Write the docs index')).not.toHaveClass(/is-nested/)
  await expect(row(page, 'Check the docs links')).not.toHaveClass(/is-nested/)

  await groupTitle(page, 'Archived').click()
  await parent.hover()
  await parent.focus()
  await page.keyboard.press('Shift+F10')
  await page.getByRole('menuitem', { name: 'Hide from agnostic-ai', exact: true }).click()
  await expect(parent).toHaveCount(0)
  await expect(row(page, 'Write the docs index')).toBeVisible()
  await expect(row(page, 'Write the docs index')).not.toHaveClass(/is-nested/)
})

test('mark all as read marks every Needs you row, the nested one included', async ({ page }) => {
  await openPanel(page, 'nested')
  const marks = markBodies(page)
  await markAllRead(page).click()
  await expect(groupTitle(page, 'Needs you')).toHaveCount(0)
  expect(marks).toEqual([seen('claude', 'nest-blocked'), seen('claude', 'nest-wait'), seen('codex', 'nest-reply')])
})

test('a local chat also open on claude.ai is one row that opens here, and its second action opens claude.ai', async ({ page }) => {
  await openPanel(page, 'shared')
  const shared = row(page, 'Review the payment retries')
  await expect(rows(page)).toHaveCount(3)
  await expect(shared.locator('.meta')).toContainText('Claude Code · Shared · agnostic-ai')
  await expect(shared.locator('.meta')).toHaveAttribute('data-tooltip', 'Also open on claude.ai')
  await expect(shared).toHaveAccessibleDescription(/Also open on claude\.ai/)

  for (const place of ['Local', 'Cloud']) {
    await page.getByRole('button', { name: place, exact: true }).click()
    await expect(shared).toHaveCount(1)
  }
  await page.getByRole('button', { name: 'All', exact: true }).click()

  const web = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await shared.hover()
  await shared.getByRole('button', { name: 'Open on claude.ai' }).click()
  expect((await web).postDataJSON()).toEqual({ tool: 'claude', id: 'cse_rc1', title: 'Review the payment retries' })

  await page.goto('/panel.html')
  const local = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await row(page, 'Review the payment retries').click({ position: { x: 40, y: 10 } })
  expect((await local).postDataJSON()).toEqual({ tool: 'claude', id: 'rc-1', title: 'Review the payment retries' })
})

test('the row menu of a shared chat opens its claude.ai page', async ({ page }) => {
  await openPanel(page, 'shared')
  await row(page, 'Review the payment retries').click({ button: 'right' })
  const web = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await page.getByRole('menuitem', { name: 'Open on claude.ai' }).click()
  expect((await web).postDataJSON()).toEqual({ tool: 'claude', id: 'cse_rc1', title: 'Review the payment retries' })
})

test('working turn times advance while the same chat and subagent stay on screen', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'working-times' } })
  expect(reset.ok()).toBe(true)
  await page.clock.install({ time: NOW })
  await page.goto('/panel.html')

  const parent = row(page, 'Refactor the search index')
  const duration = parent.locator('.meta-time')
  await expect(duration).toHaveText('· working <1m')
  const chip = parent.getByRole('button', { name: '1 path claimed by Refactor the search index' })
  await expect(chip).toBeVisible()
  expect(await duration.evaluate((node) => {
    const meta = node.parentElement!
    const label = meta.querySelector('.meta-text')!
    const chip = meta.querySelector('.claim-chip')!
    const chipBounds = chip.getBoundingClientRect()
    return label.scrollWidth > label.clientWidth &&
      node.getBoundingClientRect().right <= chipBounds.left &&
      chipBounds.right <= meta.getBoundingClientRect().right
  })).toBe(true)
  await expect(row(page, 'Review the search index').locator('.meta')).toHaveText('Codex · agnostic-ai · 5m')
  await parent.getByRole('button', { name: '▸ 1 subagent' }).click()
  const helper = page.locator('.helper-row').filter({ hasText: 'Find tokenizer call sites' })
  await expect(helper.locator('.meta')).toHaveText('Claude Code · Explore · working <1m')

  await page.clock.fastForward(61_000)
  await expect(duration).toHaveText('· working 1m')
  await expect(helper.locator('.meta')).toHaveText('Claude Code · Explore · working 1m')
})

test('a subagent that waits on its own background shell stays under its chat with a still mark and says so', async ({ page }) => {
  await openPanel(page, 'helper-waiting')
  const parent = row(page, 'Fix the outside link')
  // The toggle counts both; only the one that works orbits the chat's mark.
  await expect(parent.locator('.work-worker')).toHaveCount(1)
  await parent.getByRole('button', { name: '▸ 2 subagents' }).click()
  const helpers = page.locator('.helper-row')
  await expect(helpers.locator('.title')).toHaveText(['Review the diff', 'Run the full gate'])
  await expect(helpers.locator('.meta')).toHaveText(['Claude Code · reviewer · 1m', 'Claude Code · waiting on background work'])
  const waiting = helpers.filter({ hasText: 'Run the full gate' })
  await expect(waiting.locator('.state')).toHaveClass('state is-waiting')
  await expect(waiting.locator('.work-system')).toHaveCount(0)
  await expect(waiting.locator('.reply')).toHaveText('The full gate is running.')
  await expect(helpers.locator('.state.is-working > .work-system')).toHaveCount(1)
  await expect(waiting).toHaveAttribute('title', 'Open the chat it runs in, and show how to reach this subagent')

  // An idle chat whose only subagent waits still lists it, with nothing orbiting its mark.
  const idle = row(page, 'Cut the release')
  await expect(idle.locator('.work-worker')).toHaveCount(0)
  await expect(idle.locator('.worker-count')).toHaveCount(0)
  await idle.getByRole('button', { name: '▸ 1 subagent' }).click()
  await expect(page.locator('.helper-row').filter({ hasText: 'Watch the CI run' }).locator('.meta')).toHaveText('Claude Code · waiting on background work')
})

test('a chat folds its working subagents out under it, newest first, five at most, and each opens where it lives', async ({ page }) => {
  await openPanel(page, 'helpers')
  const parent = row(page, 'Rename chats')
  const toggle = parent.getByRole('button', { name: '▸ 7 subagents' })
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  // Four native subagents and three codex exec runs: the orbit counts all seven, like the toggle.
  await expect(parent.locator('.worker-count')).toHaveCount(0)
  await expect(parent.locator('.work-worker')).toHaveCount(7)
  await expect(page.locator('.helper-row')).toHaveCount(0)

  await toggle.click()
  await expect(parent.getByRole('button', { name: '▾ 7 subagents' })).toHaveAttribute('aria-expanded', 'true')
  const helpers = page.locator('.helper-row')
  await expect(helpers).toHaveCount(5)
  await helpers.first().click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Copy session ID' })).toBeHidden()
  await expect(helpers.locator('.title')).toHaveText(['Find rename call sites', 'Size budget check', 'Review #3511: local app chats', 'Review #3512: rename in each app', 'Helper rows design'])
  await expect(helpers.locator('.meta')).toHaveText(['Claude Code · Explore · 1m', 'Claude Code · 1m', 'Codex · 2m', 'Codex · 4m', 'Claude Code · Plan · 6m'])
  // A subagent's latest message sits between its title and its details; one that wrote none has no line.
  await expect(helpers.first().locator('.text > :not(.actions)')).toHaveClass(['title', 'reply', 'meta has-parts'])
  await expect(helpers.first().locator('.reply')).toHaveText('Twelve call sites so far, most in internal/cli.')
  await expect(helpers.locator('.reply')).toHaveCount(1)
  await expect(helpers.locator('.state.is-working > .work-system')).toHaveCount(5)
  // Subagents never become rows of their own.
  await expect(rows(page)).toHaveCount(2)

  expect((await page.getByRole('button', { name: '+2 more' }).boundingBox())!.height).toBeGreaterThanOrEqual(24)
  await page.getByRole('button', { name: '+2 more' }).click()
  await expect(helpers).toHaveCount(7)
  await expect(helpers.last().locator('.title')).toHaveText('Untitled subagent')

  const codex = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await helpers.filter({ hasText: 'Review #3511' }).click()
  expect((await codex).postDataJSON()).toEqual({ tool: 'codex', id: 'run-3511', title: 'Review #3511: local app chats' })
  await page.goto('/panel.html')
  await parent.getByRole('button', { name: '▸ 7 subagents' }).click()
  await expect(helpers.filter({ hasText: 'Review #3511' })).toHaveAttribute('title', 'Open this Codex thread')
  const explore = helpers.filter({ hasText: 'Find rename call sites' })
  await expect(explore).toHaveAttribute('title', 'Open the chat it runs in, and show how to reach this subagent')
  const claude = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await explore.click()
  expect((await claude).postDataJSON()).toEqual({ tool: 'claude', id: 'helpers-1', title: 'Rename chats', helper: 'agent-explore' })
  await expectInfoNotice(page, 'How to reach the subagent')
  await expect(noticeCard(page)).toContainText("Press the down arrow to pick 'Find rename call sites' below the prompt, then Enter.")
})

for (const timing of ['fast', 'late']) {
  test(`a ${timing} helper switch to its parent keeps the tmux attach command and leaves the terminal in front`, async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    const message = 'Switched to the parent. Run this command to see its subagent.'
    const command = 'tmux -L example attach'
    let settled = false
    await page.route('**/api/open', (route) => timing === 'late'
      ? route.fulfill({ status: 202, json: { pending: true, message: 'Still opening.' } })
      : route.fulfill({ json: { opened: true, reached: 'parent', message, command } }))
    await page.route('**/api/open/late', (route) => settled
      ? route.fulfill({ json: { id: 1, reached: 'parent', message, command } })
      : route.fulfill({ status: 204 }))
    await openPanel(page, 'helpers')
    await row(page, 'Rename chats').getByRole('button', { name: '▸ 7 subagents' }).click()
    const lateRead = timing === 'late' ? page.waitForResponse((response) => response.url().endsWith('/api/open/late')) : undefined
    const peeked = page.waitForRequest((request) => request.url().endsWith('/api/panel/peek'))
    await page.locator('.helper-row').filter({ hasText: 'Find rename call sites' }).click()
    if (lateRead) {
      await lateRead
      settled = true
      expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
    }

    await expectInfoNotice(page, 'How to reach the subagent')
    await peeked
    await expect(noticeCard(page)).toContainText(message)
    const copy = noticeCard(page).getByRole('button', { name: 'Copy attach command' })
    await expect(copy).toBeVisible()
    await copy.click()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)
    expect(await calledPaths(page)).not.toContain('/api/panel/show')
  })
}

test('subagents show as a tree under their real parent, each level folds, and a deep click shows its note at once', async ({ page }) => {
  await openPanel(page, 'subagent-tree')
  const parent = row(page, 'Ship the subagent tree')
  await parent.getByRole('button', { name: '▸ 6 subagents, 4 levels' }).click()
  const helpers = page.locator('.helper-row')
  await expect(helpers.locator('.title')).toHaveText(['echo', 'Review the diff', 'Find call sites', 'Read the open path', 'Check one file', 'Started by a finished subagent'])
  // Each level sits one step further in than the one above it.
  const left = (title: string) => helpers.filter({ hasText: title }).evaluate((element) => element.getBoundingClientRect().left)
  const lefts = await Promise.all(['Review the diff', 'Find call sites', 'Read the open path', 'Check one file'].map(left))
  for (let level = 1; level < lefts.length; level += 1) expect(lefts[level]).toBeGreaterThan(lefts[level - 1])
  expect(await left('Started by a finished subagent')).toBe(lefts[0])
  await expect(helpers.filter({ hasText: 'echo' })).toHaveAttribute('title', 'Switch to its pane')

  await page.getByRole('button', { name: '▾ 1 subagent' }).last().click()
  await expect(helpers.filter({ hasText: 'Check one file' })).toHaveCount(0)
  await page.getByRole('button', { name: '▸ 1 subagent' }).click()
  await expect(helpers.filter({ hasText: 'Check one file' })).toHaveCount(1)

  const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  const peeked = page.waitForRequest((request) => request.url().endsWith('/api/panel/peek'))
  await helpers.filter({ hasText: 'Check one file' }).click()
  expect((await opened).postDataJSON()).toEqual({ tool: 'claude', id: 'tree-1', title: 'Ship the subagent tree', helper: 'acheck-1' })
  await peeked
  await expectInfoNotice(page, 'How to reach the subagent')
  await expect(noticeCard(page)).toContainText("It runs inside 'Read the open path'. Open that row first.")
})

test('a subagent with its own pane opens it and leaves no note', async ({ page }) => {
  await openPanel(page, 'subagent-tree')
  await row(page, 'Ship the subagent tree').getByRole('button', { name: '▸ 6 subagents, 4 levels' }).click()
  const opened = page.waitForResponse((response) => response.url().endsWith('/api/open'))
  await page.locator('.helper-row').filter({ hasText: 'echo' }).click()
  expect(await (await opened).json()).toMatchObject({ opened: true, reached: 'subagent' })
  await expect(noticeCard(page)).toBeHidden()
})

test('a pending approval takes the reply line\'s place, and the reply moves to the tooltip', async ({ page }) => {
  await openPanel(page, 'approvals')
  const bash = row(page, 'Refactor PRs')
  await expect(bash.locator('.text > :not(.actions)')).toHaveClass(['title', 'reply is-approval', 'meta has-parts'])
  await expect(bash.locator('.approval')).toHaveText('Approve git push origin…')
  await expect(bash.locator('.approval-code')).toHaveText('git push origin…')
  await expect(bash.locator('.approval svg')).toHaveCount(1)
  await expect(bash).not.toContainText('The seed fix')
  await expect(bash).toHaveAttribute('data-tooltip', 'Open in Terminal\n/Users/you/Code/shop\nThe seed fix and the flag rename are still running.')
  await expect(bash.locator('.meta')).toHaveText('Claude Code · shop · 2m')
  await expect(bash.locator('.approval')).toHaveCSS('color', await page.locator('.group-title').first().evaluate((element) => getComputedStyle(element).color))

  await expect(row(page, 'Webhooks v2 dashboard').locator('.approval')).toHaveText('Approve edit dashboard.tsx')
  // An MCP tool reads as words, and a connector registered by id never shows the id.
  const mcp = row(page, 'Rider lifecycle gaps in Notion')
  await expect(mcp.locator('.approval')).toHaveText('Approve Notion fetch')
  await expect(mcp.locator('.approval-code')).toHaveCount(0)
  await expect(mcp).not.toContainText('bfe9f18c')
  // A long detail stays inside the row, cut with an ellipsis, and reads whole on hover.
  await expect(mcp.locator('.approval')).toHaveAttribute('data-tooltip', 'Approve Notion fetch')
  await mcp.locator('.approval-label').evaluate((element) => { element.textContent = 'Approve Google Calendar list events in every calendar' })
  const fits = await mcp.locator('.approval').evaluate((pill) => pill.getBoundingClientRect().right <= pill.closest('.text')!.getBoundingClientRect().right + 0.5)
  expect(fits).toBe(true)
})

test('a permission whose call is unknown shows a lock, and a question keeps its reply line', async ({ page }) => {
  await openPanel(page, 'approvals')
  const cloud = row(page, 'Release notes draft')
  await expect(cloud.locator('.approval.is-lock')).toHaveText('Needs permission')
  await expect(cloud.locator('.meta')).toHaveText('Codex · Cloud · 12m')

  const question = row(page, 'SFTP write: discussion')
  await expect(question.locator('.approval')).toHaveCount(0)
  await expect(question.locator('.reply')).toHaveText('Should the upload overwrite existing files?')
  await expect(question.locator('.meta')).toHaveText('Claude Code · shop · 6m')
  await expect(page.locator('.meta')).not.toContainText(['Waiting for you'])
})

test('working subagents get their own line under the meta line, and it still folds them out', async ({ page }) => {
  await openPanel(page, 'approvals')
  const question = row(page, 'SFTP write: discussion')
  await expect(question.locator('.text > :not(.actions)')).toHaveClass(['title', 'needs-reason is-question', 'reply', 'meta has-parts', 'subagents'])
  await expect(question.locator('.meta')).not.toContainText('subagent')
  await question.getByRole('button', { name: '▸ 1 subagent' }).click()
  await expect(page.locator('.helper-row .title')).toHaveText(['Check the SFTP folder'])
  await expect(row(page, 'SFTP write: discussion').getByRole('button', { name: '▾ 1 subagent' })).toHaveAttribute('aria-expanded', 'true')
  await expect(row(page, 'Rider lifecycle gaps in Notion').locator('.text > :not(.actions)')).toHaveClass(['title', 'reply is-approval', 'meta has-parts', 'subagents'])
  // A chat with no working subagent has no such line.
  await expect(row(page, 'Webhooks v2 dashboard').locator('.subagents')).toHaveCount(0)
})

test('a chat whose subagents all finished shows no subagent toggle', async ({ page }) => {
  await openPanel(page, 'helpers')
  const done = row(page, 'Plan the migration')
  await expect(done).toBeVisible()
  await expect(done.locator('.helpers-toggle')).toHaveCount(0)
  await expect(done.locator('.worker-count')).toHaveCount(0)
  await expect(done.locator('.work-worker')).toHaveCount(0)
  await expect(done).not.toHaveClass(/has-workers/)
})

test('Enter on a subagent control opens nothing but what it names, even with its chat selected', async ({ page }) => {
  await openPanel(page, 'helpers')
  const opens: unknown[] = []
  page.on('request', (request) => {
    if (request.url().endsWith('/api/open')) opens.push(request.postDataJSON())
  })
  const parent = row(page, 'Rename chats')
  await parent.hover()
  await expect(selected(page)).toContainText('Rename chats')

  await parent.getByRole('button', { name: '▸ 7 subagents' }).focus()
  await page.keyboard.press('Enter')
  await expect(parent.getByRole('button', { name: '▾ 7 subagents' })).toHaveAttribute('aria-expanded', 'true')
  await page.getByRole('button', { name: '+2 more' }).focus()
  await page.keyboard.press('Enter')
  await expect(page.locator('.helper-row')).toHaveCount(7)
  await expect(selected(page)).toContainText('Rename chats')

  const codex = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await page.locator('.helper-row').filter({ hasText: 'Review #3511' }).focus()
  await page.keyboard.press('Enter')
  await codex
  // Both opens of one key press would leave together; the reload comes after them.
  await page.goto('/panel.html')
  expect(opens).toEqual([{ tool: 'codex', id: 'run-3511', title: 'Review #3511: local app chats' }])
})

const pickBanner = (page: Page) => page.getByRole('region', { name: 'Send the copied text' })

test('a copied web page does not promise Markdown in the banner, since the server decides', async ({ page }) => {
  await openPanel(page, 'markdown-clipboard')
  await page.keyboard.press('Meta+Shift+KeyV')

  await expect(pickBanner(page)).toContainText('Click a chat or press Enter to paste these 12 words there')
  await expect(pickBanner(page)).not.toContainText('Markdown')
  await expect(pickBanner(page)).toContainText('Release notes')
})

test('Cmd+Shift+V picks a conversation for the copied text, and Enter sends it there', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('Meta+Shift+KeyV')

  await expect(pickBanner(page)).toContainText('Click a chat or press Enter to paste these 14 words there')
  await expect(page.locator('#pick-preview')).toHaveText(/^Fix the flaky login test\./)
  // Only this machine's conversations, and no Archived: those cannot take the text.
  await expect(page.getByRole('button', { name: 'Local' })).toHaveAttribute('aria-pressed', 'true')
  await expect(groupTitle(page, 'Archived')).toHaveCount(0)
  await expect(row(page, 'Write the onboarding guide')).toHaveCount(0)
  await expect(selected(page)).toContainText('Approve the database migration')

  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toContainText('Draft the release notes')
  const copied = await (await page.request.get('/api/clipboard')).json()
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'))
  await page.keyboard.press('Enter')
  expect((await sent).postDataJSON()).toEqual({ tool: 'codex', id: 'reply-1', hash: copied.hash })

  await expect(pickBanner(page)).toBeHidden()
  const calls = await calledPaths(page)
  expect(calls).toContain('/api/panel/hide')
  expect(calls).not.toContain('/api/open')
  expect(calls).not.toContain('/api/panel/show')
})

test('pick mode starts on the one row the text can be typed into even from another focused row', async ({ page }) => {
  await openPanel(page, 'one-terminal')
  await page.keyboard.press('Tab')
  await expect(row(page, 'Approve the database migration')).toBeFocused()
  await page.keyboard.press('Meta+Shift+KeyV')

  await expect(selected(page)).toContainText('Plan the sync dry run')
  expect(await calledPaths(page)).not.toContain('/api/send')
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'))
  await page.keyboard.press('Enter')
  expect((await sent).postDataJSON()).toMatchObject({ tool: 'claude', id: 'active-2' })
})

test('Space sends the copied text to the focused picker row', async ({ page }) => {
  await openPanel(page, 'one-terminal')
  await page.keyboard.press('Meta+Shift+KeyV')
  await expect(selected(page)).toContainText('Plan the sync dry run')
  await page.keyboard.press('Tab')
  await expect(row(page, 'Plan the sync dry run')).toBeFocused()

  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'), { timeout: 5000 })
  await page.keyboard.press('Space')
  expect((await sent).postDataJSON()).toMatchObject({ tool: 'claude', id: 'active-2' })
})

test('Space chooses the focused row as the mailbox recipient', async ({ page }) => {
  await openPanel(page, 'mailbox')
  await composeMailbox(page)
  const recipient = row(page, 'Draft the tests')
  await recipient.focus()
  await page.keyboard.press('Space')
  await expect(mailboxTo(page)).toHaveValue(`codex:${mailboxTarget}`)
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('a double click sends once, and Escape while the chip flies takes the send back', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('Meta+Shift+KeyV')
  await row(page, 'Draft the release notes').dblclick()
  await expect(pickBanner(page)).toBeHidden()
  await expect.poll(async () => (await calledPaths(page)).filter((path) => path === '/api/send').length).toBe(1)
  await page.waitForTimeout(600)
  const calls = await calledPaths(page)
  expect(calls.filter((path) => path === '/api/send')).toHaveLength(1)
  expect(calls).not.toContain('/api/open')

  // With animation off nothing flies, so the send leaves at once and Escape comes too late.
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await openPanel(page)
  await expect(page.locator('html')).toHaveAttribute('data-motion', 'on')
  await page.keyboard.press('Meta+Shift+KeyV')
  await expect(pickBanner(page)).toBeVisible()
  // Escape lands the moment the chip leaves the banner.
  await page.evaluate(() => {
    const card = document.getElementById('card')!
    const watch = new MutationObserver(() => {
      if (!card.querySelector('.pick-chip')) return
      watch.disconnect()
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    watch.observe(card, { childList: true })
  })
  await page.keyboard.press('Enter')
  await expect(pickBanner(page)).toBeHidden()
  await page.waitForTimeout(600)
  expect(await calledPaths(page)).not.toContain('/api/send')
  // The row got no text, so its mark does not pulse.
  await expect(page.locator('.row.is-receiving')).toHaveCount(0)
})

test('a send that only switched to the conversation comes back to say to paste', async ({ page }) => {
  await openPanel(page)
  await pressSendShortcut(page)
  await expect(pickBanner(page)).toBeVisible()

  await clickRow(row(page, 'Fix the login redirect'))

  await expect(page.locator('#notice')).toContainText('Switched to it. Paste with Cmd+V.')
  await expectInfoNotice(page, 'What to do with the copied text')
  await expect(pickBanner(page)).toBeHidden()
  expect(await calledPaths(page)).toContain('/api/panel/show')
})

for (const [fixture, message] of [
  ['send-failure', 'agnostic-ai serve did not answer in time.'],
  ['switch-failure', 'Cursor runs in an app that cannot be brought forward. The text is on the clipboard: paste it with Cmd+V.'],
]) {
  test(`a send that neither typed nor switched (${fixture}) comes back as an error`, async ({ page }) => {
    await openPanel(page, fixture)
    await pressSendShortcut(page)
    await expect(pickBanner(page)).toBeVisible()

    await clickRow(row(page, 'Fix the login redirect'))

    await expect(noticeCard(page)).toContainText(message)
    await expectErrorNotice(page, 'Why nothing was typed')
  })
}

test('nothing copied keeps pick mode closed and says why', async ({ page }) => {
  await openPanel(page, 'empty-clipboard')
  await page.keyboard.press('Meta+Shift+KeyV')

  await expect(page.locator('#toast')).toHaveText('Nothing to send: copy some text first.')
  await expect(page.locator('#toast')).toHaveAttribute('role', 'alert')
  await expect(page.locator('#toast .tone-icon')).toBeVisible()
  await expect(pickBanner(page)).toBeHidden()
})

test('Escape leaves pick mode first, and a second Escape closes the list', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('Meta+Shift+KeyV')
  await expect(pickBanner(page)).toBeVisible()

  await page.keyboard.press('Escape')
  await expect(pickBanner(page)).toBeHidden()
  await expect(groupTitle(page, 'Archived')).toHaveCount(1)
  expect(await calledPaths(page)).not.toContain('/api/panel/hide')

  await page.keyboard.press('Escape')
  await expect.poll(() => calledPaths(page)).toContain('/api/panel/hide')
})

test('a clipboard that changed since the banner showed it sends nothing and refreshes the banner', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('Meta+Shift+KeyV')
  await expect(pickBanner(page)).toContainText('Click a chat or press Enter to paste these 14 words there')

  expect((await page.request.post('/dev/clipboard', { data: { text: 'Two words' } })).ok()).toBe(true)
  await page.keyboard.press('Enter')

  await expect(page.locator('#notice')).toContainText('The copied text changed. Check the new text, then send again.')
  await expectErrorNotice(page, 'Why nothing was sent')
  await expect(pickBanner(page)).toContainText('Click a chat or press Enter to paste these 2 words there')
  expect(await calledPaths(page)).not.toContain('/api/send')
})

test('a search in pick mode never offers an archived chat, and Enter then sends nothing', async ({ page }) => {
  await openPanel(page)
  await page.getByLabel('Search every conversation').fill('go version')
  await expect(row(page, 'Bump the Go version')).toHaveCount(1)
  await pressSendShortcut(page)
  await expect(pickBanner(page)).toBeVisible()
  await page.getByLabel('Search every conversation').fill('go version')

  // The search's answer is in once the list says nothing matches.
  await expect(page.locator('#list > .empty')).toContainText('Nothing matches')
  await expect(page.locator('#summary')).toHaveText('No matches')
  await expect(groupTitle(page, 'Archived')).toHaveCount(0)
  await expect(row(page, 'Bump the Go version')).toHaveCount(0)
  await page.keyboard.press('Enter')
  await expect(pickBanner(page)).toBeVisible()

  await page.getByLabel('Search every conversation').fill('login')
  await expect(rows(page)).toHaveCount(1)
  await expect(row(page, 'Fix the login redirect')).toBeVisible()
  await expect(page.locator('#summary')).toHaveText('1 match')
  const calls = await calledPaths(page)
  expect(calls).not.toContain('/api/send')
  expect(calls).not.toContain('/api/open')
})

test.describe('one prompt for several chats', () => {
  const promptPanel = (page: Page) => page.locator('#prompt-panel')

  test.beforeEach(async ({ page }) => {
    await openPanel(page, 'prompt-chats')
    const select = page.locator('#prompt-select')
    await expect(select).toBeInViewport({ ratio: 1 })
    await select.click()
    await expect(promptPanel(page)).toBeVisible()
  })

  test('a native Quit request leaves the prompt draft available after Cancel', async ({ page }) => {
    const panel = promptPanel(page)
    await panel.getByRole('checkbox', { name: /Draft the release notes/ }).check()
    await panel.getByRole('button', { name: 'Write prompt' }).click()
    await panel.locator('#prompt-text').fill('Review the plan')
    await page.request.post('/dev/ask-quit')
    const question = page.getByRole('alertdialog', { name: 'Quit Agnostic Companion?' })
    await question.getByRole('button', { name: 'Cancel' }).click()
    await page.locator('#prompt-select').click()
    await expect(panel.locator('#prompt-text')).toHaveValue('Review the plan')
  })

  test('only eligible chats can be selected and a draft survives editing recipients', async ({ page }) => {
    const panel = promptPanel(page)
    const write = panel.getByRole('button', { name: 'Write prompt' })
    await expect(write).toBeDisabled()
    await expect(panel.getByRole('checkbox', { name: /Approve the database migration/ })).toBeDisabled()
    const working = panel.getByRole('checkbox', { name: /Refactor the search index/ })
    await working.check()
    await expect(panel).toContainText('Working')
    await expect(write).toBeEnabled()
    await working.uncheck()
    const notes = panel.getByRole('checkbox', { name: /Draft the release notes/ })
    await notes.press('Space')
    await expect(notes).toBeChecked()
    await write.click()
    await expect(panel.locator('#prompt-search')).toBeHidden()
    const input = panel.locator('#prompt-text')
    await input.fill('Report progress')
    await input.press('Escape')
    await expect(notes).toBeChecked()
    await panel.getByRole('checkbox', { name: /Plan the sync dry run/ }).check()
    await write.click()
    await expect(input).toHaveValue('Report progress')
    await panel.getByRole('button', { name: /Remove Draft the release notes/ }).click()
    await expect(panel.getByRole('button', { name: 'Send to 1 chat' })).toBeVisible()
    await panel.getByRole('button', { name: 'Edit chats' }).click()
    await expect(notes).not.toBeChecked()
    await page.keyboard.press('Escape')
    await expect(panel).toBeHidden()
    expect(await calledPaths(page)).not.toContain('/api/prompt')
    expect(await calledPaths(page)).not.toContain('/api/open')
  })

  test('a working chat that loses readiness is marked before sending', async ({ page }) => {
    const panel = promptPanel(page)
    await panel.getByRole('checkbox', { name: /Refactor the search index/ }).check()
    await panel.getByRole('button', { name: 'Write prompt' }).click()
    await panel.locator('#prompt-text').fill('Review the plan')
    const send = panel.getByRole('button', { name: 'Send to 1 chat' })
    await expect(send).toBeEnabled()
    await page.request.post('/dev/fixture', { data: { name: 'mixed' } })
    await expect(panel.locator('.prompt-status')).toHaveText('Not ready')
    await expect(send).toBeDisabled()
  })

  test('search keeps selections and a refresh cannot silently change recipients', async ({ page }) => {
    const panel = promptPanel(page)
    await panel.getByRole('checkbox', { name: /Draft the release notes/ }).check()
    await panel.getByLabel('Search chats').fill('login')
    await panel.getByRole('checkbox', { name: /Fix the login redirect/ }).check()
    await panel.getByRole('button', { name: 'Write prompt' }).click()
    await panel.locator('#prompt-text').fill('Report progress.')
    const send = panel.getByRole('button', { name: 'Send to 2 chats' })
    await expect(send).toBeEnabled()
    await page.request.post('/dev/fixture', { data: { name: 'empty' } })
    await expect(send).toBeDisabled()
    await expect(panel).toContainText('Draft the release notes')
    await expect(panel).toContainText('Fix the login redirect')
    await expect(panel.locator('#prompt-text')).toHaveValue('Report progress.')
  })

  test('Enter adds a line and only an explicit send submits the same prompt once per chat', async ({ page }) => {
    const panel = promptPanel(page)
    const requests: unknown[] = []
    page.on('request', request => {
      if (request.url().endsWith('/api/prompt')) requests.push(request.postDataJSON())
    })
    await panel.getByRole('checkbox', { name: /Draft the release notes/ }).check()
    await panel.getByRole('checkbox', { name: /Plan the sync dry run/ }).check()
    await panel.getByRole('button', { name: 'Write prompt' }).click()
    const send = panel.getByRole('button', { name: 'Send to 2 chats' })
    await expect(send).toBeDisabled()
    await expect(send).toBeInViewport({ ratio: 1 })
    const input = panel.locator('#prompt-text')
    await input.fill('Report progress.')
    await input.press('Enter')
    await input.pressSequentially('List blockers.')
    const text = 'Report progress.\nList blockers.'
    await expect(input).toHaveValue(text)
    expect(requests).toEqual([])
    await send.click()
    await expect(panel.getByText('Sent', { exact: true })).toHaveCount(2)
    await panel.getByRole('button', { name: 'Done' }).click()
    await expect(panel).toBeHidden()
    expect(requests).toHaveLength(2)
    expect(requests).toContainEqual({ tool: 'codex', id: 'notes', text })
    expect(requests).toContainEqual({ tool: 'claude', id: 'sync', text })
    expect(await calledPaths(page)).not.toContain('/api/send')
  })

  test('retry skips successes and interrupted requests whose delivery is unknown', async ({ page }) => {
    const panel = promptPanel(page)
    const sent: string[] = []
    await page.route('**/api/prompt', async route => {
      const { id } = route.request().postDataJSON()
      sent.push(id)
      if (id === 'notes') return route.abort()
      if (id === 'sync' && sent.length <= 3) return route.fulfill({ json: { sent: false, message: 'Chat is busy.' } })
      await route.continue()
    })
    for (const name of [/Draft the release notes/, /Plan the sync dry run/, /Fix the login redirect/]) {
      await panel.getByRole('checkbox', { name }).check()
    }
    await panel.getByRole('button', { name: 'Write prompt' }).click()
    await panel.locator('#prompt-text').fill('List blockers.')
    await panel.getByRole('button', { name: 'Send to 3 chats' }).click()
    await expect(panel.getByText('Not sent', { exact: true })).toBeVisible()
    await expect(panel.getByText('Check chat', { exact: true })).toBeVisible()
    const retry = panel.getByRole('button', { name: /Retry 1 unsent/ })
    await retry.click()
    await expect(panel.getByText('Sent', { exact: true })).toHaveCount(2)
    await expect(panel.getByText('Check chat', { exact: true })).toBeVisible()
    await expect(retry).toBeHidden()
    expect(sent.slice(0, 3).sort()).toEqual(['login', 'notes', 'sync'])
    expect(sent.slice(3)).toEqual(['sync'])
  })

  test('an unconfirmed submission offers no retry', async ({ page }) => {
    const panel = promptPanel(page)
    await page.route('**/api/prompt', route => route.fulfill({ json: { sent: false, uncertain: true, message: 'No confirmation.' } }))
    await panel.getByRole('checkbox', { name: /Draft the release notes/ }).check()
    await panel.getByRole('button', { name: 'Write prompt' }).click()
    await panel.locator('#prompt-text').fill('List blockers.')
    await panel.getByRole('button', { name: 'Send to 1 chat' }).click()
    await expect(panel.getByText('Check chat', { exact: true })).toBeVisible()
    await expect(panel.getByRole('button', { name: 'Done' })).toBeVisible()
    await expect(panel.getByRole('button', { name: /Retry/ })).toHaveCount(0)
  })
})

/** Stands in for the send shortcut, pressed in another app. */
async function pressSendShortcut(page: Page) {
  expect((await page.request.post('/dev/send-shortcut')).ok()).toBe(true)
}

test('the send shortcut sends straight to the one row the text can be typed into, then hides the list', async ({ page }) => {
  await openPanel(page, 'one-terminal')
  const copied = await (await page.request.get('/api/clipboard')).json()
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'))

  await pressSendShortcut(page)

  expect((await sent).postDataJSON()).toEqual({ tool: 'claude', id: 'active-2', hash: copied.hash })
  await expect(pickBanner(page)).toBeHidden()
  const calls = await calledPaths(page)
  expect(calls).toContain('/api/panel/hide')
  expect(calls).not.toContain('/api/open')
  expect(calls).not.toContain('/api/panel/show')
})

test('the send shortcut sends a copied web page straight to the one row as Markdown', async ({ page }) => {
  await openPanel(page, 'one-terminal-markdown')
  await page.evaluate(() => {
    const seen = { named: false }
    ;(window as unknown as { seen: typeof seen }).seen = seen
    new MutationObserver(() => {
      if (document.getElementById('pick-title')?.textContent === 'Sending to Plan the sync dry run') seen.named = true
    }).observe(document.getElementById('card')!, { childList: true, subtree: true, characterData: true })
  })
  const copied = await (await page.request.get('/api/clipboard')).json()
  expect(copied.format).toBeUndefined()
  const sent = page.waitForResponse((response) => response.url().endsWith('/api/send'))

  await pressSendShortcut(page)

  const answer = await sent
  expect(answer.request().postDataJSON()).toEqual({ tool: 'claude', id: 'active-2', hash: copied.hash })
  expect((await answer.json()).message).toBe('Typed the Markdown into the Ghostty tab that runs it. Press Enter there to send it.')
  await expect(pickBanner(page)).toBeHidden()
  expect(await page.evaluate(() => (window as unknown as { seen: { named: boolean } }).seen.named)).toBe(true)
})

test('the send shortcut with no row to type into opens pick mode and sends nothing', async ({ page }) => {
  await openPanel(page)
  await page.getByLabel('Search every conversation').fill('login')
  await expect(rows(page)).toHaveCount(1)

  await pressSendShortcut(page)

  await expect(pickBanner(page)).toContainText('Click a chat or press Enter to paste these 14 words there')
  await expect(page.getByLabel('Search every conversation')).toHaveValue('')
  await expect(selected(page)).toContainText('Approve the database migration')
  await page.waitForTimeout(600)
  expect(await calledPaths(page)).not.toContain('/api/send')
})

test('the send shortcut with several rows to type into opens pick mode on the first and waits for Enter', async ({ page }) => {
  await openPanel(page, 'two-terminals')

  await pressSendShortcut(page)

  await expect(pickBanner(page)).toContainText('Click a chat or press Enter to paste these 14 words there')
  await expect(selected(page)).toContainText('Refactor the search index')
  await page.waitForTimeout(600)
  expect(await calledPaths(page)).not.toContain('/api/send')
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'))
  await clickRow(row(page, 'Plan the sync dry run'))
  expect((await sent).postDataJSON()).toMatchObject({ tool: 'claude', id: 'active-2' })
})

test('the send shortcut with a clipboard that cannot be read says so and opens no pick mode', async ({ page }) => {
  await openPanel(page)
  await page.route('**/api/clipboard', (route) => route.abort())

  await pressSendShortcut(page)

  await expect(page.locator('#toast')).toHaveText('Could not read the copied text. The companion could not reach its own shell.')
  await expect(page.locator('#toast')).toHaveAttribute('role', 'alert')
  await expect(pickBanner(page)).toBeHidden()
  expect(await calledPaths(page)).not.toContain('/api/send')
})

test('the header has no clipboard button', async ({ page }) => {
  await openPanel(page)
  await expect(page.locator('.head button')).toHaveCount(3)
  await expect(page.locator('.head').getByRole('button', { name: /copied text/i })).toHaveCount(0)
})

test('in pick mode Enter does nothing while a search is on its way, and its answer selects a row it offers', async ({ page }) => {
  await openPanel(page)
  await page.route('**/api/inbox?q=*', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 800))
    await route.continue()
  })
  await pressSendShortcut(page)
  await expect(selected(page)).toContainText('Approve the database migration')

  await page.getByLabel('Search every conversation').fill('login')
  await expect(page.locator('#summary')).toHaveText('Searching…')
  expect(await rows(page).count()).toBe(0)
  await page.keyboard.press('Enter')
  await expect(row(page, 'Fix the login redirect')).toBeVisible()
  expect(await calledPaths(page)).not.toContain('/api/send')

  await expect(selected(page)).toContainText('Fix the login redirect')
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'))
  await page.keyboard.press('Enter')
  expect((await sent).postDataJSON()).toMatchObject({ tool: 'cursor', id: 'active-1' })
})

test('the send shortcut does not send straight to a row in a folded group, and opens the picker instead', async ({ page }) => {
  await openPanel(page, 'one-terminal')
  await groupTitle(page, 'Active').click()
  await expect(row(page, 'Plan the sync dry run')).toHaveCount(0)

  await pressSendShortcut(page)

  await expect(pickBanner(page)).toContainText('Click a chat or press Enter to paste these 14 words there')
  await expect(row(page, 'Plan the sync dry run')).toHaveCount(0)
  await page.waitForTimeout(600)
  expect(await calledPaths(page)).not.toContain('/api/send')
})

test('a clipboard that cannot be read when a picked row sends says so plainly and sends nothing', async ({ page }) => {
  await openPanel(page)
  await pressSendShortcut(page)
  await expect(pickBanner(page)).toBeVisible()
  await page.route('**/api/clipboard', (route) => route.abort())

  await page.keyboard.press('Enter')

  await expect(page.locator('#toast')).toHaveText('Could not read the copied text. The companion could not reach its own shell.')
  expect(await calledPaths(page)).not.toContain('/api/send')
})

test('the send shortcut with nothing copied says so and opens no pick mode', async ({ page }) => {
  await openPanel(page, 'empty-clipboard')

  await pressSendShortcut(page)

  await expect(page.locator('#toast')).toHaveText('Nothing to send: copy some text first.')
  await expect(pickBanner(page)).toBeHidden()
  expect(await calledPaths(page)).not.toContain('/api/send')
})

test('Archived has no read state: a chat that closed unread shows no ring, no count and no Mark all as read, and can be deleted', async ({ page }) => {
  await openPanel(page, 'closed-unread')
  const resumed = row(page, 'Write the migration guide')
  await expect(resumed.locator('.state.has-unread')).toHaveCount(1)
  await expect(groupTitle(page, 'Active')).toContainText('1 unread')
  const archived = groupTitle(page, 'Archived')
  await expect(archived).toHaveAttribute('aria-expanded', 'false')
  await expect(archived).not.toContainText('unread')
  await archived.click()
  await expect(archived).not.toContainText('unread')
  await expect(page.locator('.group-head').filter({ hasText: 'Archived' }).getByRole('button', { name: 'Mark all as read' })).toHaveCount(0)
  const closed = row(page, 'Port the billing job')
  await expect(closed).not.toHaveAttribute('data-tooltip', /not read/)
  await expect(closed.locator('.state.has-unread')).toHaveCount(0)
  await closed.click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Delete permanently…' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Mark as read' })).toBeHidden()
})

test('a folded Needs you offers no Mark all as read, so no row nobody saw is marked', async ({ page }) => {
  await openPanel(page, 'needs-you')
  await expect(markAllRead(page)).toHaveCount(1)
  await groupTitle(page, 'Needs you').click()
  await expect(needsYou(page)).toHaveCount(0)
  await expect(markAllRead(page)).toHaveCount(0)

  await groupTitle(page, 'Needs you').click()
  await expect(markAllRead(page)).toHaveCount(1)
})

test('Enter opens nothing once the selected row was marked complete and folded away', async ({ page }) => {
  await openPanel(page)
  const target = row(page, 'Fix the login redirect')
  await target.hover()
  await expect(selected(page)).toContainText('Fix the login redirect')
  await completeButton(target).click()
  // The pointer leaves the list, so no other row is selected by hovering.
  await page.mouse.move(1, 1)
  await expect(target).toBeHidden()

  await page.keyboard.press('Enter')
  await page.keyboard.press('F2')
  await expect(page.getByLabel('New name')).toHaveCount(0)
  await page.waitForTimeout(300)
  const calls = await calledPaths(page)
  expect(calls).not.toContain('/api/panel/hide')
  expect(calls).not.toContain('/api/open')
})

test('mark all complete skips a row that got a reply after it was drawn', async ({ page }) => {
  await openPanel(page)
  const marks = markBodies(page)
  let first = true
  await page.route('**/api/mark*', async (route) => {
    if (first) {
      first = false
      // Plan the sync dry run gets a reply while the first mark is on its way.
      expect((await page.request.post('/dev/write', { data: { tool: 'claude', id: 'active-2' } })).ok()).toBe(true)
      await expect(needsYou(page).filter({ hasText: 'Plan the sync dry run' })).toBeVisible()
    }
    await route.continue()
  })
  await page.getByRole('button', { name: 'Mark all complete' }).click()

  await expect(groupTitle(page, 'Active')).toHaveCount(0)
  await expect(needsYou(page).filter({ hasText: 'Plan the sync dry run' })).toBeVisible()
  expect(marks).toEqual([
    { tool: 'cursor', id: 'active-1', as: 'completed' },
    { tool: 'claude', id: 'cloud-1', as: 'completed' },
  ])
})

test('a row marked complete keeps its tick until the list read after the mark arrives, then moves to Archived', async ({ page }) => {
  await openPanel(page, 'slow-reread')
  const target = row(page, 'Fix the login redirect')
  await target.hover()
  await completeButton(target).click()
  await expect(target.locator('.action.is-done')).toBeVisible()

  // The fixture answers the mark 2.5 seconds later; the tick alone lasts about half a second.
  await page.waitForTimeout(1_000)
  await expect(target.locator('.action.is-done')).toBeVisible()
  await expect(target).toBeHidden({ timeout: 3_000 })
  await groupTitle(page, 'Archived').click()
  await expect(target).toBeVisible()
})

test('a row marked complete stays where the list read after the mark shows it', async ({ page }) => {
  await openPanel(page, 'marks-ignored')
  const target = row(page, 'Fix the login redirect')
  // Drawn as the selected row, the list read after the mark matches what is on screen.
  await target.hover()
  await groupTitle(page, 'Archived').click()
  await groupTitle(page, 'Archived').click()
  await target.hover()
  await completeButton(target).click()
  await expect(target.locator('.action.is-done')).toBeVisible()

  await expect(target.locator('.action.is-done')).toHaveCount(0)
  // Archived starts folded, so a row moved there would be hidden.
  await expect(target).toBeVisible()
})

test('in pick mode a subagent row sends the copied text to its chat and opens nothing', async ({ page }) => {
  await openPanel(page, 'helpers')
  await page.keyboard.press('Meta+Shift+KeyV')
  await expect(pickBanner(page)).toBeVisible()
  await row(page, 'Rename chats').getByRole('button', { name: '▸ 7 subagents' }).click()

  const copied = await (await page.request.get('/api/clipboard')).json()
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'))
  await page.locator('.helper-row').filter({ hasText: 'Review #3511' }).click()
  expect((await sent).postDataJSON()).toEqual({ tool: 'claude', id: 'helpers-1', hash: copied.hash })
  expect(await calledPaths(page)).not.toContain('/api/open')
})

test('Enter twice in a rename sends one rename', async ({ page }) => {
  await openPanel(page)
  const renames: unknown[] = []
  let release: () => void = () => {}
  const held = new Promise<void>((done) => { release = done })
  await page.route('**/api/rename', async (route) => {
    renames.push(route.request().postDataJSON())
    await held
    await route.continue()
  })
  await row(page, 'Plan the sync dry run').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Rename…' }).click()
  const field = page.getByLabel('New name')
  await field.fill('Ship the dry run')
  await field.press('Enter')
  await expect.poll(() => renames.length).toBe(1)
  await field.press('Enter')
  release()

  await expect(row(page, 'Ship the dry run')).toBeVisible()
  expect(renames).toEqual([{ tool: 'claude', id: 'active-2', title: 'Ship the dry run' }])
})

test('a slow search finishes while new lists keep arriving', async ({ page }) => {
  await openPanel(page, 'slow-search')
  let arriving = true
  const arrivals = (async () => {
    while (arriving) {
      await page.request.post('/dev/arrive')
      await new Promise((done) => setTimeout(done, 400))
    }
  })()
  await page.getByLabel('Search every conversation').fill('release')
  // The fixture answers "release" after 1.5 seconds, while a new list arrives every 0.4 seconds.
  await expect(row(page, 'Draft the release notes')).toBeVisible({ timeout: 4_000 })
  arriving = false
  await arrivals
})

test('the selected row is marked current and said aloud while the search field keeps the keys', async ({ page }) => {
  await openPanel(page)
  const search = page.getByLabel('Search every conversation')
  await expect(search).toHaveAttribute('aria-controls', 'list')
  await expect(page.locator('[aria-activedescendant]')).toHaveCount(0)
  await expect(page.locator('#list [aria-current]')).toHaveCount(0)
  await page.keyboard.press('ArrowDown')
  await expect(search).toBeFocused()
  await expect(selected(page)).toHaveCount(1)
  await expect(selected(page)).toHaveAccessibleName('Approve the database migration')
  await expect(page.locator('#list-selection')).toHaveText('Approve the database migration')
  await page.keyboard.press('ArrowDown')
  await expect(selected(page)).toHaveAccessibleName('Draft the release notes')
  await expect(page.locator('#list-selection')).toHaveText('Draft the release notes')
})

test('the rows are list items under a list per group, and group names are headings', async ({ page }) => {
  await openPanel(page)
  const waiting = page.getByRole('list', { name: 'Needs you' })
  await expect(waiting.getByRole('listitem', { name: 'Approve the database migration' })).toBeVisible()
  await expect(page.getByRole('heading', { name: /Needs you/ }).getByRole('button')).toHaveAttribute('aria-expanded', 'true')
  await expect(page.locator('[role="option"], [role="listbox"], [aria-selected]')).toHaveCount(0)
  await expect(rows(page)).toHaveCount(await page.locator('#list .row').count())
})

test('Tab stops on the selected row once, then on its buttons, and skips the other rows', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  const target = row(page, 'Draft the release notes')
  await expect(target).toHaveAttribute('aria-current', 'true')
  const settings = page.getByRole('button', { name: 'Settings' })
  const stops: { row?: string, isRow: boolean }[] = []
  await page.keyboard.press('Tab')
  await expect(target).toBeFocused()
  for (let step = 0; step < 40 && !(await settings.evaluate((button) => button === document.activeElement)); step += 1) {
    stops.push(await page.evaluate(() => {
      const active = document.activeElement!
      const owner = active.closest<HTMLElement>('.row') ?? document.getElementById(active.closest<HTMLElement>('[data-row]')?.dataset.row ?? '')
      return { row: owner?.querySelector('.title')?.textContent ?? undefined, isRow: active.matches('.row') }
    }))
    await page.keyboard.press('Tab')
  }
  await expect(settings).toBeFocused()
  expect(stops.filter((stop) => stop.isRow)).toEqual([{ row: 'Draft the release notes', isRow: true }])
  expect(new Set(stops.flatMap((stop) => stop.row ?? []))).toEqual(new Set(['Draft the release notes']))
  expect(stops.length).toBeGreaterThan(1)
  expect(stops[1].row).toBe('Draft the release notes')
})

test('pointing at rows while the search field has focus says nothing', async ({ page }) => {
  await openPanel(page)
  await row(page, 'Draft the release notes').hover()
  await expect(selected(page)).toHaveAccessibleName('Draft the release notes')
  await row(page, 'Approve the database migration').hover()
  await expect(selected(page)).toHaveAccessibleName('Approve the database migration')
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
  await expect(page.locator('#list-selection')).toBeEmpty()
})

test('Down on a button of the last chat keeps focus on that button', async ({ page }) => {
  await openPanel(page)
  const last = page.locator('#list .row').last()
  const button = last.getByRole('button').last()
  await button.focus()
  await expect(last).toHaveAttribute('aria-current', 'true')
  await page.keyboard.press('ArrowDown')
  await expect(button).toBeFocused()
  await expect(last).toHaveAttribute('aria-current', 'true')
})

test('message threads and subagents sit in list items of their own, beside their chat', async ({ page }) => {
  await openPanel(page, 'mailbox-delivery')
  await expect(page.locator('#list').getByRole('listitem', { name: 'Message threads' }).getByRole('button').first()).toBeVisible()
  await openPanel(page, 'helpers')
  await row(page, 'Rename chats').getByRole('button', { name: '▸ 7 subagents' }).click()
  const subagents = page.locator('#list').getByRole('listitem', { name: 'Subagents' })
  await expect(subagents.locator('.helper-row')).toHaveCount(5)
  await expect(page.locator('.group-rows > :not([role="listitem"])')).toHaveCount(0)
})

test('Up and Down from the search field or a row move the selection, and Enter opens it', async ({ page }) => {
  await openPanel(page)
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowUp')
  const first = row(page, 'Approve the database migration')
  await expect(first).toHaveAttribute('aria-current', 'true')
  await expect(first).toHaveAttribute('tabindex', '0')
  await expect(page.locator('#list .row[tabindex="0"]')).toHaveCount(1)
  await page.keyboard.press('Tab')
  await expect(first).toBeFocused()
  await page.keyboard.press('ArrowDown')
  const next = row(page, 'Draft the release notes')
  await expect(next).toBeFocused()
  await expect(next).toHaveAttribute('tabindex', '0')
  await expect(first).toHaveAttribute('tabindex', '-1')
  const opened = page.waitForRequest((request) => request.url().endsWith('/api/open'))
  await page.keyboard.press('Enter')
  expect((await opened).postDataJSON()).toMatchObject({ title: 'Draft the release notes' })
})

test('the arrow keys move through the row menu in the order it shows', async ({ page }) => {
  await openArchived(page, 'archived-shared')
  await row(page, 'Ship the retry queue').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Rename…' })).toBeFocused()
  for (const name of ['Pin to top', 'Undo complete', 'Hide from agnostic-ai', 'Open on claude.ai', 'Message another session…', 'Note files this chat is working on…', 'Copy session ID']) {
    await page.keyboard.press('ArrowDown')
    await expect(page.getByRole('menuitem', { name })).toBeFocused()
  }
  await page.keyboard.press('ArrowDown')
  await expect(deleteItem(page)).toBeFocused()
})

test('the arrow keys move through the row menu and wrap around', async ({ page }) => {
  await openPanel(page)
  await row(page, 'Approve the database migration').click({ button: 'right' })
  const read = page.getByRole('menuitem', { name: 'Mark as read' })
  const rename = page.getByRole('menuitem', { name: 'Rename…' })
  const complete = page.getByRole('menuitem', { name: 'Mark complete' })
  const stop = page.getByRole('menuitem', { name: 'Stop chat…' })
  await expect(read).toBeFocused()
  const copy = page.getByRole('menuitem', { name: 'Copy session ID' })
  const mailbox = page.getByRole('menuitem', { name: 'Message another session…' })
  const claim = page.getByRole('menuitem', { name: 'Note files this chat is working on…' })
  for (const item of [rename, pinItem(page), complete, mailbox, claim, copy, stop, read]) {
    await page.keyboard.press('ArrowDown')
    await expect(item).toBeFocused()
  }
  await page.keyboard.press('ArrowUp')
  await expect(stop).toBeFocused()
  await expect(selected(page)).toContainText('Approve the database migration')
})

const stopChatDialog = (page: Page) => page.getByRole('alertdialog', { name: /^Stop "/ })

async function askToStopChat(page: Page, title: string) {
  await row(page, title).click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Stop chat…' }).click()
  return stopChatDialog(page)
}

function stopsSent(page: Page) {
  const sent: unknown[] = []
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === '/api/stop-session') sent.push(request.postDataJSON())
  })
  return sent
}

test('Stop chat shows only on a chat that runs on this computer, and asks first', async ({ page }) => {
  await openPanel(page)
  const sent = stopsSent(page)
  await row(page, 'Fix the login redirect').click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Stop chat…' })).toBeHidden()
  await page.keyboard.press('Escape')

  const dialog = await askToStopChat(page, 'Approve the database migration')
  await expect(dialog).toContainText('Stop "Approve the database migration"?')
  await expect(dialog).toContainText('Shell commands it started may keep running')
  await expect(dialog).toContainText('The transcript stays')
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  expect(sent).toEqual([])
})

test('confirming Stop chat ends the selected process and archives the chat for resuming', async ({ page }) => {
  await openPanel(page)
  const sent = stopsSent(page)
  const dialog = await askToStopChat(page, 'Approve the database migration')
  await dialog.getByRole('button', { name: 'Stop chat' }).click()

  await expect(page.getByRole('status').filter({ hasText: 'Stopped.' })).toBeVisible()
  await expect(dialog).toBeHidden()
  expect(sent).toEqual([{ tool: 'claude', id: 'waits-1', pid: 4007, procStart: 'Fri Nov 20 09:00:00 2026' }])
  const stopped = row(page, 'Approve the database migration')
  await expect(stopped).toBeHidden()
  await groupTitle(page, 'Archived').click()
  await expect(stopped).toHaveAttribute('data-tooltip', /^Resume in Terminal/)
  await stopped.click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Stop chat…' })).toBeHidden()
})

test('Stop chat asks again when the chat moves to another process', async ({ page }) => {
  await openPanel(page)
  const sent = stopsSent(page)
  const title = 'Approve the database migration'
  const dialog = await askToStopChat(page, title)
  await expect(dialog).toBeVisible()
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    const json = await response.json() as { view: ConversationsView }
    const chat = json.view.conversations.find((conversation) => conversation.id === 'waits-1')
    if (chat?.stoppable) chat.stoppable.procStart = 'replacement process'
    await route.fulfill({ response, json })
  })
  expect((await page.request.post('/dev/fixture', { data: { name: 'mixed' } })).ok()).toBe(true)
  await expect(dialog).toBeHidden()
  expect(sent).toEqual([])
  await expect(await askToStopChat(page, title)).toBeVisible()
})

test('closing and reopening the panel clears the Stop chat question', async ({ page }) => {
  await openPanel(page)
  const dialog = await askToStopChat(page, 'Approve the database migration')
  await expect(dialog).toBeVisible()
  expect((await page.request.post('/api/panel/hide')).ok()).toBe(true)
  expect((await page.request.post('/api/panel/show')).ok()).toBe(true)
  await expect(dialog).toBeHidden()
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
})

test('a late Stop chat reply leaves a second question open', async ({ page }) => {
  await openPanel(page)
  let release: () => void = () => {}
  const held = new Promise<void>((done) => { release = done })
  await page.route('**/api/stop-session', async (route) => {
    await held
    await route.continue()
  })
  try {
    const first = await askToStopChat(page, 'Approve the database migration')
    await first.getByRole('button', { name: 'Stop chat' }).click()
    await page.keyboard.press('Escape')
    const second = await askToStopChat(page, 'Refactor the search index')
    release()
    await expect(page.getByRole('status').filter({ hasText: 'Stopped.' })).toBeVisible()
    await expect(second).toHaveAccessibleName('Stop "Refactor the search index"?')
    await expect(second.getByRole('button', { name: 'Cancel' })).toBeFocused()
  } finally {
    release()
  }
})

test('a refused Stop chat says why', async ({ page }) => {
  await openPanel(page)
  await page.route('**/api/stop-session', (route) => route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: 'this chat no longer runs in a terminal here' }) }))
  const dialog = await askToStopChat(page, 'Approve the database migration')
  await dialog.getByRole('button', { name: 'Stop chat' }).click()

  await expect(page.getByText('this chat no longer runs in a terminal here')).toBeVisible()
})

test('the delete question keeps Tab on its buttons and closes on a click outside it', async ({ page }) => {
  await openArchived(page)
  const sent = deletesSent(page)
  await row(page, 'Tidy the old branches').click({ button: 'right' })
  await deleteItem(page).click()
  const cancel = deleteDialog(page).getByRole('button', { name: 'Cancel' })
  const go = deleteDialog(page).getByRole('button', { name: 'Delete permanently' })
  await expect(cancel).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(go).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(cancel).toBeFocused()
  await page.keyboard.press('Shift+Tab')
  await expect(go).toBeFocused()

  await page.getByLabel('Search every conversation').click()
  await expect(deleteDialog(page)).toBeHidden()
  expect(sent).toEqual([])
})

test('a click on the circle when the shell cannot be reached shows the trouble state', async ({ page }) => {
  await openPanel(page)
  await page.goto('/index.html')
  await expect(page.locator('#bubble')).not.toHaveClass(/is-troubled/)
  await page.route('**/api/panel/toggle', (route) => route.abort())
  const errors: Error[] = []
  page.on('pageerror', (error) => errors.push(error))
  await page.locator('#bubble').click()

  await expect(page.locator('#bubble')).toHaveClass(/is-troubled/)
  await expect(page.locator('#bubble')).toHaveAttribute('aria-label', 'Conversations: The companion could not reach its own shell.')
  expect(errors).toEqual([])
})

test('a closed list keeps its search but asks for it again only when it opens', async ({ page }) => {
  await openPanel(page)
  const search = page.getByLabel('Search every conversation')
  await search.fill('login')
  await expect(page.locator('#summary')).toHaveText('1 match')

  expect((await page.request.post('/api/panel/hide')).ok()).toBe(true)
  let searches = 0
  page.on('request', (request) => {
    if (request.url().includes('q=login')) searches += 1
  })
  for (let change = 0; change < 3; change += 1) {
    expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  }
  await page.waitForTimeout(500)
  expect(searches).toBe(0)

  const again = page.waitForRequest((request) => request.url().includes('q=login'))
  expect((await page.request.post('/api/panel/toggle')).ok()).toBe(true)
  await again
  await expect(search).toHaveValue('login')
  await expect(rows(page)).toHaveCount(1)
  expect(searches).toBe(1)
})

test('a search a new list made stale does not run again once the list closes', async ({ page }) => {
  await openPanel(page, 'slow-search')
  const search = page.getByLabel('Search every conversation')
  const asked = page.waitForRequest((request) => request.url().includes('q=release'))
  await search.fill('release')
  await asked
  let searches = 0
  page.on('request', (request) => {
    if (request.url().includes('q=release')) searches += 1
  })
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  expect((await page.request.post('/api/panel/hide')).ok()).toBe(true)
  // The fixture answers "release" 1.5 seconds after it was asked.
  await page.waitForTimeout(2_500)
  expect(searches).toBe(0)
})

test('a rename during a slow search is not undone by the search that was already on its way', async ({ page }) => {
  await openPanel(page, 'slow-search')
  await page.getByLabel('Search every conversation').fill('release')
  await expect(row(page, 'Draft the release notes')).toBeVisible({ timeout: 4_000 })
  await row(page, 'Draft the release notes').click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Rename…' }).click()
  await page.getByLabel('New name').fill('Draft the release plan')

  // A new list starts the search again; its answer holds the old name.
  const again = page.waitForRequest((request) => request.url().includes('q=release'))
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await again
  await page.getByLabel('New name').press('Enter')
  await expect(row(page, 'Draft the release plan')).toBeVisible()
  // The fixture answers "release" 1.5 seconds after it was asked; the old name must not come back meanwhile.
  const titles = new Set<string>()
  for (const end = Date.now() + 3_500; Date.now() < end; await page.waitForTimeout(100)) {
    for (const title of await page.locator('#list .row .title').allTextContents()) titles.add(title)
  }
  expect([...titles]).toEqual(['Draft the release plan'])
  await expect(row(page, 'Draft the release plan')).toBeVisible()
})

test('a click on the circle that works after one that failed clears the trouble state', async ({ page }) => {
  await openPanel(page)
  await page.goto('/index.html')
  await page.route('**/api/panel/toggle', (route) => route.abort())
  await page.locator('#bubble').click()
  await expect(page.locator('#bubble')).toHaveClass(/is-troubled/)

  await page.unroute('**/api/panel/toggle')
  await page.locator('#bubble').click()
  await expect(page.locator('#bubble')).not.toHaveClass(/is-troubled/)
})

test('in pick mode a subagent row says it pastes into its chat', async ({ page }) => {
  await openPanel(page, 'helpers')
  const helper = page.locator('.helper-row').filter({ hasText: 'Review #3511' })
  await row(page, 'Rename chats').getByRole('button', { name: '▸ 7 subagents' }).click()
  await expect(helper).toHaveAttribute('title', 'Open this Codex thread')
  await page.keyboard.press('Meta+Shift+KeyV')
  await expect(pickBanner(page)).toBeVisible()
  await expect(helper).toHaveAttribute('title', 'Paste the copied text into the chat it runs in')
})

const mailboxMessage = (page: Page, text: string) => mailboxThread(page).locator('article.mailbox-message', { hasText: text })

test('a held message goes out only after approval', async ({ page }) => {
  await openPanel(page, 'mailbox-delivery')
  await expect(mailboxSummary(page)).toContainText('Review the message that needs your approval.')
  await mailboxSummary(page).click()
  const held = mailboxMessage(page, 'May I rebase the branch?')
  await expect(held).toContainText('Held for you')
  await expect(held.getByRole('button', { name: 'Copy message' })).toHaveCount(0)
  await expect(mailboxMessage(page, 'Did the parser tests pass?')).toContainText('Delivered')
  const approve = page.waitForRequest((request) => request.url().endsWith('/api/mailbox/approve'))
  await mailboxThread(page).getByRole('button', { name: 'Approve message', exact: true }).click()
  expect((await approve).postDataJSON()).toEqual({ thread: 'th_20261107_00000005', n: 4, action: 'approve' })
  await expect(held).toContainText('Waiting')
  await expect(await threadControl(mailboxThread(page), 'copy-4')).toBeVisible()
  await expect(mailboxSummary(page)).toContainText('Review the message that needs your approval.')
})

test('a message an agent sent shows as sent by the agent, with its stated model', async ({ page }) => {
  await openPanel(page, 'mailbox-agent')
  await mailboxSummary(page).click()
  const finding = mailboxMessage(page, 'The claims file shares the store lock.')
  await expect(finding).toContainText('Sent by the agent')
  await expect(finding).toContainText('Says it runs gpt-5.5')
})

test('an agent message is held until approved', async ({ page }) => {
  await openPanel(page, 'mailbox-agent')
  await expect(mailboxSummary(page)).toContainText('Review the message that needs your approval.')
  await mailboxSummary(page).click()
  const held = mailboxMessage(page, 'May I rename the claims helper?')
  await expect(held).toContainText('Sent by the agent')
  await expect(held).toContainText('Held for you')
  await expect(held.getByRole('button', { name: 'Copy message' })).toHaveCount(0)
  await mailboxThread(page).getByRole('button', { name: 'Approve message', exact: true }).click()
  await expect(held).toContainText('Waiting')
})

test('a handoff the agent accepted says so', async ({ page }) => {
  await openPanel(page, 'mailbox-agent')
  await mailboxSummary(page).click()
  const handoff = mailboxMessage(page, 'Take the claims tests.')
  await expect(handoff).toContainText('Accepted by the agent')
  await expect(handoff.getByRole('button', { name: 'Accept' })).toHaveCount(0)
})

test('reject shows the refusal', async ({ page }) => {
  await openPanel(page, 'mailbox-delivery')
  await mailboxSummary(page).click()
  const held = mailboxMessage(page, 'Should I drop the old fixtures?')
  await (await threadControl(mailboxThread(page), 'reject-5')).click()
  await expect(held).toContainText('Rejected')
  await expect(held.getByRole('button', { name: 'Approve' })).toHaveCount(0)
  await expect(mailboxThread(page).locator('.mailbox-refusal', { hasText: 'Refused (guard: rejected)' })).toHaveCount(2)
})

test('queue for delivery puts a staged message back', async ({ page }) => {
  await openPanel(page, 'mailbox-delivery')
  await mailboxSummary(page).click()
  const staged = mailboxMessage(page, 'Run them again with the race flag.')
  await expect(staged).toContainText('Copied or pasted by you')
  await (await threadControl(mailboxThread(page), 'queue-2')).click()
  await expect(staged).toContainText('Waiting')
  await expect(mailboxThread(page).locator('[data-mailbox-control="queue-2"]')).toHaveCount(0)
})

const tooltip = (page: Page) => page.locator('#tooltip')
const boxesOverlap = (a: { x: number, y: number, width: number, height: number }, b: { x: number, y: number, width: number, height: number }) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height

test('two shells whose commands share a long start read apart, and the hover shows each whole command', async ({ page }) => {
  await openPanel(page, 'needs-reasons')
  const twins = row(page, 'Preview the reports page')
  const lines = twins.locator('.shell-text')
  await expect(lines).toHaveCount(2)
  const [first, second] = await lines.allTextContents()
  expect(first).not.toBe(second)
  expect(first).toMatch(/^44m npm run preview.*….*\/reports\/$/)
  expect(second).toMatch(/^32m npm run preview.*….*127\.0\.0\.1$/)
  await expect(row(page, 'Deploy the staging stack').locator('.shell-command')).toHaveText(['Command hidden · pid 14477', 'Command hidden · pid 38984'])

  await lines.nth(1).hover()
  await expect(tooltip(page)).toBeVisible()
  await expect(tooltip(page)).toContainText('--base /reports/ --host 127.0.0.1')
  await expect(tooltip(page)).toContainText(/Running for 32 min, since \d\d:\d\d/)
  await expect(tooltip(page)).toContainText('PID 38983 · 2 processes')
  await expect(tooltip(page)).toHaveCSS('pointer-events', 'none')
})

test('a shell wait counts only the shells still asking, after one is kept', async ({ page }) => {
  await openPanel(page, 'needs-reasons')
  const twins = row(page, 'Preview the reports page')
  await expect(twins.locator('.needs-reason')).toHaveText('Waiting on 2 shells still running')
  await twins.getByRole('button', { name: /^Keep running: / }).first().click()
  await expect(twins.locator('.shell-warning.is-kept')).toHaveCount(1)
  await expect(twins.locator('.needs-reason')).toHaveText('Waiting on a shell still running')
  await expect(twins.locator('.shells-lead')).toHaveCount(0)
})

test('every row under Needs you says why, even one whose reply is withheld', async ({ page }) => {
  await openPanel(page, 'needs-reasons')
  const reasons = page.locator('.row.needs-you').locator('.needs-reason, .approval')
  await expect(page.locator('.row.needs-you')).toHaveCount(7)
  await expect(reasons).toHaveText([
    'Waiting on 2 shells still running',
    'Waiting on 2 shells still running',
    'Asks you a question',
    'No activity for 7m',
    'Waiting for you',
    'New reply, hidden because it may hold a password or key',
    'New reply',
  ])
  await openPanel(page, 'approvals')
  for (const needing of await page.locator('.row.needs-you').all()) {
    await expect(needing.locator('.needs-reason, .approval')).toHaveCount(1)
  }
})

test('a row tooltip stays inside the card, not only inside the window', async ({ page }) => {
  await openPanel(page, 'long-names')
  const card = (await page.locator('#card').boundingBox())!
  const first = page.locator('#list .row').first()
  const box = (await first.boundingBox())!
  for (const x of [box.width / 2, box.width - 12]) {
    await first.locator('.meta').hover({ position: { x: Math.min(x, (await first.locator('.meta').boundingBox())!.width - 2), y: 4 } })
    await expect(tooltip(page)).toBeVisible()
    const tip = (await tooltip(page).boundingBox())!
    expect(tip.x).toBeGreaterThanOrEqual(card.x)
    expect(tip.x + tip.width).toBeLessThanOrEqual(card.x + card.width)
    expect(tip.y).toBeGreaterThanOrEqual(card.y)
    expect(tip.y + tip.height).toBeLessThanOrEqual(card.y + card.height)
  }
})

test('a clipped chat title starts its hover and keyboard tooltip, and a short title stays out', async ({ page }) => {
  await openPanel(page, 'long-names')
  const long = row(page, 'Investigate why the nightly integration run')
  const title = long.locator('.title')
  const full = await title.innerText()
  expect(await title.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(true)
  await title.hover()
  await expect(tooltip(page)).toHaveText(full + '\n' + await title.getAttribute('data-tooltip'))

  await page.getByLabel('Search every conversation').focus()
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowUp')
  await expect(tooltip(page)).toHaveText(full + '\n' + await long.getAttribute('data-tooltip'))
  const short = row(page, 'Untitled conversation').locator('.title')
  expect(await short.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(false)
  await short.hover()
  await expect(tooltip(page)).toBeVisible()
  await expect(tooltip(page)).toHaveText((await short.getAttribute('data-tooltip'))!)
  await expect(tooltip(page)).not.toContainText(await short.innerText())
})

test('the row tooltip names the hovered row, never covers it, and follows a redraw under a still pointer', async ({ page }) => {
  await openPanel(page, 'needs-reasons')
  const hovered = row(page, 'Pick a chart library')
  await hovered.locator('.meta').hover()
  await expect(tooltip(page)).toBeVisible()
  await expect(tooltip(page)).toHaveText('Open in Terminal\n/Users/you/Code/agnostic-ai')
  expect(await tooltip(page).textContent()).toBe(await hovered.getAttribute('data-tooltip'))
  expect(boxesOverlap((await tooltip(page).boundingBox())!, (await hovered.boundingBox())!)).toBe(false)

  const under = row(page, 'Rotate the API keys')
  await under.locator('.meta').scrollIntoViewIfNeeded()
  const meta = (await under.locator('.meta').boundingBox())!
  const pointer = { x: meta.x + 10, y: meta.y + meta.height / 2 }
  await page.mouse.move(pointer.x, pointer.y)
  await expect(tooltip(page)).toHaveText((await under.getAttribute('data-tooltip'))!)
  expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
  await expect(row(page, 'Answer the review comments')).toBeVisible()
  // Another row now sits under the still pointer: the tooltip shows that row's text, or it closed.
  const now = await page.evaluate(({ x, y }) => {
    const tip = document.getElementById('tooltip')!
    const pointed = document.elementFromPoint(x, y)!.closest('.row')!
    const box = (element: Element) => {
      const { top, bottom } = element.getBoundingClientRect()
      return { top, bottom }
    }
    return { hidden: tip.hidden, text: tip.textContent, pointedTitle: pointed.querySelector('.title')!.textContent, pointedText: pointed.getAttribute('data-tooltip'), tip: box(tip), row: box(pointed) }
  }, pointer)
  expect(now.pointedTitle).toBe('Answer the review comments')
  expect(now.hidden).toBe(false)
  expect(now.text).toBe(now.pointedText)
  const gap = now.tip.bottom <= now.row.top ? now.row.top - now.tip.bottom : now.tip.top - now.row.bottom
  expect(gap).toBeGreaterThanOrEqual(0)
  expect(gap).toBeLessThan(10)
  await page.keyboard.press('Shift')
  await expect(tooltip(page)).toBeHidden()
  await page.mouse.move(pointer.x, pointer.y + 1)
  await expect(tooltip(page)).toBeVisible()
  await page.mouse.wheel(0, 40)
  await expect(tooltip(page)).toBeHidden()
})

test('a click on the circle opens the list on the first waiting row, past a search, a place and a folded group', async ({ page }) => {
  await openPanel(page, 'needs-reasons')
  await page.getByRole('button', { name: 'Cloud', exact: true }).click()
  await page.getByLabel('Search every conversation').fill('nothing matches this')
  await expect(page.locator('.row')).toHaveCount(0)
  expect((await page.request.post('/api/panel/hide')).ok()).toBe(true)

  expect((await page.request.post('/api/panel/toggle', { data: { jump: true } })).ok()).toBe(true)
  await expect(page.getByLabel('Search every conversation')).toHaveValue('')
  await expect(page.getByRole('button', { name: 'All', exact: true })).toHaveAttribute('aria-pressed', 'true')
  await expect(selected(page)).toContainText('Preview the reports page')
  await expect(selected(page)).toBeInViewport()

  await groupTitle(page, 'Needs you').click()
  await expect(page.locator('.row.needs-you')).toHaveCount(0)
  expect((await page.request.post('/api/panel/hide')).ok()).toBe(true)
  expect((await page.request.post('/api/panel/toggle', { data: { jump: true } })).ok()).toBe(true)
  await expect(selected(page)).toContainText('Preview the reports page')
})

test('archived rows keep Hide in their ordinary menu and Delete in its danger group without lifecycle hover buttons', async ({ page }) => {
  await openArchived(page)
  for (const title of ['Tidy the old branches', 'Sketch the pricing page', 'Bump the Go version', 'Rename the config keys']) {
    const target = row(page, title)
    await target.hover()
    await expect(target.getByRole('button', { name: /^Hide from agnostic-ai,/ })).toHaveCount(0)
    await expect(completeButton(target)).toHaveCount(0)
    await target.click({ button: 'right' })
    const hide = page.getByRole('menuitem', { name: 'Hide from agnostic-ai', exact: true })
    await expect(hide).toBeVisible()
    await expect(hide).not.toHaveClass(/is-danger/)
    await expect(deleteItem(page)).toBeVisible()
    await expect(deleteItem(page)).toHaveClass(/is-danger/)
    expect(await deleteItem(page).evaluate((item) => item.parentElement?.contains(document.getElementById('hide')))).toBe(false)
    await page.keyboard.press('Escape')
  }
})

test('an archived valuable transcript can be hidden after deletion is refused without sending a delete', async ({ page }) => {
  await openArchived(page)
  const deletes = deletesSent(page)
  const marks = markBodies(page)
  const target = row(page, 'Bump the Go version')
  const view = await (await page.request.get('/api/inbox')).json()
  const refused = view.view.conversations.find((chat: { id: string }) => chat.id === 'done-3').deleteUnsupported
  await target.click({ button: 'right' })
  await deleteItem(page).click()
  await expect(page.getByRole('region', { name: 'Why it cannot be deleted' })).toContainText(refused)
  await expect(deleteDialog(page)).toBeHidden()
  expect(deletes).toEqual([])
  await target.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Hide from agnostic-ai', exact: true }).click()
  await expect(target).toHaveCount(0)
  expect(marks).toEqual([{ tool: 'codex', id: 'done-3', as: 'hidden' }])
  expect(deletes).toEqual([])
  await page.getByLabel('Search every conversation').fill('Bump the Go version')
  await expect(rows(page)).toHaveCount(0)
})

test('folded Active keeps its bulk completion scoped to the loaded place filter', async ({ page }) => {
  await openPanel(page)
  const marks = markBodies(page)
  await page.getByRole('button', { name: 'Local', exact: true }).click()
  const active = groupTitle(page, 'Active')
  await expect(active.locator('.count')).toHaveText('2')
  await active.click()
  await expect(active).toHaveAttribute('aria-expanded', 'false')
  const all = active.locator('../..').getByRole('button', { name: 'Mark all complete', exact: true })
  await expect(all).toBeVisible()
  await all.click()
  await expect(groupTitle(page, 'Active')).toHaveCount(0)
  expect(marks).toEqual([
    { tool: 'cursor', id: 'active-1', as: 'completed' },
    { tool: 'claude', id: 'active-2', as: 'completed' },
  ])
  await page.getByRole('button', { name: 'All', exact: true }).click()
  await expect(groupTitle(page, 'Active').locator('.count')).toHaveText('1')
})

test('a dormant conflict stays in Needs you after Mark complete and offers Hide and Delete only after resolution', async ({ page }) => {
  let conflicted = true
  await page.route('**/api/inbox*', async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    const target = body.view.conversations.find((chat: { id: string }) => chat.id === 'old-2')
    if (target && conflicted) target.claimConflicts = [{ path: 'app.go', requester: { tool: 'claude', id: 'old-2' }, holder: { tool: 'codex', id: 'other' } }]
    await route.fulfill({ json: body })
  })
  await openPanel(page, 'archived')
  const target = row(page, 'Sketch the pricing page')
  await expect(target).toHaveClass(/needs-you/)
  await target.hover()
  await expect(completeButton(target)).toBeVisible()
  await target.click({ button: 'right' })
  for (const name of ['Hide from agnostic-ai', 'Delete permanently…', 'Mark as read']) await expect(page.getByRole('menuitem', { name, exact: true })).toBeHidden()
  const marks = markBodies(page)
  await page.getByRole('menuitem', { name: 'Mark complete', exact: true }).click()
  await expect.poll(() => marks).toEqual([{ tool: 'claude', id: 'old-2', as: 'completed' }])
  await expect(target.locator('.action.is-done')).toHaveCount(0)
  await expect(target).toHaveClass(/needs-you/)
  conflicted = false
  await page.request.post('/dev/arrive')
  await expect(page.locator('.row.needs-you').filter({ hasText: 'Sketch the pricing page' })).toHaveCount(0)
  await groupTitle(page, 'Archived').click()
  await target.click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Hide from agnostic-ai', exact: true })).toBeVisible()
  await expect(deleteItem(page)).toBeVisible()
})

test('a new file conflict closes an open delete confirmation without deleting', async ({ page }) => {
  let conflicted = false
  await page.route('**/api/inbox*', async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    const target = body.view.conversations.find((chat: { id: string }) => chat.id === 'done-2')
    if (target && conflicted) target.claimConflicts = [{ path: 'app.go', requester: { tool: 'claude', id: 'done-2' }, holder: { tool: 'codex', id: 'other' } }]
    await route.fulfill({ json: body })
  })
  await openArchived(page)
  const deletes = deletesSent(page)
  await row(page, 'Tidy the old branches').click({ button: 'right' })
  await deleteItem(page).click()
  await expect(deleteDialog(page)).toBeVisible()
  conflicted = true
  await page.request.post('/dev/arrive')
  await expect(row(page, 'Tidy the old branches')).toHaveClass(/needs-you/)
  await expect(deleteDialog(page)).toBeHidden()
  expect(deletes).toEqual([])
})

test('a search that finds nothing offers to clear itself, and the cursor goes back to the search', async ({ page }) => {
  await openPanel(page)
  const before = await rows(page).count()
  const search = page.getByLabel('Search every conversation')
  await search.fill('zzzz')
  await expect(page.locator('#list > .empty')).toContainText('Nothing matches')
  await page.locator('#list').getByRole('button', { name: 'Clear search' }).click()
  await expect(search).toHaveValue('')
  await expect(search).toBeFocused()
  await expect(rows(page)).toHaveCount(before)
})

test('an empty Cloud list offers All', async ({ page }) => {
  await openPanel(page, 'duplicate-projects')
  await page.getByRole('button', { name: 'Cloud', exact: true }).click()
  await expect(page.getByText('No cloud conversations')).toBeVisible()
  await page.locator('#list').getByRole('button', { name: 'Show all' }).click()
  await expect(page.getByRole('button', { name: 'All', exact: true })).toHaveAttribute('aria-pressed', 'true')
  await expect(rows(page).first()).toBeVisible()
  await expect(page.getByLabel('Search every conversation')).toBeFocused()
})

test('a search whose matches the Cloud choice hides offers All and keeps the search', async ({ page }) => {
  await openPanel(page)
  await page.getByRole('button', { name: 'Cloud', exact: true }).click()
  const search = page.getByLabel('Search every conversation')
  await search.fill('login')
  await expect(page.getByText('No cloud conversation matches')).toBeVisible()
  const showAll = page.locator('#list').getByRole('button', { name: 'Show all' })
  await showAll.focus()
  await page.keyboard.press('Enter')
  await expect(search).toHaveValue('login')
  await expect(row(page, 'Fix the login redirect')).toBeVisible()
})

test('a Cloud search says nothing about matches while older weeks are still read', async ({ page }) => {
  await openPanel(page, 'paged-search')
  await page.getByRole('button', { name: 'Cloud', exact: true }).click()
  const said: string[] = []
  await page.exposeFunction('heard', (text: string) => { said.push(text) })
  await page.evaluate(() => {
    const list = document.querySelector('#list')!
    new MutationObserver(() => {
      const head = list.querySelector('.empty strong')?.textContent
      if (head && document.querySelector('#summary')!.textContent === 'Searching…') void (window as unknown as { heard(text: string): void }).heard(head)
    }).observe(list, { childList: true, subtree: true })
  })
  await page.getByLabel('Search every conversation').fill('the')
  await expect(page.locator('#summary')).not.toHaveText('Searching…', { timeout: 8000 })
  expect(new Set(said)).toEqual(new Set(['Searching…']))
})

test('an empty Cloud search follows a match that arrives under All', async ({ page }) => {
  await openPanel(page)
  let matches = false
  await page.route('**/api/inbox?q=*', async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    if (!matches) Object.assign(body.view, { conversations: [], matches: 0 })
    await route.fulfill({ response, json: body })
  })
  await page.getByRole('button', { name: 'Cloud', exact: true }).click()
  await page.getByLabel('Search every conversation').fill('login')
  await expect(page.getByText('Nothing matches')).toBeVisible()
  matches = true
  await page.request.post('/dev/arrive')
  await expect(page.getByText('No cloud conversation matches')).toBeVisible()
})

test('a mark with subagents stays near its title and keeps them inside the row', async ({ page }) => {
  await openPanel(page, 'approvals')
  const target = page.locator('.row.has-workers').first()
  await expect(target).toBeVisible()
  const box = (await target.boundingBox())!
  const mark = (await target.locator('.state').boundingBox())!
  const title = (await target.locator('.title').boundingBox())!
  const center = mark.y + mark.height / 2
  expect(Math.abs(center - (title.y + title.height / 2))).toBeLessThanOrEqual(11)
  expect(center - 27).toBeGreaterThanOrEqual(box.y - 0.5)
  expect(center + 27).toBeLessThanOrEqual(box.y + box.height + 0.5)
})

test('a mark sits beside its title, also on a tall row, and leaves the title most of the width', async ({ page }) => {
  await openPanel(page, 'companion-approve')
  const target = row(page, 'Clean the build folder')
  const box = (await target.boundingBox())!
  const mark = (await target.locator('.state').boundingBox())!
  const title = (await target.locator('.title').boundingBox())!
  expect(box.height).toBeGreaterThan(150)
  expect(Math.abs(mark.y + mark.height / 2 - (title.y + title.height / 2))).toBeLessThanOrEqual(2)
  expect(title.x - box.x).toBeLessThanOrEqual(56)
})

test('Select stays quieter than what needs the person', async ({ page }) => {
  await openPanel(page)
  await expect(page.locator('#prompt-select')).not.toHaveCSS('color', 'rgb(240, 163, 94)')
})

test('a model name too narrow to read leaves the meta line at every width', async ({ page }) => {
  await openPanel(page, 'tokens-today')
  // Fonts differ between systems, so no single width makes the name narrow on all of them.
  const seen = await row(page, 'Refactor the search index').locator('.meta').evaluate(async (meta) => {
    const model = meta.querySelector<HTMLElement>('.meta-model')!
    const states: { dropped: boolean; whole: boolean; width: number }[] = []
    for (let width = 700; width >= 160; width -= 6) {
      ;(meta as HTMLElement).style.width = `${width}px`
      window.dispatchEvent(new Event('resize'))
      await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)))
      states.push({ dropped: model.classList.contains('is-dropped'), whole: model.clientWidth >= model.scrollWidth - 1, width: model.getBoundingClientRect().width })
    }
    return states
  })
  expect(seen[0].dropped).toBe(false)
  expect(seen.some((state) => state.dropped)).toBe(true)
  expect(seen.filter((state) => !state.dropped && !state.whole && state.width < 48)).toEqual([])
})

import { expect, test, type Page } from '@playwright/test'
import type { ConversationsView } from '../../src/contract'

// A new list changes only what is new on the page (issue #5408): a screen reader's cursor stands on an element,
// and loses its place when a redraw takes that element away or moves it.

const NOW = new Date('2026-11-07T15:30:00Z')

type Chats = ConversationsView['conversations']

async function openPanel(page: Page, fixture: string) {
  expect((await page.request.post('/dev/fixture', { data: { name: fixture } })).ok()).toBe(true)
  await page.clock.install({ time: NOW })
  await page.goto('/panel.html')
  await expect(page.locator('#list .row').first()).toBeVisible()
}

const rows = (page: Page) => page.locator('#list .row')
const row = (page: Page, title: string) => rows(page).filter({ hasText: title })

/** Answers a function that sends a new list, with one more chat, whose chats went through `change`. */
async function listSender(page: Page) {
  let change = (chats: Chats) => chats
  await page.route('**/api/inbox', async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    body.view.conversations = change(body.view.conversations)
    await route.fulfill({ response, json: body })
  })
  return async (next: typeof change = (chats) => chats) => {
    change = next
    const read = page.waitForResponse('**/api/inbox')
    expect((await page.request.post('/dev/arrive')).ok()).toBe(true)
    await read
  }
}

const rename = (id: string, title: string) => (chats: Chats) => chats.map((chat) => chat.id === id ? { ...chat, title } : chat)

/** Answers a function that lists what has left the list since, a row that only moved included. */
async function watchRemovals(page: Page) {
  const removed = await page.locator('#list').evaluateHandle((list) => {
    const removed: string[] = []
    new MutationObserver((records) => {
      for (const { removedNodes } of records) for (const node of removedNodes) removed.push(node.textContent ?? '')
    }).observe(list, { childList: true, subtree: true })
    return removed
  })
  return () => removed.jsonValue()
}

/** Answers a function that names each write to a row since: an attribute, or its content. A style only places and times its animation. */
async function watchRows(page: Page) {
  const written = await page.locator('#list').evaluateHandle((list) => {
    const written: string[] = []
    new MutationObserver((records) => {
      for (const { target, attributeName } of records) {
        const row = (target instanceof Element ? target : target.parentElement)?.closest('.row')
        if (row && attributeName !== 'style') written.push(`${row.querySelector('.title')?.textContent}: ${attributeName ?? 'content'}`)
      }
    }).observe(list, { attributes: true, characterData: true, childList: true, subtree: true })
    return written
  })
  return () => written.jsonValue()
}

test('a new line in another chat changes nothing on the chats that wait', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'companion-approve')
  await row(page, 'Clean the build folder').getByRole('button', { name: 'Approve', exact: true }).focus()
  const removed = await watchRemovals(page)
  const written = await watchRows(page)
  await sendList()
  await expect(row(page, 'Answer the review comments')).toBeVisible()
  await expect(page.locator('.group-title.is-urgent .count')).toHaveText('4')
  expect(await removed()).toEqual([])
  expect(await written()).toEqual([])
})

test('a new line in another chat leaves the mark of the chat a message is written from', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'mailbox')
  const sender = row(page, 'Review the parser')
  await sender.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Message another session…' }).click()
  await expect(sender.locator('.mailbox-tag')).toHaveText('From')
  const written = await watchRows(page)
  await sendList((chats) => chats.map((chat) => chat.title === 'Draft the tests' ? { ...chat, title: 'Draft more tests' } : chat))
  await expect(row(page, 'Draft more tests')).toBeVisible()
  await expect(sender.locator('.mailbox-tag')).toHaveText('From')
  expect((await written()).filter((line) => line.startsWith('Review the parser'))).toEqual([])
})

test('a waiting chat shows its new age in the text it had', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'companion-approve')
  const meta = row(page, 'Rename the config keys').locator('.meta')
  await expect(meta).toContainText('2m')
  const removed = await watchRemovals(page)
  await page.clock.fastForward('01:00')
  await sendList()
  await expect(meta).toContainText('3m')
  expect(await removed()).toEqual([])
})

test('a chat that moves down the list leaves the rows it passes where they are', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'mixed')
  const titles = page.locator('#list .group-rows[aria-label="Active"] .title')
  const [first, second, third] = await titles.allTextContents()
  const removed = await watchRemovals(page)
  await sendList((chats) => [...chats.filter((chat) => chat.title !== first), ...chats.filter((chat) => chat.title === first)])
  await expect(titles).toHaveText([second, third, first])
  expect(await removed()).toEqual([expect.stringContaining(first)])
})

test('a chat that moves up the list leaves the rows it passes where they are', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'mixed')
  const titles = page.locator('#list .group-rows[aria-label="Active"] .title')
  const [first, second, third] = await titles.allTextContents()
  const removed = await watchRemovals(page)
  await sendList((chats) => [...chats.filter((chat) => chat.title === third), ...chats.filter((chat) => chat.title !== third)])
  await expect(titles).toHaveText([third, first, second])
  expect(await removed()).toEqual([expect.stringContaining(third)])
})

test('the next request of a chat gets its own texts and buttons, so nothing turns into another request', async ({ page }) => {
  await openPanel(page, 'companion-approve')
  const chat = row(page, 'Webhooks v2 dashboard')
  const removed = await watchRemovals(page)
  await chat.getByRole('button', { name: 'Deny' }).click()
  await expect(chat.locator('.held-text')).toHaveText(['/Users/you/Code/kombo', 'npm test'])
  expect(await removed()).toContainEqual(expect.stringMatching(/dashboard\.tsx.*ApproveDeny/))
})

test('when a shell ends, its Stop button does not turn into the Stop of the next shell', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'stuck-shells')
  const chat = row(page, 'Refactor the search index')
  await chat.getByRole('button', { name: 'Stop shell: npm run dev' }).focus()
  const removed = await watchRemovals(page)
  await sendList((chats) => chats.map((each) => each.id === 'shells-working' ? { ...each, stuckShells: each.stuckShells?.slice(1) } : each))
  await expect(chat.locator('.shell-text')).toHaveText(['Sweeper · 45m npm run watch'])
  await expect(chat).toBeFocused()
  expect(await removed()).not.toContainEqual(expect.stringContaining('npm run watch'))
})

test('a row that stays opens the chat as the new list names it', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'mixed')
  await sendList(rename('active-2', 'Ship the sync dry run'))
  const opened = page.waitForRequest('**/api/open')
  await row(page, 'Ship the sync dry run').locator('.meta').click({ position: { x: 4, y: 4 } })
  expect((await opened).postDataJSON()).toEqual({ tool: 'claude', id: 'active-2', title: 'Ship the sync dry run' })
  await page.unrouteAll({ behavior: 'ignoreErrors' })
})

test('a row that stays shows its green tick when it is marked complete', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'mixed')
  await sendList(rename('active-2', 'Ship the sync dry run'))
  const chat = row(page, 'Ship the sync dry run')
  await chat.hover()
  await chat.getByRole('button', { name: 'Mark complete' }).click()
  await expect(chat).toHaveClass(/is-completing/)
  await expect(chat.locator('.action.is-done')).toBeVisible()
  await page.unrouteAll({ behavior: 'ignoreErrors' })
})

test('a name being typed stays open when a redraw moves its row', async ({ page }) => {
  const sendList = await listSender(page)
  await openPanel(page, 'mixed')
  const active = page.locator('#list .group-rows[aria-label="Active"] .row')
  const title = await active.last().locator('.title').innerText()
  await active.last().locator('.title').click()
  const field = page.getByLabel('New name')
  await field.fill('')
  // The list waits for the name, so the row moves only with the redraw that names the problem.
  await sendList((chats) => [...chats.filter((chat) => chat.title === title), ...chats.filter((chat) => chat.title !== title)])
  await field.press('Enter')
  await expect(active.first().getByText('Type a name, or press Escape to keep the old one.')).toBeVisible()
  await page.clock.runFor(100)
  await expect(field).toBeFocused()
})

test('what the list makes clickable has its handler as a property, which a row that stays can take over', async ({ page }) => {
  await page.addInitScript(() => {
    const listened: Node[] = []
    Object.assign(window, { listened })
    const listen = EventTarget.prototype.addEventListener
    EventTarget.prototype.addEventListener = function (this: EventTarget, ...args: Parameters<typeof listen>) {
      if (this instanceof Node) listened.push(this)
      return listen.apply(this, args)
    }
  })
  const listenedInList = () => page.evaluate(() => {
    const list = document.getElementById('list')!
    const { listened } = window as unknown as { listened: Element[] }
    return listened.filter((node) => node !== list && list.contains(node)).map((node) => node.outerHTML)
  })
  await page.clock.install({ time: NOW })
  for (const fixture of ['mixed', 'stuck-shells', 'companion-approve', 'auto-approvals', 'workers', 'mailbox', 'mailbox-claims']) {
    expect((await page.request.post('/dev/fixture', { data: { name: fixture } })).ok()).toBe(true)
    await page.goto('/panel.html')
    await expect(rows(page).first()).toBeVisible()
    for (const toggle of await page.locator('.helpers-toggle, .approved-toggle').all()) await toggle.click()
    expect(await listenedInList(), fixture).toEqual([])
  }
  await rows(page).first().locator('.title').click()
  await expect(page.getByLabel('New name')).toBeFocused()
  expect(await listenedInList(), 'the name field').toEqual([])
})

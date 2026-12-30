import { expect, test, type Page, type Locator } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { saveScreenshot } from '../helpers'

const overview = JSON.parse(readFileSync(new URL('../../src/fixtures/overview.mock.json', import.meta.url), 'utf8'))
const conversations = JSON.parse(readFileSync(new URL('../../src/fixtures/conversations.mock.json', import.meta.url), 'utf8'))

// The fixture covers the attention groups at this time in Berlin.
const NOW = new Date('2026-11-07T15:30:00Z')
test.use({ timezoneId: 'Europe/Berlin' })

interface Mocks {
  views: string[]
  opens: { body: unknown; contentType: string | undefined; session?: string }[]
}

type MockResponse = { status?: number; json?: unknown; headers?: Record<string, string> }
type Answer = MockResponse | Promise<MockResponse>
type Reply = (body: unknown) => Answer
/** Answers GET /api/views/conversations; `before` is null for the first page. */
/** Answers GET /api/views/conversations; `before` is null for the first page, and params holds the whole query. */
type Week = (before: string | null, params: URLSearchParams, tag?: string) => Answer

const opened: Reply = () => ({ json: { opened: true, message: 'Switched to the Terminal tab that runs it.' } })

// Every /api request is answered here, so no test reaches a real server
// or opens a real terminal. Routes added later win over the catch-all.
const TOOL_LABELS: Record<string, string> = { claude: 'Claude Code', codex: 'Codex', cursor: 'Cursor' }

interface Row { tool: string; app: string; title?: string; folder?: string; branch?: string; prompt?: string; reply?: string }

// The server searches every conversation: every word of q in the row's
// title, folder, branch, prompt, reply, tool or app. The mock does the same to
// whatever page a test answers with, and counts the matches.
function asTheServerSearches(json: unknown, params: URLSearchParams): unknown {
  const view = json as { conversations?: Row[]; matches?: number }
  const words = (params.get('q') ?? '').toLowerCase().split(/\s+/).filter(Boolean)
  if (!Array.isArray(view?.conversations) || words.length === 0) return json
  // A typed shell command reads "! command" on the page, so that is what matches.
  const shown = (text?: string) => (text ?? '').replace(/^\s*<bash-input>([\s\S]*?)(?:<\/bash-input>\s*)?$/, '! $1')
  const rows = view.conversations.filter((c) => {
    const text = [shown(c.title), c.folder, c.branch, shown(c.prompt), c.reply, TOOL_LABELS[c.tool], c.app].join('\n').toLowerCase()
    return words.every((word) => text.includes(word))
  })
  return { ...view, conversations: rows, matches: view.matches ?? rows.length }
}

async function mockServer(page: Page, reply: Reply = opened, week: Week = () => ({ json: conversations }), fixedTime = true): Promise<Mocks> {
  const mocks: Mocks = { views: [], opens: [] }
  if (fixedTime) await page.clock.setFixedTime(NOW)
  await page.route('**/api/**', (route) => route.fulfill({ status: 404, json: { error: 'Not mocked in this test.' } }))
  await page.route('**/api/views/overview', (route) => route.fulfill({ json: overview }))
  await page.route('**/api/health', (route) => route.fulfill({ json: { ok: true, root: '/Users/you/Products/agnostic-ai', global: false, ui: true } }))
  await page.route('**/api/views/conversations**', async (route) => {
    const url = new URL(route.request().url())
    mocks.views.push(url.search)
    const answer = await week(url.searchParams.get('before'), url.searchParams, route.request().headers()['if-none-match'])
    return route.fulfill({ status: answer.status ?? 200, json: asTheServerSearches(answer.json, url.searchParams), headers: answer.headers })
  })
  await page.route('**/api/conversations/open', async (route) => {
    const request = route.request()
    const body = request.postDataJSON()
    mocks.opens.push({ body, contentType: request.headers()['content-type'], session: request.headers()['x-agnostic-ai-session'] })
    const answer = await reply(body)
    return route.fulfill({ status: answer.status ?? 200, json: answer.json })
  })
  return mocks
}

const row = (page: Page, title: string) => page.locator('li.conversation', { has: page.getByRole('heading', { level: 3, name: title, exact: true, includeHidden: true }) })
const resumeAction = (chat: Locator) => chat.getByRole('menuitem', { name: 'Copy resume command', exact: true, includeHidden: true })
const showMore = async (chat: Locator) => { await chat.getByRole('button', { name: /^More actions for/ }).click() }
const chips = (page: Page) => page.getByRole('group', { name: 'Filter by tool' }).getByRole('button')
const chip = (page: Page, label: string) => chips(page).filter({ hasText: label })

async function expandArchived(page: Page) {
  const archived = page.locator('#conversations-archived').locator('..')
  await expect(archived).toBeVisible()
  const details = archived.locator('..')
  if (await details.getAttribute('open') === null) await archived.click()
}

/** Waits for the list by the count it states: a closed Archived group has drawn no rows yet. */
const expectLoaded = (page: Page, count: number) => expect(page.locator('.page-facts')).toHaveText(new RegExp(`^${count} conversations loaded`))

test.describe('conversations', () => {
  test('shows saved OpenCode metadata without session actions', async ({ page }) => {
    await mockServer(page, opened, () => ({ json: { ...conversations, openCodeCatalog: { sessions: [
      { sessionId: 'native-session', cwd: '/work/repo', title: 'Saved native chat', updatedAt: '2026-11-07T10:00:00Z' },
    ] } } }))
    await page.goto('/')
    const collection = page.getByRole('region', { name: /Saved OpenCode sessions/ })
    await expect(collection).toContainText('Saved native chat')
    await expect(collection).toContainText('/work/repo')
    await expect(collection).toContainText('native-session')
    await expect(collection.locator('time')).toHaveAttribute('datetime', '2026-11-07T10:00:00Z')
    await expect(collection.getByRole('button')).toHaveCount(0)
    await expect(page.getByRole('heading', { name: 'Conversations', exact: true })).toBeVisible()
  })

  test('asks again while the server is still listing OpenCode sessions', async ({ page }) => {
    let listed = false
    await mockServer(page, opened, () => {
      const openCodeCatalog = listed
        ? { sessions: [{ sessionId: 'native-session', cwd: '/work/repo', title: 'Saved native chat' }] }
        : { sessions: [], note: 'Still listing OpenCode sessions. Refresh in a moment.', loading: true }
      listed = true
      return { json: { ...conversations, openCodeCatalog } }
    })
    await page.goto('/')
    const collection = page.getByRole('region', { name: /Saved OpenCode sessions/ })
    await expect(collection).toContainText('Still listing')
    await expect(collection).toContainText('Saved native chat', { timeout: 10_000 })
  })

  test('keeps asking through several still-listing answers and a search', async ({ page }) => {
    let answers = 0
    await mockServer(page, opened, () => {
      answers++
      const openCodeCatalog = answers > 3
        ? { sessions: [{ sessionId: 'native-session', cwd: '/work/repo', title: 'Saved native chat' }] }
        : { sessions: [], note: 'Still listing OpenCode sessions. Refresh in a moment.', loading: true }
      return { json: { ...conversations, openCodeCatalog } }
    })
    await page.goto('/')
    const collection = page.getByRole('region', { name: /Saved OpenCode sessions/ })
    await expect(collection).toContainText('Still listing')
    await page.getByRole('searchbox', { name: 'Search conversations' }).fill('repo')
    await page.getByRole('searchbox', { name: 'Search conversations' }).fill('')
    await expect(collection).toContainText('Saved native chat', { timeout: 20_000 })
  })

  test('does not replay saved OpenCode sessions when a new server fails to answer', async ({ page }) => {
    let available = true
    await mockServer(page, opened, () => available ? { json: { ...conversations, openCodeCatalog: { sessions: [
      { sessionId: 'private-id', cwd: '/old-project', title: 'Private old project' },
    ] } } } : { status: 503, json: { error: 'Server unavailable.' } })
    await page.goto('/')
    await expect(page.getByText('Private old project', { exact: true })).toBeVisible()
    const nav = page.getByRole('navigation', { name: 'Configuration sections' })
    await nav.getByRole('link', { name: /^Context/ }).click()
    available = false
    await nav.getByRole('link', { name: /^Conversations/ }).click()
    await expect(page.getByText('Could not load conversations', { exact: true })).toBeVisible()
    await expect(page.getByText('Private old project', { exact: true })).toHaveCount(0)
  })

  test('opens at the root address, right after Setup health in the navigation, with chats grouped by attention', async ({ page }) => {
    const mocks = await mockServer(page)
    await page.goto('/')
    await expect(page.getByRole('heading', { level: 1, name: 'Conversations', exact: true })).toBeVisible()
    await expect(page.locator('.page-verdict')).toHaveText('7 chats need you.')
    await expect(page.locator('.page-facts .page-fact')).toHaveText(['9 conversations loaded', 'Pick up where you left off, in the tool where it lives.'])
    const nav = page.getByRole('navigation', { name: 'Configuration sections' })
    await expect(nav.getByRole('link').first()).toHaveAccessibleName(/^Setup health/)
    const conversationsLink = nav.getByRole('link').nth(1)
    await expect(conversationsLink).toHaveAccessibleName(/^Conversations/)
    await expect(conversationsLink).toHaveAttribute('aria-current', 'page')
    await expect(conversationsLink).toHaveAttribute('href', '/')
    await expect(nav.getByRole('link', { name: /^Context/ })).toHaveAttribute('href', '?view=context')

    await expect(chips(page)).toHaveText(['Claude Code', 'Codex', 'Cursor'])
    for (const button of await chips(page).all()) await expect(button).toHaveAttribute('aria-pressed', 'false')
    await expect(chip(page, 'Claude Code')).toHaveAttribute('title', 'Show Claude Code conversations.')

    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Needs you 2', 'Working 2', 'Active 2', 'Archived 3'])
    await expectLoaded(page, 9)
    await expect(page.locator('li.conversation')).toHaveCount(6)
    await expect(page.locator('.section-search-status')).toBeEmpty()
    await expect(page.getByRole('searchbox', { name: 'Search conversations' })).toHaveAttribute('title', 'Search covers every conversation, loaded or not.')
    await expect(page.getByRole('searchbox', { name: 'Search conversations' })).toHaveAccessibleDescription('Search covers every conversation, loaded or not.')
    await expect(page.getByText("That's every conversation.")).toBeVisible()
    await expect(page.getByRole('button', { name: 'Load the week before' })).toHaveCount(0)
    const workingGroup = page.getByRole('region', { name: /^Working/ })
    await expect(workingGroup.getByRole('heading', { level: 3 })).toHaveText(['Add a Conversations page to the local UI', 'Tighten the nav labels on phones'])
    await expect(page.getByRole('region', { name: /^Needs you/ }).getByRole('heading', { level: 3 })).toHaveText(['Plan the sync --scope user dry run', 'Speed up the sqlite reader'])

    const working = row(page, 'Add a Conversations page to the local UI')
    await expect(working.locator('.conversation-meta')).toHaveText('Claude Code, TerminalOpus 5.5 · highModel claude-opus-5-5, high effortagnostic-aimotechfr/conversations-tab6 min ago12.4M tokens. Tokens since midnight: 5,000 new input, 11,200,000 read from cache, 1,100,000 written to cache, 95,000 output.')
    await expect(working.locator('.conversation-model')).toHaveAttribute('title', 'Model claude-opus-5-5, high effort')
    await expect(working.locator('.conversation-model-label')).toHaveText('Opus 5.5')
    await expect(working.locator('.conversation-model > [aria-hidden="true"]')).toHaveText('Opus 5.5 · high')
    await expect(working.locator('.conversation-live')).toHaveCount(0)
    await expect(working.locator('.conversation-folder')).toHaveAttribute('title', '/Users/you/Products/agnostic-ai')
    await expect(working.locator('.conversation-prompt')).toHaveText('Last prompt: Run the e2e suite again and tell me which tests still fail.')
    // The agent's latest reply sits right under the title, above the meta line.
    await expect(working.locator('.conversation-body > :is(h3, p)')).toHaveClass([/conversation-title/, /conversation-reply/, /conversation-meta/, /conversation-prompt/])
    await expect(working.locator('.conversation-reply')).toHaveText('Latest reply: Two specs still fail: the empty state and the tool filter on phones.')
    await expect(row(page, 'Plan the sync --scope user dry run').locator('.conversation-reply')).toHaveText('Latest reply: Should the dry run list the files it would remove, or only the ones it writes?')
    await expect(row(page, 'Tighten the nav labels on phones').locator('.conversation-reply')).toHaveCount(0)
    await expandArchived(page)
    await expect(row(page, 'Nightly dependency audit').locator('.conversation-reply')).toHaveCount(0)
    await expect(row(page, 'Nightly dependency audit').locator('.conversation-withheld')).toHaveText('Latest reply: hidden, may hold a credential')
    await expect(working.getByRole('button', { name: /^Open in Terminal/ })).toHaveClass(/button-primary/)
    await expect(working.locator('.conversation-tool')).toHaveText('Claude Code, Terminal')
    await expect(working.getByRole('button', { name: 'Open in Terminal: Add a Conversations page to the local UI' })).toBeVisible()
    await expect(resumeAction(working)).toHaveCount(0)

    await expect(row(page, 'Plan the sync --scope user dry run').locator('.conversation-reason')).toHaveText('Asks you a question')
    await expect(row(page, 'Speed up the sqlite reader').locator('.conversation-reason')).toHaveText('New reply')
    await expect(row(page, 'Speed up the sqlite reader').locator('.conversation-state')).toHaveCount(0)
    await expect(row(page, 'Summarize failing CI jobs').locator('.conversation-state')).toHaveCount(0)
    await expect(row(page, 'Explain the sync --watch debounce').locator('.conversation-state')).toContainText('Unread')
    // An open chat whose tool does not say what it does shows no status chip: the group says it is open.
    const plain = row(page, 'Tighten the nav labels on phones')
    await expect(plain.locator('.conversation-live')).toHaveCount(0)
    await expect(plain.locator('.conversation-tool')).toHaveText('Cursor, Editor')
    await expect(plain.locator('.conversation-tool')).toHaveAttribute('title', 'Cursor, Editor')
    await expect(plain.locator('.conversation-model')).toHaveCount(0)
    await expect(plain.locator('.conversation-withheld')).toHaveCount(0)

    await expect(row(page, 'Explain the sync --watch debounce').locator('.conversation-withheld')).toHaveText('Last prompt: hidden, may hold a credential')
    const desktop = page.locator('li.conversation', { has: page.locator('.conversation-tool[title="Claude Code, Desktop app"]') })
    await expect(desktop.getByRole('heading', { level: 3 })).toHaveText('Untitled')
    await expect(desktop.locator('.conversation-withheld')).toHaveText('Title: hidden, may hold a credential')
    await expect(desktop.getByRole('button', { name: /^Copy/ })).toHaveCount(0)
    for (const app of ['Editor', 'Background']) await expect(page.locator(`.conversation-tool[title$=", ${app}"]`).first()).toBeAttached()
    await expect(page.locator('.conversation-live')).toHaveCount(0)
    await expect(row(page, 'Speed up the sqlite reader').getByRole('button', { name: /^Open in/ })).not.toHaveClass(/button-primary/)

    await nav.getByRole('link', { name: /^Context/ }).click()
    await expect(page).toHaveURL(/\?view=context$/)
    await expect(page.getByRole('heading', { level: 1, name: 'Context', exact: true })).toBeFocused()
    await conversationsLink.click()
    await expect(page).toHaveURL(/\/$/)
    await expect(page.getByRole('heading', { level: 1, name: 'Conversations', exact: true })).toBeFocused()
    expect(mocks.views).toEqual(['?editor=cursor', '?editor=cursor'])
  })

  test('reads full replies and prompts by keyboard on a phone', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 740 })
    const data = structuredClone(conversations)
    const chat = data.conversations[0]
    chat.reply = 'A reply with one long filename ' + 'x'.repeat(240)
    chat.prompt = '<bash-input>cat ' + 'p'.repeat(240) + '</bash-input>'
    data.conversations[1].reply = 'Done.'
    await mockServer(page, opened, () => ({ json: data }))
    await page.goto('/')
    const long = row(page, chat.title)
    for (const kind of ['reply', 'prompt']) {
      const toggle = long.getByRole('button', { name: `Show full ${kind}` })
      await toggle.focus()
      await page.keyboard.press('Tab')
      await page.keyboard.press('Shift+Tab')
      await expect(toggle).toBeFocused()
      await expect(toggle).toHaveAttribute('aria-expanded', 'false')
      const paragraph = long.locator(`.conversation-${kind}`)
      expect(await paragraph.evaluate((p) => p.scrollWidth > p.clientWidth)).toBe(true)
      await page.keyboard.press('Enter')
      await expect(long.locator(`[aria-controls="${await paragraph.getAttribute('id')}"]`)).toHaveAttribute('aria-expanded', 'true')
      expect(await paragraph.evaluate((p) => p.scrollWidth <= p.clientWidth)).toBe(true)
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    }
    await expect(row(page, data.conversations[1].title).getByRole('button', { name: 'Show full reply' })).toHaveCount(0)
  })

  test('keeps the shell action for a survivor and preserves feedback when the row moves', async ({ page }) => {
    const shell = { pid: 37, procStart: 'first-shell-start', since: '2026-11-07T14:45:00Z', command: 'npm run dev', processCount: 2 }
    const other = { pid: 38, procStart: 'second-shell-start', since: '2026-11-07T14:30:00Z', command: 'npm run preview', helperName: 'Faramir', processCount: 3 }
    const title = 'Add a Conversations page to the local UI'
    const chat = conversations.conversations.find((item: Row) => item.title === title)
    const stops: unknown[] = []
    const { views } = await mockServer(page, opened, () => ({
      json: {
        ...conversations,
        conversations: [stops.length < 2
          ? { ...chat, state: 'blocked', activity: 'working', waiting: { for: 'shell' }, stuckShells: [shell, other] }
          : { ...chat, live: false, state: 'dormant', activity: undefined }],
      },
    }))
    await page.route('**/api/conversations/stop-shell', (route) => {
      stops.push(route.request().postDataJSON())
      const survivor = stops.length === 1
        ? { pid: other.pid, procStart: other.procStart }
        : { pid: 69, procStart: 'escaped-process-start' }
      return route.fulfill({ json: { stillRunning: [survivor] } })
    })

    await page.goto('/')
    const working = row(page, title)
    await expect(working.getByText(/Faramir left a shell running for 1 hour/)).toBeVisible()
    await expect(working.locator('.conversation-live')).toHaveCount(0)
    await expect(working.getByText(other.command)).toBeVisible()
    await showMore(working)
    const stop = working.getByRole('menuitem', { name: 'Stop shell (PID 38)…' })
    await stop.click()
    const dialog = page.getByRole('dialog', { name: 'Stop this shell?' })
    await expect(dialog.getByText(other.command)).toBeVisible()
    await expect(dialog.getByText('Send a stop signal to 3 processes in this group.')).toBeVisible()
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    expect(stops).toEqual([])

    await showMore(working)
    await stop.click()
    await dialog.getByRole('button', { name: 'Stop shell', exact: true }).click()
    await expect(dialog).toHaveCount(0)
    await expect(working.getByRole('status')).toHaveText('Stop signal sent. Processes still running (PID 38).')
    await expect.poll(() => views.length).toBe(2)
    await expect(working.getByText(other.command)).toBeVisible()

    await showMore(working)
    await stop.click()
    await dialog.getByRole('button', { name: 'Stop shell', exact: true }).click()
    await expandArchived(page)
    const moved = page.getByRole('region', { name: /^Archived/ }).locator('li.conversation', { has: page.getByRole('heading', { level: 3, name: title, exact: true, includeHidden: true }) })
    await expect(moved.getByRole('status')).toHaveText('Stop signal sent. Processes still running (PID 69).')
    await expect(moved.getByText(other.command)).toHaveCount(0)
    await expect(moved.getByText(shell.command)).toHaveCount(0)
    const request = { tool: 'claude', id: chat.id, pid: other.pid, procStart: other.procStart }
    expect(stops).toEqual([request, request])
    expect(views).toHaveLength(3)
  })

  test('keeps the selected tool on reload and follows browser history', async ({ page }) => {
    await mockServer(page)
    await page.goto('/?place=local')
    const codex = chip(page, 'Codex')
    await codex.click()
    await expect(page).toHaveURL(/\?place=local&tool=codex$/)
    await page.reload()
    await expect(codex).toHaveAttribute('aria-pressed', 'true')
    await codex.click()
    await expect(page).toHaveURL(/\?place=local$/)
    await page.goBack()
    await expect(codex).toHaveAttribute('aria-pressed', 'true')
  })

  test('removes an unavailable tool from a direct link', async ({ page }) => {
    await mockServer(page)
    await page.goto('/?place=local&tool=chatgpt')
    await expect(page).toHaveURL(/\?place=local$/)
    await expect(chip(page, 'Codex')).toHaveAttribute('aria-pressed', 'false')
    await expect(page.locator('li.conversation').first()).toBeVisible()
  })

  test('filters by tool with the source chips and narrows with the search', async ({ page }) => {
    const mocks = await mockServer(page)
    await page.goto('/')
    await expandArchived(page)
    const status = page.locator('.section-search-status')
    const codex = chip(page, 'Codex')
    await codex.click()
    await expect(codex).toHaveAttribute('aria-pressed', 'true')
    await expect(page.locator('li.conversation')).toHaveCount(2)
    await expect(page.locator('li.conversation[data-tool="codex"]')).toHaveCount(2)
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Needs you 1', 'Archived 1'])
    await expect(status).toHaveText('2 of 9 loaded conversations match.')
    await expect(chips(page).getByText('All', { exact: true })).toHaveCount(0)

    const cursor = chip(page, 'Cursor')
    await cursor.click()
    await expect(cursor).toHaveAttribute('aria-pressed', 'true')
    await expect(codex).toHaveAttribute('aria-pressed', 'false')
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Working 1', 'Archived 1'])
    await cursor.click()
    await expect(cursor).toHaveAttribute('aria-pressed', 'false')
    await expect(page.locator('li.conversation')).toHaveCount(9)
    await expect(status).toBeEmpty()
    await codex.click()
    await codex.click()
    await expect(codex).toHaveAttribute('aria-pressed', 'false')
    await expect(page.locator('li.conversation')).toHaveCount(9)

    const claude = chip(page, 'Claude Code')
    await claude.focus()
    await page.keyboard.press('Enter')
    await expect(claude).toHaveAttribute('aria-pressed', 'true')
    await expect(page.locator('li.conversation')).toHaveCount(5)
    await page.keyboard.press('Space')
    await expect(claude).toHaveAttribute('aria-pressed', 'false')
    await expect(claude).toBeFocused()

    const search = page.getByRole('searchbox', { name: 'Search conversations' })
    await search.fill('SQLITE')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Speed up the sqlite reader'])
    await expect(status).toHaveText('1 conversation matches.')
    await expect(page).toHaveURL(/\?q=SQLITE$/)
    // The search goes to the server, which searches every conversation, not just the loaded weeks.
    expect(mocks.views).toContain('?editor=cursor&q=SQLITE')
    await search.fill('sync --scope user')
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Needs you 1'])
    await search.fill('website')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Explain the sync --watch debounce'])
    await search.fill('fix/ci-cache')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Summarize failing CI jobs'])
    await search.fill('immutable=1')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Speed up the sqlite reader'])
    await search.fill('Move the Settings changes')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Untitled'])
    await search.fill('measured 7 ms')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Speed up the sqlite reader'])
    await search.fill('Group the changes by section')
    await expect(page.getByRole('heading', { level: 3 })).toHaveCount(0)

    await page.getByRole('button', { name: 'Clear search', exact: true }).click()
    await expect(search).toBeFocused()
    await expect(page.locator('li.conversation')).toHaveCount(9)

    await search.fill('release')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Nightly dependency audit', 'Draft the release notes for v0.92'])
    await claude.click()
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Nightly dependency audit'])
    await expect(status).toHaveText('1 of 2 loaded conversations matches.')
    await cursor.click()
    await expect(page.locator('li.conversation')).toHaveCount(0)
    await expect(page.getByText('No conversation matches.')).toBeVisible()
    await expect(page.getByText("That's every conversation.")).toHaveCount(0)
  })

  test('explains an empty list and why no conversations were found', async ({ page }) => {
    const note = 'No Cursor chats in the configured folder.'
    const tools = [{ tool: 'cursor', label: 'Cursor', found: false, note }]
    await mockServer(page, opened, () => ({ json: { ...conversations, tools, needsYou: 0, conversations: [] } }))
    await page.goto('/')
    await expect(page.getByText('No conversations yet.', { exact: true })).toBeVisible()
    await expect(page.getByText(note, { exact: true })).toBeVisible()
    await expect(page.getByText('No conversation matches.')).toHaveCount(0)
    await expect(page.getByText("That's every conversation.")).toHaveCount(0)
  })

  test('leaves a tool the server did not find out of the filter', async ({ page }) => {
    const missing = structuredClone(conversations)
    missing.tools[2] = { tool: 'cursor', label: 'Cursor', found: false, count: 0, shown: 0, note: "No Cursor chats in /Users/you/.cursor/chats or Cursor's state.vscdb." }
    missing.conversations = missing.conversations.filter((conversation: { tool: string }) => conversation.tool !== 'cursor')
    await mockServer(page, opened, () => ({ json: missing }))
    await page.goto('/')
    await expect(chips(page)).toHaveText(['Claude Code', 'Codex'])
    await expect(page.getByText(missing.tools[2].note, { exact: true })).toBeVisible()
    await expandArchived(page)
    await expect(page.locator('li.conversation')).toHaveCount(7)
    await expect(page.locator('.section-search-status')).toBeEmpty()
    await expect(page.locator('.page-facts')).toHaveText(/^7 conversations loaded/)
  })

  test('draws a conversation under the one it was started from, only while both sit in the same group', async ({ page }) => {
    await mockServer(page)
    await page.goto('/')
    const parent = row(page, 'Add a Conversations page to the local UI')
    const child = row(page, 'Tighten the nav labels on phones')
    await expandArchived(page)
    await expect(page.locator('li.conversation.is-nested')).toHaveCount(1)
    await expect(child).toHaveClass(/is-nested/)
    await expect(child.locator('.sr-only').first()).toHaveText('Started from Add a Conversations page to the local UI')
    await expect(parent).not.toHaveClass(/is-nested/)
    // A child in another group and a child whose parent is absent stay unindented.
    await expect(row(page, 'Explain the sync --watch debounce')).not.toHaveClass(/is-nested/)
    await expect(row(page, 'Nightly dependency audit')).not.toHaveClass(/is-nested/)
    const indent = async (locator: typeof child) => (await locator.locator('.tool-avatar').boundingBox())!.x
    expect(await indent(child)).toBeGreaterThan(await indent(parent))
    const buttons = await child.getByRole('button').count()

    // Tab follows the drawn order: from the parent's link to the child's.
    await parent.getByRole('button', { name: /^Open in Terminal: / }).focus()
    await page.keyboard.press('Tab')
    await expect(parent.getByRole('button', { name: /^More actions for/ })).toBeFocused()
    await page.keyboard.press('Tab')
    await expect(child.getByRole('button', { name: 'Open in Cursor: Tighten the nav labels on phones' })).toBeFocused()

    await chip(page, 'Cursor').click()
    await expect(child).toBeVisible()
    await expect(page.locator('li.conversation.is-nested')).toHaveCount(0)
    await expect(child.getByRole('button')).toHaveCount(buttons)
    await chip(page, 'Cursor').click()

    await page.getByRole('searchbox', { name: 'Search conversations' }).fill('nav labels')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Tighten the nav labels on phones'])
    await expect(page.locator('li.conversation.is-nested')).toHaveCount(0)
  })

  test('shows a typed shell command as "! command" and hides a last prompt that repeats the title', async ({ page }) => {
    const shell = structuredClone(conversations)
    shell.conversations[3] = { ...shell.conversations[3], title: '<bash-input>gl</bash-input>', prompt: '! gl' }
    shell.conversations[4] = { ...shell.conversations[4], title: '/mcp', prompt: '/mcp', withheld: undefined }
    await mockServer(page, opened, () => ({ json: shell }))
    await page.goto('/')
    const typed = row(page, '! gl')
    await expect(typed.locator('.conversation-title code')).toHaveText('! gl')
    await expect(typed.locator('.conversation-prompt')).toHaveCount(0)
    await expect(row(page, '/mcp').locator('.conversation-prompt')).toHaveCount(0)
    await page.getByRole('searchbox', { name: 'Search conversations' }).fill('! gl')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['! gl'])
    await page.getByRole('searchbox', { name: 'Search conversations' }).fill('bash-input')
    await expect(page.getByRole('heading', { level: 3 })).toHaveCount(0)
  })

  test('keeps the primary link hover style and makes secondary actions available through the keyboard menu', async ({ page }) => {
    await mockServer(page)
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.goto('/')
    const sqlite = row(page, 'Speed up the sqlite reader')
    const open = sqlite.getByRole('button', { name: /^Open in Terminal/ })
    const look = async () => [await sqlite.evaluate((element) => getComputedStyle(element).backgroundColor), await open.evaluate((element) => getComputedStyle(element).backgroundColor)]
    const rest = await look()
    await sqlite.hover()
    const hover = await look()
    expect(hover[0]).not.toBe(rest[0])
    expect(hover[1]).not.toBe(rest[1])
    await expect(resumeAction(sqlite)).toBeHidden()
    const more = sqlite.getByRole('button', { name: /^More actions for/ })
    await more.focus()
    await page.keyboard.press('Enter')
    await expect(sqlite.getByRole('menuitem', { name: 'Mark as read', exact: true })).toBeFocused()
    await page.keyboard.press('End')
    await expect(resumeAction(sqlite)).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(more).toBeFocused()
  })

  test('asks the server to open a conversation and shows its reply', async ({ page }) => {
    let answer!: () => void
    const answered = new Promise<void>((resolve) => { answer = resolve })
    const mocks = await mockServer(page, async () => {
      await answered
      return { json: { opened: true, message: 'Switched to the Terminal tab that runs it.' } }
    })
    await page.goto('/?view=conversations')
    const live = row(page, 'Add a Conversations page to the local UI')
    const open = live.getByRole('button', { name: /^Open in Terminal/ })
    await open.click()
    await expect(open).toBeDisabled()
    await expect(live.getByRole('status')).toHaveText('Opening…')
    await open.click({ force: true })
    answer()
    await expect(live.getByRole('status')).toHaveText('Switched to the Terminal tab that runs it.')
    await expect(open).toBeEnabled()
    await expect(open).toBeFocused()
    expect(mocks.opens).toEqual([{ body: { tool: 'claude', id: '6f1c2a4e-8b3d-4c1e-9a7f-2d5e8b1c4a90', editor: 'cursor' }, contentType: 'application/json' }])
  })

  test('an unlocked tab sends its key with an open, so the server may resume the chat', async ({ page }) => {
    const mocks = await mockServer(page)
    await page.addInitScript(() => window.sessionStorage.setItem('agnostic-ai.session', 'tab-key'))
    await page.goto('/?view=conversations')
    await row(page, 'Add a Conversations page to the local UI').getByRole('button', { name: /^Open in Terminal/ }).click()
    await expect.poll(() => mocks.opens.map((open) => open.session)).toEqual(['tab-key'])
  })

  test('a guessed open keeps the selected conversation unchanged', async ({ page }) => {
    const message = 'Switched to a tab that may show this thread.'
    await mockServer(page, () => ({ json: { opened: true, guessed: true, message } }))
    await page.goto('/')
    const sqlite = row(page, 'Speed up the sqlite reader')
    const copy = resumeAction(sqlite)
    await sqlite.getByRole('button', { name: /^Open in Terminal/ }).click()

    await expect(sqlite.getByRole('status')).toHaveText(message)
    await expect(copy).toHaveCount(1)
  })

  test('keeps the local resume command after opening the cloud copy', async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    const title = 'Nightly dependency audit'
    const chat = conversations.conversations.find((item: Row) => item.title === title)
    const cloud = { id: 'cse_nightly_audit', link: 'https://claude.ai/code/cse_nightly_audit' }
    const command = `claude --resume ${chat.id}`
    const cloudMessage = 'Opened on claude.ai.'
    const localMessage = 'Resumed it in a new Terminal tab.'
    const mocks = await mockServer(page, (body) => ({
      json: { opened: true, message: (body as { id: string }).id === cloud.id ? cloudMessage : localMessage },
    }), () => ({
      json: { ...conversations, conversations: [{ ...chat, live: false, open: { ...chat.open, command }, cloud, cloudResumeCommand: 'claude --teleport session_nightly_audit' }] },
    }))
    await page.goto('/')
    await expandArchived(page)
    const shared = row(page, title)
    const copy = resumeAction(shared)
    const openCloud = shared.getByRole('menuitem', { name: 'Open on claude.ai', exact: true })
    await expect(copy).toHaveCount(1)
    await showMore(shared)
    await openCloud.click()

    await expect(shared.getByRole('status')).toHaveText(cloudMessage)
    expect(mocks.opens.map((open) => open.body)).toEqual([{ tool: 'claude', id: cloud.id, editor: 'cursor' }])
    await expect(shared.getByRole('button', { name: /^More actions for/ })).toBeFocused()
    await expect(copy).toHaveCount(1)
    await showMore(shared)
    await copy.click()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)

    await shared.getByRole('button', { name: `Open in Terminal: ${title}` }).click()
    await expect(shared.getByRole('status')).toHaveText(localMessage)
    expect(mocks.opens.at(-1)?.body).toEqual({ tool: 'claude', id: chat.id, editor: 'cursor' })
    await expect(shared.getByRole('button', { name: 'Copied', exact: true })).toHaveCount(0)
    await expect(copy).toHaveCount(0)
  })

  test('copies the Claude cloud resume command separately from opening its hosted session', async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    const command = 'claude --teleport session_parser_fix'
    const message = 'Opened on claude.ai.'
    const cloud = {
      tool: 'claude', app: 'cloud', state: 'active', id: 'cse_parser_fix', title: 'Fix the parser remotely',
      updatedAt: NOW.toISOString(), open: { kind: 'link', label: 'Open on claude.ai' },
    }
    const mocks = await mockServer(page, () => ({ json: { opened: true, message } }), () => ({
      json: { ...conversations, conversations: [
        { ...cloud, cloudResumeCommand: command },
        { ...cloud, id: 'cse_waiting', title: 'Cloud chat without a command', cloudResumeCommand: ' ' },
        { ...cloud, id: 'cse_malformed', title: 'Cloud chat with a malformed command', cloudResumeCommand: 3 },
        { ...cloud, tool: 'codex', id: 'task_remote', title: 'Codex cloud chat', cloudResumeCommand: command },
      ] },
    }))
    await page.goto('/')

    const hosted = row(page, cloud.title)
    const copy = resumeAction(hosted)
    await showMore(hosted)
    await copy.click()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)
    expect(mocks.opens).toHaveLength(0)

    for (const title of ['Cloud chat without a command', 'Cloud chat with a malformed command', 'Codex cloud chat']) {
      const other = row(page, title)
      await expect(other).toBeVisible()
      await expect(resumeAction(other)).toHaveCount(0)
    }

    await hosted.getByRole('button', { name: `Open on claude.ai: ${cloud.title}` }).click()
    await expect(hosted.getByRole('status')).toHaveText(message)
    expect(mocks.opens.map((open) => open.body)).toEqual([{ tool: 'claude', id: cloud.id, editor: 'cursor' }])
    await expect(copy).toHaveCount(1)
  })

  test('hides the resume command of a chat it opened, since it may run now', async ({ page }) => {
    let answer!: () => void
    const answered = new Promise<void>((resolve) => { answer = resolve })
    const mocks = await mockServer(page, async () => {
      await answered
      return { json: { opened: true, message: 'Resumed it in a new Terminal tab.' } }
    })
    await page.goto('/')
    const sqlite = row(page, 'Speed up the sqlite reader')
    const copy = resumeAction(sqlite)
    const open = sqlite.getByRole('button', { name: /^Open in Terminal/ })
    await open.click()
    await expect(copy).toHaveCount(0)

    answer()
    await expect(sqlite.getByRole('status')).toHaveText('Resumed it in a new Terminal tab.')
    await expect(copy).toHaveCount(0)
    // Opening keeps focus on the primary action while the resume command is withheld.
    await expect(open).toBeFocused()
    await expandArchived(page)
    await expect(resumeAction(row(page, 'Summarize failing CI jobs'))).toHaveCount(1)

    // A return to the page redraws the kept list; the chat is still not reported open, so it still offers none.
    const nav = page.getByRole('navigation', { name: 'Configuration sections' })
    await nav.getByRole('link', { name: /^Context/ }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Context', exact: true })).toBeFocused()
    await nav.getByRole('link', { name: /^Conversations/ }).click()
    await expect.poll(() => mocks.views.length).toBe(2)
    await expect(sqlite.getByRole('button', { name: /^Open in Terminal/ })).toBeVisible()
    await expect(copy).toHaveCount(0)
  })

  test('offers the command to copy when the server cannot open it', async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    const command = "cd '/Users/you/Products/agnostic-ai' && claude --resume e8a91c3f-2d47-4b6e-a0c5-71f2d9b3e864"
    const mocks = await mockServer(page, () => ({ json: { opened: false, message: 'The Claude app is not installed. Resume it in a terminal instead.', command } }))
    await page.addInitScript(() => window.localStorage.setItem('agnostic-ai.editor', 'zed'))
    await page.goto('/?view=conversations')
    const desktop = page.locator('li.conversation', { has: page.locator('.conversation-tool[title="Claude Code, Desktop app"]') })
    await desktop.getByRole('button', { name: 'Open in Claude app: Untitled' }).click()
    await expect(desktop.getByRole('status')).toHaveText('The Claude app is not installed. Resume it in a terminal instead.')
    const copy = desktop.getByRole('button', { name: 'Copy command for Untitled' })
    await expect(copy).toHaveText('Copy command')
    await copy.click()
    await expect(desktop.getByRole('button', { name: 'Copied', exact: true })).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)
    expect(mocks.opens.map((open) => open.body)).toEqual([{ tool: 'claude', id: 'e8a91c3f-2d47-4b6e-a0c5-71f2d9b3e864', editor: 'zed' }])
  })

  test('lists the working subagents under their chat, newest first, and opens the chat naming the one picked', async ({ page }) => {
    const message = "Switched to the Terminal tab that runs it. Its subagent is 'Find every caller of writeGlobal'. Use the agent rows below the prompt to switch to it."
    const mocks = await mockServer(page, () => ({ json: { opened: true, message } }))
    await page.goto('/')
    const plan = row(page, 'Plan the sync --scope user dry run')
    const subagents = plan.getByRole('list', { name: 'Subagents' }).getByRole('listitem')
    await expect(subagents).toHaveCount(2)
    await expect(subagents.locator('.conversation-helper-title')).toHaveText(['Draft the dry run tests', 'Find every caller of writeGlobal'])
    await expect(subagents.locator('.conversation-helper-meta')).toHaveText(['Claude Code · 33 min ago', 'Claude Code · Explore · 38 min ago'])
    await expandArchived(page)
    await expect(page.locator('li.conversation')).toHaveCount(9)
    await expect(row(page, 'Add a Conversations page to the local UI').getByRole('list', { name: 'Subagents' })).toHaveCount(0)

    const explore = plan.getByRole('button', { name: /^Find every caller of writeGlobal/ })
    await expect(explore).toHaveAttribute('title', 'Open the chat it runs in, and show how to reach this subagent')
    await explore.click()
    await expect(plan.getByRole('status')).toHaveText(message)
    expect(mocks.opens.map((open) => open.body)).toEqual([{ tool: 'claude', id: 'c3b8e0d2-61f4-4a9e-8d27-5e0f9a1b7c64', editor: 'cursor', helper: 'a4f1c2e9b7d3' }])
  })

  test('offers the tmux attach command when a helper opens its parent', async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    const message = 'Switched to the parent. Run this command to see its subagent.'
    const command = 'tmux -L example attach'
    const mocks = await mockServer(page, () => ({ json: { opened: true, reached: 'parent', message, command } }))
    await page.goto('/')
    const plan = row(page, 'Plan the sync --scope user dry run')
    await plan.getByRole('button', { name: /^Find every caller of writeGlobal/ }).click()

    await expect(plan.getByRole('status')).toHaveText(message)
    const copy = plan.getByRole('button', { name: /^Copy command for / })
    await expect(copy).toBeVisible()
    await copy.click()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)
    expect(mocks.opens.map((open) => open.body)).toEqual([{ tool: 'claude', id: 'c3b8e0d2-61f4-4a9e-8d27-5e0f9a1b7c64', editor: 'cursor', helper: 'a4f1c2e9b7d3' }])
  })

  test('opens a Codex subagent as its own thread', async ({ page }) => {
    const codex = structuredClone(conversations)
    codex.conversations[0].helpers = [{ tool: 'codex', id: '0199f7d4-3e21-7a90-b6c2-8d4e1f0a5b37', title: '', state: 'working', updatedAt: '2026-11-07T15:28:00Z' }]
    const mocks = await mockServer(page, opened, () => ({ json: codex }))
    await page.goto('/')
    const working = row(page, 'Add a Conversations page to the local UI')
    const thread = working.getByRole('button', { name: /^Untitled subagent/ })
    await expect(thread).toHaveAttribute('title', 'Open this Codex thread')
    await expect(thread.locator('.conversation-helper-meta')).toHaveText('Codex · 2 min ago')
    await thread.click()
    await expect(working.getByRole('status')).toHaveText('Switched to the Terminal tab that runs it.')
    expect(mocks.opens.map((open) => open.body)).toEqual([{ tool: 'codex', id: '0199f7d4-3e21-7a90-b6c2-8d4e1f0a5b37', editor: 'cursor' }])
  })

  test('names the Codex subagent on the command the server suggests for it', async ({ page }) => {
    const codex = structuredClone(conversations)
    codex.conversations[0].helpers = [{ tool: 'codex', id: '0199f7d4-3e21-7a90-b6c2-8d4e1f0a5b37', title: 'Review the parser', state: 'working', updatedAt: '2026-11-07T15:28:00Z' }]
    await mockServer(page, () => ({ json: { opened: false, message: 'Resume it in a terminal.', command: 'codex resume 0199f7d4-3e21-7a90-b6c2-8d4e1f0a5b37' } }), () => ({ json: codex }))
    await page.goto('/')
    const working = row(page, 'Add a Conversations page to the local UI')
    await working.getByRole('button', { name: /^Review the parser/ }).click()
    await expect(working.getByRole('button', { name: 'Copy command for Review the parser' })).toBeVisible()
  })

  test('keeps a subagent that waits on its own background shell listed, and says so', async ({ page }) => {
    const waits = structuredClone(conversations)
    waits.conversations[1].workingSubagents = 1
    waits.conversations[1].helpers = [
      { tool: 'claude', id: 'agentreview', title: 'Review the diff', kind: 'reviewer', state: 'working', updatedAt: '2026-11-07T14:58:00Z' },
      { tool: 'claude', id: 'agentgate', title: 'Run the full gate', state: 'waiting', updatedAt: '2026-11-07T14:52:00Z' },
    ]
    const mocks = await mockServer(page, opened, () => ({ json: waits }))
    await page.goto('/')
    const plan = row(page, 'Plan the sync --scope user dry run')
    const subagents = plan.getByRole('list', { name: 'Subagents' }).getByRole('listitem')
    await expect(subagents.locator('.conversation-helper-title')).toHaveText(['Review the diff', 'Run the full gate'])
    await expect(subagents.locator('.conversation-helper-meta')).toHaveText(['Claude Code · reviewer · 32 min ago', 'Claude Code · waiting on background work'])
    await plan.getByRole('button', { name: /^Run the full gate/ }).click()
    expect(mocks.opens.map((open) => open.body)).toEqual([{ tool: 'claude', id: 'c3b8e0d2-61f4-4a9e-8d27-5e0f9a1b7c64', editor: 'cursor', helper: 'agentgate' }])
  })

  test('lists a waiting subagent under a chat where nothing works', async ({ page }) => {
    const waits = structuredClone(conversations)
    waits.conversations[1].workingSubagents = 0
    waits.conversations[1].helpers = [{ tool: 'claude', id: 'agentgate', title: 'Run the full gate', state: 'waiting', updatedAt: '2026-11-07T14:52:00Z' }]
    await mockServer(page, opened, () => ({ json: waits }))
    await page.goto('/')
    const subagents = row(page, 'Plan the sync --scope user dry run').getByRole('list', { name: 'Subagents' }).getByRole('listitem')
    await expect(subagents.locator('.conversation-helper-meta')).toHaveText(['Claude Code · waiting on background work'])
  })

  test('shows five subagents and a button for the rest', async ({ page }) => {
    const many = structuredClone(conversations)
    many.conversations[1].helpers = Array.from({ length: 7 }, (_, index) => ({ tool: 'claude', id: `agent${index}`, title: `Subagent ${index}`, state: 'working', updatedAt: `2026-11-07T14:5${index}:00Z` }))
    await mockServer(page, opened, () => ({ json: many }))
    await page.goto('/')
    const plan = row(page, 'Plan the sync --scope user dry run')
    const subagents = plan.getByRole('list', { name: 'Subagents' }).getByRole('listitem')
    await expect(subagents.locator('.conversation-helper-title')).toHaveText(['Subagent 6', 'Subagent 5', 'Subagent 4', 'Subagent 3', 'Subagent 2'])
    await plan.getByRole('button', { name: 'Show 2 more subagents' }).click()
    await expect(subagents).toHaveCount(7)
    await expect(plan.getByRole('button', { name: /^Show \d+ more/ })).toHaveCount(0)
    // Its button went away, so the focus moves to the first subagent it showed.
    await expect(plan.getByRole('button', { name: /^Subagent 1/ })).toBeFocused()
  })

  test('shows a failed request in the status line', async ({ page }) => {
    await mockServer(page, () => ({ status: 500, json: { error: 'scan failed' } }))
    await page.goto('/?view=conversations')
    const sqlite = row(page, 'Speed up the sqlite reader')
    await sqlite.getByRole('button', { name: /^Open in Terminal/ }).click()
    await expect(sqlite.getByRole('status')).toHaveText('The server answered 500: scan failed')
    await expect(page.getByRole('heading', { level: 1, name: 'Conversations', exact: true })).toBeVisible()
  })

  test('says a static snapshot needs a running server', async ({ page }) => {
    await page.route('**/api/**', (route) => route.fulfill({ status: 404, json: { error: 'Not mocked in this test.' } }))
    await page.route('**/snapshot/overview.json', (route) => route.fulfill({ json: overview }))
    await page.goto('/?view=conversations&source=./snapshot')
    await expect(page.locator('.page-verdict')).toHaveText('Conversations need agnostic-ai running on your computer.')
    await expect(page.locator('.page-facts')).toHaveText('A static snapshot has no chats to list.')
    await expect(page.locator('li.conversation')).toHaveCount(0)
  })

  test('fits a phone screen in both themes, with a pressed chip that stands out', async ({ page }) => {
    await mockServer(page)
    await page.setViewportSize({ width: 390, height: 844 })
    for (const colorScheme of ['light', 'dark'] as const) {
      // Without motion the pressed style applies at once, so it can be read right after the click.
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.goto('/')
      await expandArchived(page)
      await expect(page.locator('li.conversation')).toHaveCount(9)
      const nav = page.getByRole('navigation', { name: 'Configuration sections' })
      for (const link of await nav.getByRole('link').all()) await expect(link).toBeInViewport({ ratio: 1 })
      await expect(nav.getByRole('link', { name: /^Conversations/ })).toHaveAttribute('aria-current', 'page')
      for (const control of [...await chips(page).all(), ...await page.locator('li.conversation .button:visible').all()]) {
        const box = (await control.boundingBox())!
        expect(box.height).toBeGreaterThanOrEqual(44)
        expect(box.x + box.width).toBeLessThanOrEqual(390)
      }
      const codex = chip(page, 'Codex')
      const style = () => codex.evaluate((element) => { const css = getComputedStyle(element); return [css.borderColor, css.backgroundColor, css.color] })
      const idle = await style()
      await codex.click()
      await expect(codex).toHaveAttribute('aria-pressed', 'true')
      const pressed = await style()
      expect(pressed.every((value, index) => value !== idle[index])).toBe(true)
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    }
  })
})

// The fixture is the first week; the week before holds two older rows and
// a later copy of one first-week row, and nothing older remains.
const NEXT = '2026-10-31T15:30:00Z'
const firstWeek = { ...structuredClone(conversations), next: NEXT }
const sqlite = conversations.conversations.find((conversation: { id: string }) => conversation.id === '0199f3a2-7c41-7d20-b8e5-3a9c1f0e6d27')
const weekBefore = {
  schemaVersion: 'conversations/v1',
  generatedAt: '2026-11-07T15:30:00Z',
  from: '2026-10-24T15:30:00Z',
  to: NEXT,
  tools: [
    { tool: 'claude', label: 'Claude Code', found: true, count: 37, shown: 1 },
    { tool: 'codex', label: 'Codex', found: true, count: 14, shown: 2 },
    { tool: 'cursor', label: 'Cursor', found: true, count: 5, shown: 0 },
  ],
  conversations: [
    { ...sqlite, title: 'Speed up the sqlite reader, measured' },
    {
      tool: 'codex', app: 'cli', id: '0199b0d4-6e21-7a58-9c03-2f7d1e8b4a65', title: 'Port the docs search to Pagefind',
      folder: '/Users/you/Products/website', branch: 'docs/pagefind', updatedAt: '2026-10-29T11:20:00Z',
      opening: ['Replace the docs search index with Pagefind.'], prompt: 'Keep the old index until the new one ships.',
      open: { kind: 'terminal', label: 'Open in Terminal', command: "cd '/Users/you/Products/website' && codex resume 0199b0d4-6e21-7a58-9c03-2f7d1e8b4a65" },
    },
    {
      tool: 'claude', app: 'cli', id: '5a0e3f8c-9d21-4b7a-8c64-e2f1a7d09b38', title: '', updatedAt: '2026-10-27T19:34:00Z',
      prompt: 'What does the --scope user flag change for sync?',
      open: { kind: 'terminal', label: 'Open in Terminal', command: 'claude --resume 5a0e3f8c-9d21-4b7a-8c64-e2f1a7d09b38' },
    },
  ],
}
const FIRST_REQUEST = '?editor=cursor'
const OLDER_REQUEST = `?editor=cursor&before=${encodeURIComponent(NEXT)}`

const weeks: Week = (before) => before === null ? { json: firstWeek } : { json: weekBefore }
const scrollToEnd = (page: Page) => page.evaluate(() => window.scrollTo({ top: document.scrollingElement!.scrollHeight }))

test.describe('conversations by week', () => {
  // Short enough that the end of the first week starts out of reach.
  test.use({ viewport: { width: 1280, height: 700 } })

  test('loads the week before as the list nears its end and keeps one row per conversation', async ({ page }) => {
    const mocks = await mockServer(page, opened, weeks)
    await page.goto('/')
    await expectLoaded(page, 9)
    await expect(page.getByRole('button', { name: 'Load the week before' })).toBeVisible()
    await expect(page.locator('.page-facts')).toHaveText(/^9 conversations loaded so far/)
    expect(mocks.views).toEqual([FIRST_REQUEST])

    await scrollToEnd(page)
    await expectLoaded(page, 11)
    expect(mocks.views).toEqual([FIRST_REQUEST, OLDER_REQUEST])
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Needs you 2', 'Working 2', 'Active 2', 'Archived 5'])
    await expect(page.getByRole('region', { name: /^Archived/ }).locator('details')).not.toHaveAttribute('open')
    await expandArchived(page)
    await expect(page.locator('li.conversation')).toHaveCount(11)
    await expect(page.getByRole('region', { name: /^Archived/ }).locator('h3')).toHaveText(['Nightly dependency audit', 'Summarize failing CI jobs', 'Draft the release notes for v0.92', 'Port the docs search to Pagefind', 'Untitled'])
    await expect(row(page, 'Speed up the sqlite reader')).toHaveCount(0)
    await expect(page.getByRole('region', { name: /^Needs you/ }).getByRole('heading', { level: 3 })).toHaveText(['Plan the sync --scope user dry run', 'Speed up the sqlite reader, measured'])
    await expect(chips(page)).toHaveText(['Claude Code', 'Codex', 'Cursor'])
    await expect(page.locator('.page-facts')).toHaveText(/^11 conversations loaded(?! so far)/)
    await expect(page.getByText("That's every conversation.")).toBeVisible()
    await expect(page.getByRole('button', { name: 'Load the week before' })).toHaveCount(0)

    await scrollToEnd(page)
    expect(mocks.views).toHaveLength(2)
    await saveScreenshot(page, 'conversations-second-page.png')
  })

  test('moves a conversation under its parent once the week that holds the parent loads', async ({ page }) => {
    const parentId = '1f0c9b8a-7d6e-4f5a-8b3c-2d1e0f9a8b7c'
    const childRow = {
      tool: 'codex', app: 'cli', id: '0199d2e3-f4a5-7b6c-8d9e-0f1a2b3c4d5e', parent: { tool: 'claude', id: parentId }, title: 'Write the changelog line',
      updatedAt: '2026-11-07T15:00:00Z', live: true, activity: 'working', open: { kind: 'focus', label: 'Open in Terminal' },
    }
    const parentRow = {
      tool: 'claude', app: 'cli', id: parentId, title: 'Ship the parser change',
      updatedAt: '2026-10-28T09:00:00Z', live: true, open: { kind: 'focus', label: 'Open in Terminal' },
    }
    const first = { ...structuredClone(conversations), next: NEXT, conversations: [childRow] }
    const before = { ...weekBefore, conversations: [parentRow] }
    let release!: () => void
    const released = new Promise<void>((resolve) => { release = resolve })
    await mockServer(page, opened, async (asked) => {
      if (asked === null) return { json: first }
      await released
      return { json: before }
    })
    await page.goto('/')
    const open = page.getByRole('region', { name: /^Active/ })
    await expect(open.getByRole('heading', { level: 3 })).toHaveText(['Write the changelog line'])
    await expect(page.locator('li.conversation.is-nested')).toHaveCount(0)

    // The short list puts its end in view, so the week before is already on its way.
    release()
    await expect(open.getByRole('heading', { level: 3 })).toHaveText(['Ship the parser change', 'Write the changelog line'])
    await expect(row(page, 'Write the changelog line')).toHaveClass(/is-nested/)
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Active 2'])
  })

  test('loads the week before from the button by keyboard, one request at a time, under a tool filter', async ({ page }) => {
    let release!: () => void
    const released = new Promise<void>((resolve) => { release = resolve })
    const mocks = await mockServer(page, opened, async (before) => {
      if (before === null) return { json: firstWeek }
      await released
      return { json: weekBefore }
    })
    // Without IntersectionObserver the button is the only way to load more.
    await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
    await page.goto('/')
    await chip(page, 'Cursor').click()
    await expect(page.locator('.section-search-status')).toHaveText('2 of 9 loaded conversations match.')
    await scrollToEnd(page)
    expect(mocks.views).toEqual([FIRST_REQUEST])

    // The label changes while it loads, so find the button by its place.
    const more = page.locator('.conversations-more').getByRole('button')
    await expect(more).toHaveText('Load the week before')
    await more.focus()
    await page.keyboard.press('Enter')
    await expect(more).toHaveText('Loading the week before…')
    await expect(more).toHaveAttribute('aria-busy', 'true')
    await expect(more).toBeDisabled()
    await page.keyboard.press('Enter')
    release()
    await expect(page.locator('.section-search-status')).toHaveText('2 of 11 loaded conversations match.')
    await expect(page.getByText("That's every conversation.")).toBeFocused()
    expect(mocks.views).toEqual([FIRST_REQUEST, OLDER_REQUEST])
  })

  test('searches every conversation, including weeks not loaded yet', async ({ page }) => {
    await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
    // The server holds an older week; the first page leaves it out until a search asks.
    const everything = { ...firstWeek, conversations: [...firstWeek.conversations, ...weekBefore.conversations], next: undefined }
    const mocks = await mockServer(page, opened, (_before, params) => ({ json: params.get('q') ? everything : firstWeek }))
    await page.goto('/')
    await expandArchived(page)
    await expect(page.locator('li.conversation')).toHaveCount(9)
    await expect(row(page, 'Port the docs search to Pagefind')).toHaveCount(0)

    await page.getByRole('searchbox', { name: 'Search conversations' }).fill('pagefind')
    await expandArchived(page)
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Port the docs search to Pagefind'])
    await expect(page.locator('.section-search-status')).toHaveText('1 conversation matches.')
    expect(mocks.views).toEqual([FIRST_REQUEST, '?editor=cursor&q=pagefind'])
  })

  test('shows a week that failed to load inline and retries the same week', async ({ page }) => {
    let attempts = 0
    const mocks = await mockServer(page, opened, (before) => {
      if (before === null) return { json: firstWeek }
      attempts += 1
      return attempts === 1 ? { status: 500, json: { error: 'scan failed' } } : { json: weekBefore }
    })
    await page.goto('/')
    await expandArchived(page)
    await expect(page.locator('li.conversation')).toHaveCount(9)
    await scrollToEnd(page)
    const failure = page.getByRole('alert').filter({ hasText: 'Could not load the week before.' })
    await expect(failure.getByText('Could not load the week before.')).toBeVisible()
    await failure.getByText('Details', { exact: true }).click()
    await expect(failure.locator('pre')).toHaveText(/answered 500: scan failed/)
    await expect(page.locator('li.conversation')).toHaveCount(9)
    await scrollToEnd(page)
    expect(mocks.views).toEqual([FIRST_REQUEST, OLDER_REQUEST])

    await page.getByRole('button', { name: 'Try again' }).click()
    await expect(page.locator('li.conversation')).toHaveCount(11)
    await expect(failure).toHaveCount(0)
    expect(mocks.views).toEqual([FIRST_REQUEST, OLDER_REQUEST, OLDER_REQUEST])
  })

  test('holds the page layout with placeholders on the first load, so the search row stays put', async ({ page }) => {
    let release!: () => void
    const released = new Promise<void>((resolve) => { release = resolve })
    await mockServer(page, opened, async () => {
      await released
      return { json: conversations }
    })
    await page.goto('/')
    const loading = page.getByRole('region', { name: 'Loading conversations' })
    await expect(loading).toHaveAttribute('aria-busy', 'true')
    await expect(page.locator('.page-verdict .skeleton')).toBeVisible()
    await expect(page.locator('.conversation-tools .skeleton-line')).toHaveCount(3)
    const search = page.getByRole('search', { name: 'Search conversations' })
    await expect(search.getByRole('searchbox', { name: 'Search conversations' })).toBeEditable()
    const before = await search.boundingBox()

    release()
    await expectLoaded(page, 9)
    await expect(loading).toHaveCount(0)
    expect(await search.boundingBox()).toEqual(before)
  })

  test('keeps the heading, chips and search row in place while the overview and the list load', async ({ page }) => {
    let releaseList!: () => void
    const list = new Promise<void>((resolve) => { releaseList = resolve })
    await mockServer(page, opened, async () => {
      await list
      return { json: conversations }
    })
    let releaseOverview!: () => void
    const held = new Promise<void>((resolve) => { releaseOverview = resolve })
    await page.route('**/api/views/overview', async (route) => {
      await held
      return route.fulfill({ json: overview })
    })
    await page.goto('/')
    const heading = page.getByRole('heading', { level: 1, name: 'Conversations', exact: true })
    // The tool filter's width follows its labels, so only where it starts and its height must hold.
    const parts = [heading, page.locator('.conversation-tools'), page.getByRole('search', { name: 'Search conversations' })]
    const boxes = async () => (await Promise.all(parts.map((part) => part.boundingBox()))).map((box, index) => box && index === 1 ? { ...box, width: 0 } : box)
    await expect(page.locator('.page-header.has-verdict')).toBeVisible()
    await expect(page.getByRole('region', { name: 'Loading conversations' })).toBeVisible()
    const loading = await boxes()
    expect(loading.every((box) => box !== null)).toBe(true)

    releaseOverview()
    await expect(page.locator('.rail .skeleton')).toHaveCount(0)
    expect(await boxes()).toEqual(loading)

    releaseList()
    await expectLoaded(page, 9)
    expect(await boxes()).toEqual(loading)
  })

  test('keeps focus on the heading and in the search box when the first load lands', async ({ page }) => {
    let release!: () => void
    const hold = () => new Promise<void>((resolve) => { release = resolve })
    let gate = hold()
    await mockServer(page, opened, async () => {
      await gate
      return { json: conversations }
    })
    await page.goto('/?view=context')
    await page.getByRole('navigation', { name: 'Configuration sections' }).getByRole('link', { name: /^Conversations/ }).click()
    const heading = page.getByRole('heading', { level: 1, name: 'Conversations', exact: true })
    await expect(heading).toBeFocused()
    await expect(page.getByRole('region', { name: 'Loading conversations' })).toBeVisible()
    release()
    await expectLoaded(page, 9)
    await expect(heading).toBeFocused()

    // A full reload empties the kept list, so the placeholders show again.
    gate = hold()
    await page.reload()
    const search = page.getByRole('searchbox', { name: 'Search conversations' })
    await expect(page.getByRole('region', { name: 'Loading conversations' })).toBeVisible()
    await search.fill('sync')
    release()
    await expect(page.locator('.section-search-status')).toHaveText(/^\d+ conversations? match(es)?\.$/)
    await expect(search).toBeFocused()
    await page.keyboard.type(' --')
    await expect(search).toHaveValue('sync --')
  })

  test('shows the kept list at once on a return, then the fresh copy when it differs', async ({ page }) => {
    let released = Promise.resolve()
    let answer = conversations
    const mocks = await mockServer(page, opened, async () => {
      await released
      return { json: answer }
    })
    await page.goto('/')
    await expectLoaded(page, 9)
    const nav = page.getByRole('navigation', { name: 'Configuration sections' })
    await nav.getByRole('link', { name: /^Context/ }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Context', exact: true })).toBeFocused()

    let release!: () => void
    released = new Promise<void>((resolve) => { release = resolve })
    answer = structuredClone(conversations)
    answer.conversations[0].title = 'Renamed while away'
    await nav.getByRole('link', { name: /^Conversations/ }).click()
    await expectLoaded(page, 9)
    await expect(row(page, 'Add a Conversations page to the local UI')).toBeVisible()
    await expect(page.getByRole('region', { name: 'Loading conversations' })).toHaveCount(0)
    await expect.poll(() => mocks.views.length).toBe(2)

    release()
    await expect(row(page, 'Renamed while away')).toBeVisible()
    await expectLoaded(page, 9)
  })

  test('refreshes conversations once when the tab becomes visible and gains focus', async ({ page }) => {
    const data = structuredClone(conversations)
    let release: (() => void) | undefined
    const mocks = await mockServer(page, opened, async () => {
      if (data.conversations[0].title === 'New while away') await new Promise<void>((done) => { release = done })
      return { json: data }
    })
    await page.goto('/')
    await expect(row(page, data.conversations[0].title)).toBeVisible()
    const before = mocks.views.length
    data.conversations[0].title = 'New while away'
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await expect.poll(() => release !== undefined).toBe(true)
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    release!()
    await expect(row(page, 'New while away')).toBeVisible()
    expect(mocks.views).toHaveLength(before + 1)
  })

  test('updates working durations locally and restores the age when a turn ends', async ({ page }) => {
    await page.clock.install({ time: NOW })
    await page.clock.pauseAt(new Date(NOW.getTime() + 1000))
    const data = structuredClone(conversations)
    const [chat, parent] = data.conversations
    chat.workingSince = new Date(NOW.getTime() - 45_000).toISOString()
    chat.updatedAt = NOW.toISOString()
    const worker = parent.helpers[0]
    worker.workingSince = new Date(NOW.getTime() - 35_000).toISOString()
    worker.updatedAt = NOW.toISOString()
    let tag = '"working"'
    const validators: (string | undefined)[] = []
    const mocks = await mockServer(page, opened, (_before, _params, previous) => {
      validators.push(previous)
      return previous === tag ? { status: 304, headers: { ETag: tag } } : { json: data, headers: { ETag: tag } }
    }, false)

    await page.goto('/')
    const time = row(page, chat.title).locator('.conversation-meta time')
    const helperTime = page.getByRole('button', { name: new RegExp(`^${worker.title}`) }).locator('.conversation-helper-meta')
    await expect(time).toHaveText('working <1m')
    await expect(time).toHaveAttribute('datetime', chat.workingSince)
    await expect(helperTime).toContainText('working <1m')
    const before = mocks.views.length

    await page.clock.runFor(15_000)
    await expect(time).toHaveText('working 1m')
    await expect(helperTime).toContainText('working <1m')
    await page.clock.runFor(10_000)
    await expect(helperTime).toContainText('working 1m')
    expect(mocks.views).toHaveLength(before)

    await page.clock.runFor(10_000)
    await expect.poll(() => validators).toEqual([undefined, '"working"'])
    await expect(page.getByRole('button', { name: 'Refresh' })).not.toHaveAttribute('aria-busy', 'true')
    await expect(time).toHaveText('working 1m')

    tag = '"waiting"'
    chat.activity = 'waiting'
    chat.state = 'blocked'
    parent.helpers = []
    await page.clock.runFor(30_000)
    await expect(time).toHaveText('1 min ago')
    await expect(time).toHaveAttribute('datetime', chat.updatedAt)
    await expect(helperTime).toHaveCount(0)
    expect(validators).toEqual([undefined, '"working"', '"working"'])

    tag = '"closed"'
    chat.activity = undefined
    chat.live = false
    parent.live = false
    await page.clock.runFor(30_000)
    await expect(row(page, chat.title)).not.toHaveClass(/is-live/)
    await page.clock.runFor(60_000)
    expect(mocks.views).toHaveLength(before + 3)
  })

  test('shows the tokens each session used today, the total and the Codex plan share, and none in a search', async ({ page }) => {
    // The server sends no token figures for a search, as it sends no CPU figures.
    const searched = structuredClone(conversations)
    delete searched.tokensTodayTotal
    delete searched.tokensSince
    delete searched.planLimit
    for (const chat of searched.conversations) delete chat.tokensToday
    await mockServer(page, opened, (_before, params) => ({ json: params.get('q') ? searched : conversations }))
    await page.goto('/')
    const working = row(page, 'Add a Conversations page to the local UI')
    await expect(working.locator('.conversation-tokens')).toHaveText('12.4M tokens. Tokens since midnight: 5,000 new input, 11,200,000 read from cache, 1,100,000 written to cache, 95,000 output.')
    await expect(working.locator('.conversation-tokens .sr-only')).toHaveText('. Tokens since midnight: 5,000 new input, 11,200,000 read from cache, 1,100,000 written to cache, 95,000 output.')
    await expect(working.locator('.conversation-tokens')).toHaveAttribute('title', 'Tokens since midnight: 5,000 new input, 11,200,000 read from cache, 1,100,000 written to cache, 95,000 output.')
    await expect(row(page, 'Speed up the sqlite reader').locator('.conversation-tokens')).toHaveText('1.9M tokens. Tokens since midnight: 210,000 new input, 1,640,000 read from cache, 0 written to cache, 48,000 output.')
    await expandArchived(page)
    await expect(page.locator('.conversation-tokens')).toHaveCount(2)
    const total = page.locator('.conversation-tokens-total')
    await expect(total).toHaveText('15.5M tokens today. All Claude Code and Codex sessions since midnight: 220,000 new input, 13,900,000 read from cache, 1,180,000 written to cache, 160,000 output. Other tools record no tokens.')
    await expect(total).toHaveAttribute('title', 'All Claude Code and Codex sessions since midnight: 220,000 new input, 13,900,000 read from cache, 1,180,000 written to cache, 160,000 output. Other tools record no tokens.')
    const planLimit = page.locator('.conversation-plan-limit')
    await expect(planLimit).toHaveText('Codex plan 43% used. Codex last recorded 42.5% of its 5-hour limit used. It resets in 2 h 28 min. Codex does not record the account, so with two logins this is the one that ran last.')

    await page.getByRole('searchbox', { name: 'Search conversations' }).fill('sqlite')
    await expect(page.getByRole('heading', { level: 3 })).toHaveText(['Speed up the sqlite reader'])
    await expect(page.locator('.conversation-tokens')).toHaveCount(0)
    await expect(total).toHaveCount(0)
    await expect(planLimit).toHaveCount(0)
  })

  test('samples CPU every five seconds when offered and restores the ordinary refresh', async ({ page }) => {
    await page.clock.install({ time: NOW })
    await page.clock.pauseAt(new Date(NOW.getTime() + 1000))
    const data = { ...structuredClone(conversations), cpuRefreshSeconds: 5, cpuCores: 10, cpuTotalPercent: 0 }
    const [chat] = data.conversations
    chat.workingSince = NOW.toISOString()
    const mocks = await mockServer(page, opened, () => ({ json: data }), false)
    await page.goto('/')
    const working = row(page, chat.title)
    const cpu = working.locator('.conversation-cpu')
    const total = page.locator('.conversation-cpu-total')
    await expect(working).toBeVisible()
    await expect(cpu).toHaveCount(0)
    await expect(total).toHaveCount(0)
    const initial = mocks.views.length

    chat.cpuPercent = 180
    chat.cpuAgentPercent = 12
    data.cpuTotalPercent = 620
    await page.clock.runFor(4999)
    expect(mocks.views).toHaveLength(initial)
    await page.clock.runFor(1)
    await expect(cpu).toHaveText('CPU 18%')
    await expect(cpu).toHaveAttribute('title', '1.8 of 10 cores. Agent 0.1, commands it started 1.7.')
    await expect(total).toHaveText('agents CPU 62%')
    await expect(total).toHaveAttribute('title', 'All working sessions use 6.2 of 10 cores. Other programs are not counted.')
    expect(mocks.views).toHaveLength(initial + 1)

    chat.cpuPercent = 280
    data.cpuTotalPercent = 720
    await page.clock.runFor(5000)
    await expect(total).toHaveText('agents CPU 72%')
    await expect(cpu).toHaveText('CPU 28%')

    const search = page.getByRole('searchbox', { name: 'Search conversations' })
    await search.fill('Add a Conversations')
    await expect(total).toHaveCount(0)
    await page.clock.runFor(300)
    await expect(page.locator('.section-search-status')).toHaveText('1 conversation matches.')
    await search.fill('')
    await page.clock.runFor(300)
    await expect(page.locator('.section-search-status')).toBeEmpty()
    await expect(total).toHaveText('agents CPU 72%')

    data.cpuRefreshSeconds = 0
    delete chat.cpuPercent
    delete chat.cpuAgentPercent
    data.cpuTotalPercent = 0
    await page.clock.runFor(5000)
    await expect(cpu).toHaveCount(0)
    await expect(total).toHaveCount(0)
    const ordinary = mocks.views.length
    await page.clock.runFor(5000)
    expect(mocks.views).toHaveLength(ordinary)
    await page.clock.runFor(25_000)
    await expect.poll(() => mocks.views.length).toBe(ordinary + 1)
  })

  test('retries CPU when the current page has no working row', async ({ page }) => {
    await page.clock.install({ time: NOW })
    await page.clock.pauseAt(new Date(NOW.getTime() + 1000))
    const data = { ...structuredClone(conversations), conversations: [], cpuRefreshSeconds: 30, cpuCores: 10, cpuTotalPercent: 0 }
    let completeRetry: (() => void) | undefined
    const mocks = await mockServer(page, opened, async () => {
      if (completeRetry === undefined) {
        completeRetry = () => {}
      } else if (data.cpuRefreshSeconds === 30) {
        await new Promise<void>((resolve) => { completeRetry = resolve })
      }
      return { json: data }
    }, false)
    await page.goto('/')
    await expect(page.getByRole('heading', { name: 'Conversations', exact: true })).toBeVisible()
    const initial = mocks.views.length
    await page.clock.runFor(30_000)
    await expect.poll(() => mocks.views.length).toBe(initial + 1)
    await page.clock.runFor(5000)
    completeRetry?.()
    await expect(page.getByRole('button', { name: 'Refresh', exact: true })).toBeEnabled()
    data.cpuRefreshSeconds = 5
    data.cpuTotalPercent = 620
    await page.clock.runFor(29_999)
    expect(mocks.views).toHaveLength(initial + 1)
    await page.clock.runFor(1)
    await expect(page.locator('.conversation-cpu-total')).toHaveText('agents CPU 62%')
  })

  test('discovers a new turn on a visible idle row and keeps loaded history', async ({ page }) => {
    await page.clock.install({ time: NOW })
    await page.clock.pauseAt(new Date(NOW.getTime() + 1000))
    await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
    const data = structuredClone(firstWeek)
    const [chat] = data.conversations
    chat.activity = 'idle'
    chat.state = 'active'
    const previousWeek = { ...weekBefore, conversations: [{ ...chat }, ...weekBefore.conversations] }
    await mockServer(page, opened, (before) => ({ json: before ? previousWeek : data }), false)

    await page.goto('/')
    const time = row(page, chat.title).locator('.conversation-meta time')
    await expect(time).toHaveText('6 min ago')
    await page.getByRole('button', { name: 'Load the week before' }).press('Enter')
    const older = row(page, 'Port the docs search to Pagefind')
    await expandArchived(page)
    await expect(older).toHaveCount(1)

    chat.activity = 'working'
    chat.state = 'working'
    chat.workingSince = NOW.toISOString()
    data.next = '2026-10-31T15:30:30Z'
    data.conversations.push({ ...chat, id: 'new-session', title: 'New session' })
    await page.clock.runFor(30_000)
    await expect(time).toHaveText('working <1m')
    await expect(older).toHaveCount(1)
    await expect(row(page, 'New session')).toHaveCount(0)

    await page.getByRole('button', { name: 'Refresh' }).press('Enter')
    await expect(row(page, 'New session')).toBeVisible()
  })

  test('refreshes conversations with the Refresh button', async ({ page }) => {
    const data = structuredClone(conversations)
    await mockServer(page, opened, () => ({ json: data }))
    await page.goto('/')
    await expect(row(page, data.conversations[0].title)).toBeVisible()
    data.conversations[0].title = 'Changed by another tool'
    const refresh = page.getByRole('button', { name: 'Refresh', exact: true })
    await refresh.click()
    await expect(row(page, 'Changed by another tool')).toBeVisible()
    await expect(refresh).toBeFocused()
  })

  test('keeps a focused rename draft across a conversation refresh', async ({ page }) => {
    const data = structuredClone(conversations)
    await mockServer(page, opened, () => ({ json: data }))
    await page.goto('/')
    const chat = row(page, data.conversations[0].title)
    await chat.getByRole('button', { name: /^More actions/ }).click()
    await chat.getByRole('menuitem', { name: 'Rename…' }).click()
    const field = chat.getByRole('textbox')
    await field.fill('Draft name')
    data.conversations[1].title = 'New while renaming'
    data.conversations[0].state = 'active'
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await expect(row(page, 'New while renaming')).toBeVisible()
    await expect(field).toBeFocused()
    await expect(field).toHaveValue('Draft name')
  })

  for (const withCatalog of [false, true]) test(`keeps an older week rename draft until the changed first page can replace the list (OpenCode ${withCatalog ? 'on' : 'off'})`, async ({ page }) => {
    await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
    const first = { ...structuredClone(firstWeek), ...(withCatalog ? { openCodeCatalog: { sessions: [{ sessionId: 'native', cwd: '/project' }] } } : {}) }
    await mockServer(page, opened, (before) => ({ json: before ? weekBefore : first }))
    await page.goto('/')
    const loadOlder = page.getByRole('button', { name: 'Load the week before' })
    await loadOlder.click()
    await expandArchived(page)
    const chat = row(page, 'Port the docs search to Pagefind')
    await chat.getByRole('button', { name: /^More actions/ }).click()
    await chat.getByRole('menuitem', { name: 'Rename…' }).click()
    const field = chat.getByRole('textbox')
    await field.fill('Older week draft')
    first.conversations[0].title = 'Changed in the first week'
    const response = page.waitForResponse((response) => new URL(response.url()).pathname === '/api/views/conversations')
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await (await response).finished()
    await expect(page.getByRole('button', { name: 'Refresh' })).not.toHaveAttribute('aria-busy', 'true')
    await expect(field).toBeFocused()
    await expect(field).toHaveValue('Older week draft')

    await field.press('Escape')
    await expect(row(page, 'Changed in the first week')).toBeVisible()
    await expect(chat).toHaveCount(0)
    await loadOlder.click()
    await expect(chat).toBeVisible()
    await expect(chat.getByRole('textbox')).toHaveCount(0)
  })

  test('keeps the child rename draft when a refresh drops its pinned parent', async ({ page }) => {
    const data = structuredClone(conversations)
    const [parent, other, child] = data.conversations
    parent.pinnedAt = parent.updatedAt
    await mockServer(page, opened, () => ({ json: data }))
    await page.goto('/')
    const chat = row(page, child.title)
    await expect(page.getByRole('region', { name: /^Pinned/ }).getByRole('heading', { name: child.title })).toBeVisible()
    await chat.getByRole('button', { name: /^More actions/ }).click()
    await chat.getByRole('menuitem', { name: 'Rename…' }).click()
    const field = chat.getByRole('textbox')
    await field.fill('Child draft')
    data.conversations.shift()
    other.title = 'Updated after the parent disappeared'
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await expect(row(page, other.title)).toBeVisible()
    await expect(row(page, parent.title)).toHaveCount(0)
    await expect(field).toBeFocused()
    await expect(field).toHaveValue('Child draft')
    await page.keyboard.type(' kept')
    await expect(field).toHaveValue('Child draft kept')

    data.conversations.splice(data.conversations.indexOf(child), 1)
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await expect(chat).toHaveCount(0)
  })

  test('a delayed rename leaves the next conversation draft focused', async ({ page }) => {
    const data = structuredClone(conversations)
    const [first, second] = data.conversations
    await mockServer(page, opened, () => ({ json: data }))
    let release!: () => void
    const saved = new Promise<void>((done) => { release = done })
    await page.route('**/api/conversations/rename', async (route) => {
      await saved
      first.title = route.request().postDataJSON().title
      return route.fulfill({ status: 204 })
    })
    await page.goto('/')
    const rename = async (title: string) => {
      const chat = row(page, title)
      await chat.getByRole('button', { name: /^More actions/ }).click()
      await chat.getByRole('menuitem', { name: 'Rename…' }).click()
      return chat.getByRole('textbox')
    }
    const a = await rename(first.title)
    await a.fill('Saved name')
    await a.press('Enter')
    await expect(a).toHaveAttribute('readonly')
    const b = await rename(second.title)
    await b.fill('Still editing')
    release()
    await expect(row(page, 'Saved name')).toBeVisible()
    await expect(b).toBeFocused()
    await expect(b).toHaveValue('Still editing')
  })

  test('updates the cloud sign-in note when the same local rows are refreshed', async ({ page }) => {
    const expired = 'Claude Code cloud sessions are not listed: the Claude sign-in has expired or was refused. Run `claude` once to renew it.'
    const unavailable = 'Claude Code cloud sessions are not listed: the cloud service did not answer.'
    let answer = { ...conversations, cloudNote: expired }
    await mockServer(page, opened, () => ({ json: answer }))
    await page.goto('/')

    await expect(page.getByText(expired, { exact: true })).toHaveCount(1)
    await expectLoaded(page, 9)
    await expect(page.getByText("That's every conversation.")).toHaveCount(0)

    const nav = page.getByRole('navigation', { name: 'Configuration sections' })
    const returnToConversations = async () => {
      await nav.getByRole('link', { name: /^Context/ }).click()
      await nav.getByRole('link', { name: /^Conversations/ }).click()
    }

    answer = { ...conversations, cloudNote: unavailable }
    await returnToConversations()
    await expect(page.getByText(unavailable, { exact: true })).toBeVisible()
    await expect(page.getByText(expired, { exact: true })).toHaveCount(0)

    const search = page.getByRole('searchbox', { name: 'Search conversations' })
    await search.fill('unmatched-cloud-search')
    await expect(page.getByText('No conversation matches.')).toBeVisible()
    await expect(page.getByText(unavailable, { exact: true })).toBeVisible()
    await search.clear()
    await expectLoaded(page, 9)

    answer = conversations
    await returnToConversations()
    await expect(page.getByText("That's every conversation.")).toBeVisible()
    await expect(page.getByText(unavailable, { exact: true })).toHaveCount(0)
  })

  test('keeps the cloud note while paging and focuses it at the end of the list', async ({ page }) => {
    const cloudNote = 'Codex cloud threads are not listed: the cloud service did not answer.'
    await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
    await mockServer(page, opened, (before) => ({ json: before ? weekBefore : { ...firstWeek, cloudNote } }))
    await page.goto('/')

    const note = page.getByText(cloudNote, { exact: true })
    await expect(note).toBeVisible()
    await page.getByRole('button', { name: 'Load the week before' }).click()
    await expectLoaded(page, 11)
    await expect(note).toBeFocused()
    await expect(note).toHaveCount(1)
    await expect(page.getByText("That's every conversation.")).toHaveCount(0)
  })

  test('shows a cloud problem from an older page and clears it after a refresh', async ({ page }) => {
    const cloudNote = 'Codex cloud threads are not listed: the cloud service did not answer.'
    const title = 'Add a Conversations page to the local UI'
    const shell = { pid: 37, procStart: 'shell-start', since: '2026-11-07T14:45:00Z', command: 'npm run dev', processCount: 2 }
    const first = {
      ...firstWeek,
      conversations: firstWeek.conversations.map((chat: Row) => chat.title === title
        ? { ...chat, state: 'blocked', activity: 'working', waiting: { for: 'shell' }, stuckShells: [shell] }
        : chat),
    }
    let stopped = false
    await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
    await mockServer(page, opened, (before) => ({ json: before ? { ...weekBefore, cloudNote: stopped ? undefined : cloudNote } : first }))
    await page.route('**/api/conversations/stop-shell', (route) => {
      stopped = true
      return route.fulfill({ status: 409, json: { error: 'The shell changed before it could be stopped.' } })
    })
    await page.goto('/')
    const older = page.getByRole('button', { name: 'Load the week before' })
    await expect(older).toBeVisible()
    await expect(page.getByText(cloudNote, { exact: true })).toHaveCount(0)

    await older.click()
    await expectLoaded(page, 11)
    await expect(page.getByText(cloudNote, { exact: true })).toBeVisible()
    await expect(page.getByText("That's every conversation.")).toHaveCount(0)

    const working = row(page, title)
    await showMore(working)
    await working.getByRole('menuitem', { name: 'Stop shell…', exact: true }).click()
    const confirm = page.getByRole('dialog', { name: 'Stop this shell?' })
    await confirm.getByRole('button', { name: 'Stop shell', exact: true }).click()
    await expect(working.getByText('The shell changed before it could be stopped.')).toBeVisible()
    await expect(page.getByText(cloudNote, { exact: true })).toHaveCount(0)

    await older.click()
    await expect(page.getByText("That's every conversation.")).toBeVisible()
  })
})

test.describe('conversations on a touch screen', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } })

  test('puts Copy resume command behind the row menu', async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await mockServer(page)
    await page.goto('/')
    const sqlite = row(page, 'Speed up the sqlite reader')
    await expect(resumeAction(sqlite)).toBeHidden()
    await sqlite.getByRole('button', { name: 'More actions for Speed up the sqlite reader' }).click()
    await resumeAction(sqlite).click()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(/resume/)
    const live = row(page, 'Add a Conversations page to the local UI').getByRole('button', { name: /^Open in Terminal/ })
    expect((await live.boundingBox())!.width).toBeGreaterThan(200)
    expect(await page.evaluate(() => document.scrollingElement!.scrollWidth <= window.innerWidth)).toBe(true)
  })
})


test('Archived draws its rows when it first opens and keeps them, with their messages, after it closes', async ({ page }) => {
  await mockServer(page)
  await page.goto('/')
  const archived = page.getByRole('region', { name: /^Archived 3/ })
  const drawn = archived.locator('li.conversation')
  await expect(archived).toBeVisible()
  await expect(drawn).toHaveCount(0)
  await archived.locator('summary').click()
  await expect(drawn).toHaveCount(3)

  const chat = row(page, 'Nightly dependency audit')
  await showMore(chat)
  await chat.getByRole('menuitem', { name: 'Copy session ID', exact: true }).click()
  const message = chat.getByText(/copied|Copy failed/)
  await expect(message).toBeVisible()
  await archived.locator('summary').click()
  await expect(message).toBeHidden()
  await expect(drawn).toHaveCount(3)
  await archived.locator('summary').click()
  await expect(message).toBeVisible()
})

test('Archived draws its rows when something other than a click opens it', async ({ page }) => {
  await mockServer(page)
  await page.goto('/')
  const archived = page.getByRole('region', { name: /^Archived 3/ })
  await archived.locator('details').evaluate((details: HTMLDetailsElement) => { details.open = true })
  await expect(archived.locator('li.conversation')).toHaveCount(3)
})

test('attention groups keep keyboard disclosure choices when search and filters hide groups', async ({ page }) => {
  await mockServer(page)
  await page.goto('/')
  await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Needs you 2', 'Working 2', 'Active 2', 'Archived 3'])
  const archived = page.getByRole('region', { name: /^Archived/ }).locator('details')
  const working = page.getByRole('region', { name: /^Working/ }).locator('details')
  await expect(archived).not.toHaveAttribute('open')
  await archived.locator('summary').focus()
  await page.keyboard.press('Enter')
  await expect(archived).toHaveAttribute('open')
  await page.keyboard.press('Space')
  await expect(archived).not.toHaveAttribute('open')
  await working.locator('summary').focus()
  await page.keyboard.press('Enter')
  await expect(working).not.toHaveAttribute('open')
  const search = page.getByRole('searchbox', { name: 'Search conversations' })
  await search.fill('sqlite')
  await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Needs you 1'])
  await expect(page.locator('.page-verdict')).toHaveText('7 chats need you.')
  await search.clear()
  await expect(working).not.toHaveAttribute('open')
  await expect(archived).not.toHaveAttribute('open')
  await chip(page, 'Codex').click()
  await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Needs you 1', 'Archived 1'])
  await chip(page, 'Codex').click()
  await expect(working).not.toHaveAttribute('open')
  await expect(archived).not.toHaveAttribute('open')
  await archived.locator('summary').click()
  await search.fill('sqlite')
  await expect(page.getByRole('region', { name: /^Archived/ })).toHaveCount(0)
  await search.clear()
  await expect(archived).toHaveAttribute('open')
})

test('attention groups show reasons, urgency, place names and independent waiting children', async ({ page }) => {
  const base = conversations.conversations[0]
  const chat = (id: string, changes: object) => ({ ...base, id, title: id, live: false, updatedAt: NOW.toISOString(), ...changes })
  const rows = [
    chat('archived parent', { state: 'completed' }),
    chat('waiting child', { state: 'blocked', waiting: { for: 'answer' }, parent: { tool: 'claude', id: 'archived parent' } }),
    chat('unread chat', { state: 'unread' }),
    chat('permission chat', { state: 'blocked', waiting: { for: 'permission', tool: 'Bash', detail: 'npm test' }, updatedAt: '2026-11-06T15:30:00Z' }),
    chat('conflict chat', { state: 'completed', claimConflicts: [{ path: 'app.go', requester: { tool: 'claude', id: 'conflict chat' }, holder: { tool: 'claude', id: 'archived parent' } }] }),
    chat('Claude chat', { state: 'active', app: 'chat' }),
    chat('Claude cowork', { state: 'active', app: 'cowork' }),
    chat('cloud chat', { state: 'active', tool: 'codex', app: 'cloud' }),
    chat('shared chat', { state: 'active', cloud: { id: 'remote-shared' } }),
    chat('legacy live', { state: undefined, live: true }),
    chat('legacy closed', { state: undefined }),
  ]
  await mockServer(page, opened, () => ({ json: { ...conversations, conversations: rows } }))
  await page.goto('/')
  const needs = page.getByRole('region', { name: /^Needs you/ })
  await expect(needs.getByRole('heading', { level: 3 })).toHaveText(['permission chat', 'waiting child', 'conflict chat', 'unread chat'])
  await expect(row(page, 'permission chat').locator('.conversation-reason')).toHaveText('Approve npm test')
  await expect(row(page, 'conflict chat').locator('.conversation-reason')).toHaveText('app.go is claimed by archived parent')
  await expect(row(page, 'waiting child')).not.toHaveClass(/is-nested/)
  await expect(row(page, 'Claude chat').locator('.conversation-tool')).toHaveText('Claude, Chat')
  await expect(row(page, 'Claude cowork').locator('.conversation-tool')).toHaveText('Claude, Cowork')
  for (const [title, place] of [['Claude chat', 'Chat'], ['Claude cowork', 'Cowork'], ['cloud chat', 'Cloud'], ['shared chat', 'Shared']]) {
    await expect(row(page, title).locator('.conversation-place')).toHaveText(place)
  }
  await expect(page.getByRole('region', { name: /^Active/ }).getByRole('heading', { level: 3 })).toContainText(['legacy live'])
  await expandArchived(page)
  await expect(page.getByRole('region', { name: /^Archived/ }).locator('h3')).toHaveText(['archived parent', 'legacy closed'])
  await expect(page.locator('.conversation-state')).toHaveCount(0)
  await expect(page.locator('.conversation-live')).toHaveCount(1)
  await expect(row(page, 'legacy live').locator('.conversation-live')).toContainText('Working')
})

test('older server rows retain live activity and quiet-wait badges without repeating explicit states or reasons', async ({ page }) => {
  const base = conversations.conversations[0]
  const chat = (id: string, changes: object) => ({ ...base, id, title: id, state: undefined, live: true, ...changes })
  const rows = [
    chat('legacy working', { activity: 'working' }),
    chat('legacy waiting', { activity: 'waiting' }),
    chat('legacy quiet', { tool: 'codex', activity: 'waiting', quietSince: new Date(NOW.getTime() - 7 * 60_000).toISOString() }),
    chat('explicit working', { state: 'working', activity: 'working' }),
    chat('explicit active', { state: 'active', activity: 'waiting' }),
    chat('legacy conflict', { claimConflicts: [{ path: 'app.go', requester: { tool: 'claude', id: 'legacy conflict' }, holder: { tool: 'claude', id: 'legacy working' } }] }),
    chat('legacy closed', { live: false, activity: 'working' }),
  ]
  await mockServer(page, opened, () => ({ json: { ...conversations, conversations: rows } }))
  await page.goto('/')
  const active = page.getByRole('region', { name: /^Active/ })
  await expect(active.getByRole('heading', { level: 3 })).toHaveText(['legacy working', 'legacy waiting', 'legacy quiet', 'explicit active'])
  await expect(row(page, 'legacy working').locator('.conversation-live')).toHaveText('WorkingOpen now: the agent is working')
  await expect(row(page, 'legacy waiting').locator('.conversation-live')).toHaveText('Waiting for youOpen now: the agent is waiting for you')
  const quiet = row(page, 'legacy quiet').locator('.conversation-live')
  await expect(quiet).toHaveText('No activity for 7mOpen now: nothing written for 7 minutes, so it may be waiting for you')
  await expect(quiet).toHaveAttribute('title', 'Open now: nothing written for 7 minutes, so it may be waiting for you')
  await expect(quiet.locator('.sr-only')).toHaveText('Open now: nothing written for 7 minutes, so it may be waiting for you')
  await expandArchived(page)
  for (const title of ['explicit working', 'explicit active', 'legacy conflict', 'legacy closed']) {
    await expect(row(page, title).locator('.conversation-live')).toHaveCount(0)
  }
  await expect(row(page, 'legacy conflict').locator('.conversation-reason')).toHaveText('app.go is claimed by legacy working')
})

test('a long file conflict reason wraps on a phone without hiding its text', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  const path = `/src/${'conflictingfilename'.repeat(12)}.tsx`
  const chat = {
    ...conversations.conversations[0], id: 'long-conflict', title: 'Conflicting file', state: 'active',
    claimConflicts: [{ path, requester: { tool: 'claude', id: 'long-conflict' }, holder: { tool: 'codex', id: 'holder-session' } }],
  }
  await mockServer(page, opened, () => ({ json: { ...conversations, conversations: [chat] } }))
  await page.goto('/')
  const reason = row(page, 'Conflicting file').locator('.conversation-reason')
  await expect(reason).toHaveText(`${path} is claimed by Codex session holder-s`)
  await expect(reason).toBeVisible()
  expect(await reason.evaluate((node) => node.scrollWidth <= node.clientWidth)).toBe(true)
  expect(await page.evaluate(() => document.scrollingElement!.scrollWidth <= window.innerWidth)).toBe(true)
})


test('place filters overlap for shared chats, combine with tools, and persist in URL history', async ({ page }) => {
  const base = conversations.conversations[0]
  const chat = (id: string, changes: object) => ({ ...base, id, title: id, state: 'active', live: false, ...changes })
  const cloudNote = 'Claude Code cloud sessions are not listed: the sign-in expired.'
  await mockServer(page, opened, () => ({ json: { ...conversations, cloudNote, conversations: [
    chat('local terminal', { app: 'cli' }),
    chat('remote cloud', { tool: 'codex', app: 'cloud' }),
    chat('plain chat', { app: 'chat' }),
    chat('local cowork', { app: 'cowork' }),
    chat('shared terminal', { tool: 'codex', app: 'cli', cloud: { id: 'remote', link: 'https://example.com/shared' } }),
  ] } }))
  await page.goto('/')
  const places = page.getByRole('group', { name: 'Filter by place' })
  const local = places.getByRole('button', { name: 'Local', exact: true })
  const cloud = places.getByRole('button', { name: 'Cloud', exact: true })
  await expect(places.getByRole('button')).toHaveText(['All', 'Local', 'Cloud'])
  await expect(local).toHaveAttribute('title', 'Conversations on this machine')
  await expect(cloud).toHaveAttribute('title', "Conversations that run in a tool's cloud")
  await local.click()
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['local terminal', 'local cowork', 'shared terminal'])
  await cloud.click()
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['remote cloud', 'plain chat', 'shared terminal'])
  await expect(page).toHaveURL(/place=cloud/)
  await expect(page.getByText(cloudNote, { exact: true })).toBeVisible()
  await chip(page, 'Codex').click()
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['remote cloud', 'shared terminal'])
  await expect(page.locator('.section-search-status')).toHaveText('2 of 5 loaded conversations match.')
  await chip(page, 'Codex').click()
  await page.reload()
  await expect(cloud).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['remote cloud', 'plain chat', 'shared terminal'])
  await local.click()
  await page.goBack()
  await expect(cloud).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['remote cloud', 'plain chat', 'shared terminal'])
})

test('search has a full row and one clear control, with global totals until place or tool filters narrow loaded weeks', async ({ page }) => {
  await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
  const base = conversations.conversations[0]
  const chat = (id: string, changes: object) => ({ ...base, id, title: id, state: 'active', live: false, ...changes })
  const first = { ...conversations, matches: 2, next: NEXT, conversations: [chat('parser local', { app: 'cli' })] }
  const later = { ...conversations, matches: 2, conversations: [chat('parser remote', { tool: 'codex', app: 'cloud' })] }
  const mocks = await mockServer(page, opened, (before) => ({ json: before ? later : first }))
  await page.goto('/?q=parser')
  const search = page.getByRole('searchbox', { name: 'Search conversations' })
  const toolbar = page.getByRole('search', { name: 'Search conversations' })
  await expect(search).toHaveAttribute('placeholder', 'Search every conversation')
  await expect(toolbar.getByRole('button', { name: 'Clear search', exact: true })).toHaveCount(1)
  expect((await toolbar.getByRole('button', { name: 'Clear search', exact: true }).boundingBox())!.width).toBeGreaterThanOrEqual(44)
  const inputBox = (await search.boundingBox())!
  const toolbarBox = (await toolbar.boundingBox())!
  expect(inputBox.width).toBeCloseTo(toolbarBox.width, 0)
  const toolsBox = (await chips(page).first().boundingBox())!
  expect(toolsBox.y).toBeGreaterThanOrEqual(inputBox.y + inputBox.height)
  await expect(page.locator('.section-search-status')).toHaveText('2 conversations match.')
  await page.getByRole('group', { name: 'Filter by place' }).getByRole('button', { name: 'Cloud', exact: true }).click()
  await expect(page.locator('li.conversation')).toHaveCount(0)
  await expect(page.locator('.section-search-status')).toHaveText('0 of 1 loaded conversation match.')
  await expect(page.getByText('No matches in the loaded weeks. Load the week before to check older conversations.', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Load the week before' })).toBeVisible()
  expect(mocks.views).toEqual(['?editor=cursor&q=parser'])
  await page.getByRole('button', { name: 'Load the week before' }).click()
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['parser remote'])
  await expect(page.locator('.section-search-status')).toHaveText('1 of 2 loaded conversations matches.')
  await expect(page.getByText("That's every conversation.")).toBeVisible()
  await page.getByRole('group', { name: 'Filter by place' }).getByRole('button', { name: 'All', exact: true }).click()
  await expect(page.locator('.section-search-status')).toHaveText('2 conversations match.')
  await toolbar.getByRole('button', { name: 'Clear search', exact: true }).click()
  await expect(search).toHaveValue('')
  await expect(search).toBeFocused()
  await expect(toolbar.getByRole('button', { name: 'Clear search', exact: true })).toHaveCount(0)
})

test('a new query and clearing a zero-result search stay pending through debounce and the response', async ({ page }) => {
  await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
  let release!: () => void
  let hold = false
  const requests: string[] = []
  await mockServer(page, opened, async (_before, params) => {
    const query = params.get('q') ?? ''
    requests.push(query)
    if (hold) await new Promise<void>((resolve) => { release = resolve })
    return { json: conversations }
  })
  await page.goto('/?q=does-not-exist')
  const search = page.getByRole('searchbox', { name: 'Search conversations' })
  const status = page.locator('.section-search-status')
  await expect(page.getByText('No conversation matches.', { exact: true })).toBeVisible()
  hold = true
  await search.fill('sqlite')
  expect(requests.at(-1)).toBe('does-not-exist')
  expect(await status.textContent()).toBe('Searching…')
  await expect(status).toHaveText('Searching…')
  await expect(page.getByText('No conversation matches.', { exact: true })).toHaveCount(0)
  await expect.poll(() => requests.at(-1)).toBe('sqlite')
  await expect(status).toHaveText('Searching…')
  await expect(page.getByText('No conversation matches.', { exact: true })).toHaveCount(0)
  hold = false
  release()
  await expect(row(page, 'Speed up the sqlite reader')).toBeVisible()
  await expect(status).toHaveText('1 conversation matches.')
  await search.fill('does-not-exist')
  await expect(page.getByText('No conversation matches.', { exact: true })).toBeVisible()
  hold = true
  await page.getByRole('button', { name: 'Clear search', exact: true }).click()
  expect(requests.at(-1)).toBe('does-not-exist')
  expect(await status.textContent()).toBe('Searching…')
  await expect(status).toHaveText('Searching…')
  await expect(page.getByText('No conversation matches.', { exact: true })).toHaveCount(0)
  await expect.poll(() => requests.at(-1)).toBe('')
  await expect(status).toHaveText('Searching…')
  await expect(page.getByText('No conversation matches.', { exact: true })).toHaveCount(0)
  hold = false
  release()
  await expectLoaded(page, 9)
  await expect(status).toBeEmpty()
})

test('an authoritative older page clears a selected tool whose source disappears while keeping the place', async ({ page }) => {
  await page.addInitScript(() => { Reflect.deleteProperty(window, 'IntersectionObserver') })
  const base = conversations.conversations[0]
  const current = { ...conversations, next: NEXT, conversations: [{ ...base, id: 'current-local', title: 'current local', state: 'active' }] }
  const later = {
    ...conversations,
    tools: conversations.tools.map((source: { tool: string }) => source.tool === 'codex' ? { ...source, found: false } : source),
    conversations: [{ ...base, id: 'older-local', title: 'older local', state: 'active' }],
  }
  await mockServer(page, opened, (before) => ({ json: before ? later : current }))
  await page.goto('/?place=local')
  await expect(row(page, 'current local')).toBeVisible()
  await chip(page, 'Codex').click()
  await expect(page.locator('li.conversation')).toHaveCount(0)
  await page.getByRole('button', { name: 'Load the week before' }).click()
  await expect(chip(page, 'Codex')).toHaveCount(0)
  await expect(row(page, 'older local')).toBeVisible()
  await expect(row(page, 'current local')).toBeVisible()
  await expect(page.getByRole('group', { name: 'Filter by place' }).getByRole('button', { name: 'Local', exact: true })).toHaveAttribute('aria-pressed', 'true')
  await expect(chip(page, 'Claude Code')).toHaveAttribute('aria-pressed', 'false')
  await expect(page).toHaveURL(/place=local/)
})

test('a failed first load names the list and Retry loads it', async ({ page }) => {
  await page.clock.install({ time: NOW })
  let attempts = 0
  await mockServer(page, opened, () => {
    attempts += 1
    return attempts === 1 ? { status: 500, json: { error: 'scan failed' } } : { json: conversations }
  })
  await page.goto('/')
  const failure = page.getByRole('alert').filter({ hasText: 'Could not load conversations' })
  await expect(failure).toBeVisible()
  await failure.getByRole('button', { name: 'Retry' }).click()
  await expect(page.getByRole('searchbox', { name: 'Search conversations' })).toBeVisible()
  await expect(failure).toHaveCount(0)
  expect(attempts).toBe(2)
})

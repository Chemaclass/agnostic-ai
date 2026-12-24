import { expect, test, type Page, type Route } from '@playwright/test'

// The list's ⋯ menu, the quit question and the hidden circle, on the real companion pages served by companion/dev/preview.mjs.

async function openPanel(page: Page) {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'mixed' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  await expect(page.locator('#list .row, #list > .empty').first()).toBeVisible()
}

async function openSettings(page: Page) {
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Settings', exact: true })).toBeVisible()
}

function sent(page: Page, path: string) {
  const paths: string[] = []
  page.on('request', (request) => {
    if (request.method() === 'POST' && new URL(request.url()).pathname === path) paths.push(path)
  })
  return paths
}

test('the keys move through the menu and end on Quit, after Hide', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)

  await page.getByRole('button', { name: 'Settings', exact: true }).focus()
  const menu = page.getByRole('region', { name: 'Settings', exact: true })
  const order = [
    menu.getByRole('switch', { name: 'Animate companion' }),
    menu.getByRole('switch', { name: 'Dim when idle' }),
    menu.getByRole('switch', { name: 'Small companion' }),
    menu.getByRole('radio', { name: 'Supervised', exact: true }),
    menu.getByRole('switch', { name: 'Answer permission requests from the companion' }),
    menu.getByRole('switch', { name: 'Ask me before an agent sends a message' }),
    menu.getByRole('button', { name: 'Open from anywhere' }),
    menu.getByRole('button', { name: 'Send copied text' }),
    menu.getByRole('button', { name: 'Keyboard shortcuts', exact: true }),
    menu.getByRole('switch', { name: 'Start at login' }),
    menu.getByRole('button', { name: /^Hide Agnostic Companion/ }),
    menu.getByRole('button', { name: 'Quit Agnostic Companion' }),
  ]
  for (const item of order) {
    await page.keyboard.press('Tab')
    await expect(item).toBeFocused()
  }
})

test('Escape closes the menu and keeps the list; a second Escape hides the list', async ({ page }) => {
  await openPanel(page)
  const hides = sent(page, '/api/panel/hide')
  await openSettings(page)

  await page.keyboard.press('Escape')
  await expect(page.getByRole('region', { name: 'Settings', exact: true })).toBeHidden()
  await expect(page.getByLabel('Search every conversation')).toBeVisible()
  expect(hides).toEqual([])

  const hidden = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/panel/hide')
  await page.keyboard.press('Escape')
  await hidden
})

const quitQuestion = (page: Page) => page.getByRole('alertdialog', { name: 'Quit Agnostic Companion?' })

async function askQuit(page: Page) {
  await openSettings(page)
  await page.getByRole('button', { name: 'Quit Agnostic Companion' }).click()
  await expect(quitQuestion(page)).toBeVisible()
}

test('Quit asks first, says how to start again, and focuses Cancel', async ({ page }) => {
  await openPanel(page)
  const quits = sent(page, '/api/quit')

  await askQuit(page)

  await expect(quitQuestion(page)).toContainText('the shortcut will not bring it back')
  await expect(quitQuestion(page)).toContainText('Open the app again, or run agnostic-ai companion to restart it.')
  await expect(quitQuestion(page)).toContainText('The shortcut works only after Hide.')
  await expect(quitQuestion(page).getByRole('button', { name: 'Cancel' })).toBeFocused()
  await expect(page.getByRole('region', { name: 'Settings', exact: true })).toBeHidden()
  expect(quits).toEqual([])
})

test('the disk image app says to open it again and names no command', async ({ page }) => {
  await openPanel(page)
  await page.route('**/api/preferences', async (route) => {
    const response = await route.fetch()
    await route.fulfill({ response, json: { ...(await response.json()), shortcutProblem: 'Ctrl+Alt+Space is not active: another app holds these keys' } })
  })
  await page.goto('/panel.html?packaged')
  await openSettings(page)
  await expect(page.getByRole('button', { name: 'Hide Agnostic Companion (open the app again to bring it back)' })).toBeVisible()

  await page.getByRole('button', { name: 'Quit Agnostic Companion' }).click()

  await expect(quitQuestion(page)).toContainText('the shortcut will not bring it back. Open the app again to restart it. The shortcut works only after Hide.', { useInnerText: true })
})

test('Quit in the question asks the shell to end the companion', async ({ page }) => {
  await openPanel(page)
  await askQuit(page)

  const quit = page.waitForRequest((request) => request.method() === 'POST' && new URL(request.url()).pathname === '/api/quit')
  await quitQuestion(page).getByRole('button', { name: 'Quit', exact: true }).click()
  await quit
  await expect.poll(async () => (await (await page.request.get('/dev/calls')).json())[0]?.path).toBe('/api/quit')
})

test('Hide instead hides the companion and does not quit', async ({ page }) => {
  await openPanel(page)
  const quits = sent(page, '/api/quit')
  await askQuit(page)

  const hidden = page.waitForRequest((request) => request.method() === 'POST' && new URL(request.url()).pathname === '/api/hide')
  await quitQuestion(page).getByRole('button', { name: 'Hide instead' }).click()
  await hidden
  await expect(quitQuestion(page)).toBeHidden()
  expect((await (await page.request.get('/api/appearance')).json()).presence).toBe('hidden')
  expect(quits).toEqual([])
})

for (const [how, cancel] of [
  ['Cancel', (page: Page) => quitQuestion(page).getByRole('button', { name: 'Cancel' }).click()],
  ['Escape', (page: Page) => page.keyboard.press('Escape')],
  ['a click away', (page: Page) => page.getByLabel('Search every conversation').click()],
] as const) {
  test(`${how} answers the quit question with no change`, async ({ page }) => {
    await openPanel(page)
    const quits = sent(page, '/api/quit')
    const hides = sent(page, '/api/hide')
    await askQuit(page)

    await cancel(page)

    await expect(quitQuestion(page)).toBeHidden()
    await expect(page.getByLabel('Search every conversation')).toBeVisible()
    expect(quits).toEqual([])
    expect(hides).toEqual([])
    expect((await (await page.request.get('/api/appearance')).json()).presence).toBe('shown')
  })
}

test('Enter on Quit with a row selected asks, and neither opens the row nor hides the list', async ({ page }) => {
  await openPanel(page)
  const opens = sent(page, '/api/open')
  const hides = sent(page, '/api/panel/hide')
  await page.getByLabel('Search every conversation').focus()
  await page.keyboard.press('ArrowDown')
  await openSettings(page)

  await page.getByRole('button', { name: 'Quit Agnostic Companion' }).focus()
  await page.keyboard.press('Enter')

  await expect(quitQuestion(page)).toBeVisible()
  await page.waitForTimeout(200)
  expect(opens).toEqual([])
  expect(hides).toEqual([])
})

test('the quit question keeps the keys: Tab goes round its three buttons', async ({ page }) => {
  await openPanel(page)
  const marks = sent(page, '/api/mark')
  await askQuit(page)
  const question = quitQuestion(page)

  const order = ['Hide instead', 'Quit', 'Cancel', 'Hide instead']
  for (const name of order) {
    await page.keyboard.press('Tab')
    await expect(question.getByRole('button', { name, exact: true })).toBeFocused()
  }
  await page.keyboard.press('Shift+Tab')
  await expect(question.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await page.keyboard.press('Enter')

  await expect(question).toBeHidden()
  expect(marks).toEqual([])
})

test('Quit in the right-click menu opens the list on the question', async ({ page }) => {
  await openPanel(page)
  const quits = sent(page, '/api/quit')

  await page.request.post('/dev/ask-quit')

  await expect(quitQuestion(page)).toBeVisible()
  await expect(quitQuestion(page).getByRole('button', { name: 'Cancel' })).toBeFocused()
  expect(quits).toEqual([])
})

async function openCircle(page: Page, fixture = 'mixed') {
  const reset = await page.request.post('/dev/fixture', { data: { name: fixture } })
  expect(reset.ok()).toBe(true)
  await page.goto('/')
}

const circle = (page: Page) => page.locator('#bubble')

test('Hide in the menu asks the shell to hide', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)

  const hide = page.getByRole('button', { name: 'Hide Agnostic Companion', exact: true })
  await expect(hide).toBeVisible()
  const hidden = page.waitForRequest((request) => request.method() === 'POST' && new URL(request.url()).pathname === '/api/hide')
  await hide.click()
  await hidden
  const appearance = await (await page.request.get('/api/appearance')).json()
  expect(appearance.presence).toBe('hidden')
})

test('Hide stays plain after a new shortcut', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)

  await page.request.post('/api/preferences/shortcut', { data: { shortcut: 'Ctrl+Shift+K' } })

  await expect(page.getByRole('button', { name: 'Hide Agnostic Companion', exact: true })).toBeVisible()
})

test('hidden, an unread reply brings back the faded circle without changing the waiting count', async ({ page }) => {
  await openCircle(page)
  await expect(page.locator('#badge')).toHaveText('1')
  expect((await page.request.post('/api/hide')).status()).toBe(204)
  await expect(page.locator('html')).toHaveAttribute('data-presence', 'hidden')

  await page.request.post('/dev/arrive')

  await expect(page.locator('html')).toHaveAttribute('data-presence', 'faded')
  await expect(circle(page)).toHaveCSS('opacity', '0.25')
  await expect(circle(page)).toHaveAccessibleName('Conversations: 1 waiting for you, 2 unread')
  await expect(page.locator('#badge')).toHaveText('1')
  await circle(page).hover()
  await expect(circle(page)).toHaveCSS('opacity', '0.25')
})

test('a click on the faded circle brings back full color, and it stays', async ({ page }) => {
  await openCircle(page)
  await page.request.post('/api/hide')
  await page.request.post('/dev/arrive')
  await expect(circle(page)).toHaveCSS('opacity', '0.25')

  await circle(page).click()

  await expect(page.locator('html')).toHaveAttribute('data-presence', 'shown')
  await expect(circle(page)).toHaveCSS('opacity', '1')
  await page.request.post('/dev/write', { data: { tool: 'claude', id: 'arrived-1' } })
  await expect(circle(page)).toHaveCSS('opacity', '1')
})

test('chats already waiting keep a hidden circle hidden, and Hide hides a faded one again', async ({ page }) => {
  await openCircle(page)
  await page.request.post('/api/hide')
  await page.request.post('/dev/arrive')
  await expect(page.locator('html')).toHaveAttribute('data-presence', 'faded')

  await page.request.post('/api/hide')
  await expect(page.locator('html')).toHaveAttribute('data-presence', 'hidden')
  // The same chat, still waiting, is listed again: nothing new waits.
  await page.request.post('/dev/arrive')
  await page.waitForTimeout(300)

  await expect(page.locator('html')).toHaveAttribute('data-presence', 'hidden')
})

test('Dim when idle does not lift a hidden idle circle to 55%', async ({ page }) => {
  await openCircle(page, 'empty')
  await page.request.post('/dev/appearance', { data: { dimWhenIdle: true } })
  await expect(circle(page)).toHaveCSS('opacity', '0.55')

  await page.request.post('/api/hide')

  await expect(circle(page)).toHaveCSS('opacity', '0.25')
})

test('the faded circle stays at 25% with Dim when idle on', async ({ page }) => {
  await openCircle(page)
  await page.request.post('/dev/appearance', { data: { dimWhenIdle: true } })
  await page.request.post('/api/hide')
  await page.request.post('/dev/arrive')

  await expect(circle(page)).toHaveCSS('opacity', '0.25')
})

const settingsMenu = (page: Page) => page.getByRole('region', { name: 'Settings', exact: true })

async function openUpdates(page: Page) {
  const toggle = settingsMenu(page).getByRole('button', { name: 'Updates', exact: true })
  if (await toggle.getAttribute('aria-expanded') === 'false') await toggle.click()
}

test('the menu shows the shared list, in its order, with the values in effect', async ({ page }) => {
  const metadata: { sections: { id: string; label: string }[]; items: { id: string; label: string }[] } = await (await page.request.get('/menu.json')).json()
  const { items, sections } = metadata
  await openPanel(page)
  await openSettings(page)

  // This fixture cannot update itself, so it has no update entry and no switch for it.
  const labels = await settingsMenu(page).locator('.menu-label:visible, .menu-item:visible, [role="radiogroup"]:visible')
    .evaluateAll((rows) => rows.map((row) => row.getAttribute('aria-label') ?? row.textContent))
  await expect(settingsMenu(page).getByRole('heading')).toHaveText(sections.map((section) => section.label))
  expect(labels).toEqual(items.filter((item) => item.id !== 'update' && item.id !== 'checkForUpdates').map((item) => item.label))
  await expect(settingsMenu(page).getByRole('switch', { name: 'Animate companion' })).toHaveAttribute('aria-checked', 'true')
  await expect(settingsMenu(page).getByRole('switch', { name: 'Dim when idle' })).toHaveAttribute('aria-checked', 'false')
  await expect(settingsMenu(page).getByRole('switch', { name: 'Small companion' })).toHaveAttribute('aria-checked', 'false')
  await expect(settingsMenu(page).getByRole('switch', { name: 'Start at login' })).toHaveAttribute('aria-checked', 'false')
})

test('switching Animate in the menu stops the circle on its own page', async ({ page, context }) => {
  await openPanel(page)
  const circlePage = await context.newPage()
  await circlePage.goto('/')
  await expect(circlePage.locator('html')).toHaveAttribute('data-motion', 'on')
  await openSettings(page)

  const saved = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/appearance/animate')
  await settingsMenu(page).getByRole('switch', { name: 'Animate companion' }).click()
  expect((await saved).postDataJSON()).toEqual({ enabled: false })

  await expect(settingsMenu(page).getByRole('switch', { name: 'Animate companion' })).toHaveAttribute('aria-checked', 'false')
  await expect(circlePage.locator('html')).toHaveAttribute('data-motion', 'off')
})

test('switching Dim when idle in the menu saves it', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)

  await settingsMenu(page).getByRole('switch', { name: 'Dim when idle' }).click()

  await expect(settingsMenu(page).getByRole('switch', { name: 'Dim when idle' })).toHaveAttribute('aria-checked', 'true')
  expect((await (await page.request.get('/api/appearance')).json()).dimWhenIdle).toBe(true)
})

test('the approval switch saves the mailbox setting and starts on', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const ask = settingsMenu(page).getByRole('switch', { name: 'Ask me before an agent sends a message' })
  await expect(ask).toHaveAttribute('aria-checked', 'true')

  const saved = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/mailbox/settings' && request.method() === 'POST')
  await ask.click()
  expect((await saved).postDataJSON()).toEqual({ approveAgentSends: false })

  await expect(ask).toHaveAttribute('aria-checked', 'false')
  expect((await (await page.request.get('/api/mailbox/settings')).json()).approveAgentSends).toBe(false)
})

test('the menu still opens when the mailbox setting cannot be read, without its switch', async ({ page }) => {
  await page.route('**/api/mailbox/settings', (route) => route.fulfill({ status: 502, contentType: 'application/json', body: '{"error":"The server is restarting."}' }))
  await openPanel(page)
  await openSettings(page)
  await expect(settingsMenu(page).getByRole('switch', { name: 'Start at login' })).toBeVisible()
  await expect(settingsMenu(page).getByRole('switch', { name: 'Ask me before an agent sends a message' })).toBeHidden()
})

async function holdNextRead(page: Page, path: string) {
  let hold!: (route: Route) => void
  const next = new Promise<Route>((resolve) => { hold = resolve })
  let first = true
  await page.route(path, (route) => {
    if (!first) return route.continue()
    first = false
    hold(route)
  })
  return { next }
}

test('a second click shares the pending menu read and Escape dismisses it', async ({ page }) => {
  await openPanel(page)
  const metadata = await holdNextRead(page, '**/menu.json')
  let reads = 0
  page.on('request', (request) => { if (new URL(request.url()).pathname === '/menu.json') reads++ })
  const button = page.locator('#menu-button')
  await button.click()
  const held = await metadata.next
  await button.click()
  await page.keyboard.press('Escape')
  const received = page.waitForResponse('**/menu.json')
  await held.continue()
  await (await received).finished()
  expect(reads).toBe(1)
  await expect(button).toHaveAttribute('aria-expanded', 'false')
  await expect(settingsMenu(page)).toBeHidden()
})

test('Hide and Quit are ready while server settings load independently', async ({ page }) => {
  await openPanel(page)
  const mailbox = await holdNextRead(page, '**/api/mailbox/settings')
  const permissions = await holdNextRead(page, '**/api/settings')
  await openSettings(page)
  const menu = settingsMenu(page)
  await expect(page.locator('#menu-button')).toHaveAttribute('aria-expanded', 'true')
  await expect(menu.getByRole('button', { name: 'Hide Agnostic Companion' })).toBeVisible()
  await expect(menu.getByRole('button', { name: 'Quit Agnostic Companion' })).toBeVisible()
  const ask = menu.getByRole('radio', { name: 'Supervised', exact: true })
  const mailboxSwitch = menu.getByRole('switch', { name: 'Ask me before an agent sends a message' })
  await expect(ask).toBeHidden()
  await expect(mailboxSwitch).toBeHidden()
  const permissionsRead = await permissions.next
  await (await mailbox.next).fulfill({ json: { approveAgentSends: true } })
  await expect(mailboxSwitch).toBeChecked()
  await expect(ask).toBeHidden()
  await permissionsRead.continue()
  await expect(ask).toBeChecked()
})

test('a late mailbox answer keeps the menu closed', async ({ page }) => {
  await openPanel(page)
  const mailbox = await holdNextRead(page, '**/api/mailbox/settings')
  await openSettings(page)
  const held = await mailbox.next
  await page.keyboard.press('Escape')
  const received = page.waitForResponse('**/api/mailbox/settings')
  await held.fulfill({ json: { approveAgentSends: false } })
  await (await received).finished()
  await expect(page.locator('#menu-button')).toHaveAttribute('aria-expanded', 'false')
  await expect(settingsMenu(page)).toBeHidden()
})

test('a reply from an earlier menu cannot replace the current mailbox setting', async ({ page }) => {
  await openPanel(page)
  const mailbox = await holdNextRead(page, '**/api/mailbox/settings')
  await openSettings(page)
  const held = await mailbox.next
  await page.keyboard.press('Escape')
  await openSettings(page)
  const ask = settingsMenu(page).getByRole('switch', { name: 'Ask me before an agent sends a message' })
  await expect(ask).toBeChecked()
  const received = page.waitForResponse('**/api/mailbox/settings')
  await held.fulfill({ json: { approveAgentSends: false } })
  await (await received).finished()
  await expect(ask).toBeChecked()
})

test('a refused switch in the circle menu opens Settings with the reason', async ({ page }) => {
  await openPanel(page)
  const reason = 'change start at login: not allowed'
  const response = await page.request.post('/dev/open-settings', { data: { refusal: reason } })
  expect(response.ok()).toBe(true)
  const menu = settingsMenu(page)
  await expect(menu.getByRole('status').filter({ hasText: reason })).toBeFocused()
  await expect(menu.getByRole('switch', { name: 'Start at login' })).not.toBeChecked()
})

test('switching Small companion in the menu saves it', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)

  const saved = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/appearance/small-companion')
  await settingsMenu(page).getByRole('switch', { name: 'Small companion' }).click()
  expect((await saved).postDataJSON()).toEqual({ enabled: true })

  await expect(settingsMenu(page).getByRole('switch', { name: 'Small companion' })).toHaveAttribute('aria-checked', 'true')
  expect((await (await page.request.get('/api/appearance')).json()).smallCompanion).toBe(true)
})

test('the small window shows the circle, its mark, ring and badge at two thirds', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'mixed' } })
  // The shell sizes the native window: 92 points for the regular circle, 64 for the small one.
  await page.setViewportSize({ width: 92, height: 92 })
  await page.goto('/')
  await expect(page.locator('#badge')).toBeVisible()
  await expect(page.locator('#bubble')).toHaveCSS('width', '60px')
  await expect(page.locator('.mark')).toHaveCSS('width', '32px')
  await expect(page.locator('.ring')).toHaveCSS('width', '68px')
  await expect(page.locator('#badge')).toHaveCSS('height', '22px')

  await page.setViewportSize({ width: 64, height: 64 })

  await expect(page.locator('#bubble')).toHaveCSS('width', '40px')
  await expect(page.locator('.mark')).toHaveCSS('width', '21px')
  await expect(page.locator('.ring')).toHaveCSS('width', '46px')
  await expect(page.locator('#badge')).toHaveCSS('height', '16px')
})

test('a change made in the right-click menu shows in the open menu', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)

  // The tests post what the right-click menu would change.
  await page.request.post('/dev/appearance', { data: { animate: false, dimWhenIdle: true, smallCompanion: true } })
  await page.request.post('/api/preferences/start-at-login', { data: { enabled: true } })

  await expect(settingsMenu(page).getByRole('switch', { name: 'Animate companion' })).toHaveAttribute('aria-checked', 'false')
  await expect(settingsMenu(page).getByRole('switch', { name: 'Dim when idle' })).toHaveAttribute('aria-checked', 'true')
  await expect(settingsMenu(page).getByRole('switch', { name: 'Small companion' })).toHaveAttribute('aria-checked', 'true')
  await expect(settingsMenu(page).getByRole('switch', { name: 'Start at login' })).toHaveAttribute('aria-checked', 'true')
})

test('Open from anywhere in the right-click menu opens the menu on the shortcut, without recording', async ({ page }) => {
  await openPanel(page)

  await page.request.post('/dev/open-settings')

  await expect(settingsMenu(page)).toBeVisible()
  const shortcut = settingsMenu(page).getByRole('button', { name: 'Open from anywhere' })
  await expect(shortcut).toBeFocused()
  await expect(shortcut).not.toHaveClass(/is-recording/)
})

test('Send copied text in the right-click menu opens the menu on the send shortcut', async ({ page }) => {
  await openPanel(page)

  await page.request.post('/dev/open-send-settings')

  await expect(settingsMenu(page)).toBeVisible()
  const send = settingsMenu(page).getByRole('button', { name: 'Send copied text' })
  await expect(send).toBeFocused()
  await expect(send).not.toHaveClass(/is-recording/)
})

test('keys every app uses are refused and the old shortcut stays', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const posts = sent(page, '/api/preferences/shortcut')
  const open = settingsMenu(page).getByRole('button', { name: 'Open from anywhere' })

  for (const [keys, spelled] of [['Meta+KeyQ', 'Cmd+Q'], ['Meta+KeyC', 'Cmd+C'], ['Control+Tab', 'Ctrl+Tab']]) {
    await open.click()
    await page.keyboard.press(keys)
    await expect(settingsMenu(page)).toContainText(`${spelled} is a shortcut every app uses; choose other keys`)
    await expect(open).toHaveText('⌃⌥Space')
  }
  expect(posts).toEqual([])

  await open.click()
  await page.keyboard.press('Control+Alt+KeyK')
  await expect(open).toHaveText('⌃⌥K')
  await expect(settingsMenu(page)).not.toContainText('every app uses')
})

test('keys that type a sign with AltGr are refused with that sign', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const posts = sent(page, '/api/preferences/send-shortcut')
  const send = settingsMenu(page).getByRole('button', { name: 'Send copied text' })
  await send.click()

  // What Windows' web view sends for the AltGr key, then for Ctrl+Alt+V, on a Czech keyboard.
  await page.evaluate(() => document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: 'AltGraph', code: 'AltRight', keyCode: 18, modifierAltGraph: true, bubbles: true, cancelable: true })))
  await expect(settingsMenu(page)).toContainText('AltGr types signs on this keyboard; hold Ctrl and Alt instead')

  await send.click()
  await page.evaluate(() => document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: '@', code: 'KeyV', keyCode: 86, modifierAltGraph: true, bubbles: true, cancelable: true })))

  await expect(settingsMenu(page)).toContainText('AltGr+V types @ on this keyboard; choose other keys')
  await expect(send).toHaveText('⌃⌥V')
  expect(posts).toEqual([])
})

test('the send shortcut changes on its own, and the open shortcut\'s keys are refused', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const open = settingsMenu(page).getByRole('button', { name: 'Open from anywhere' })
  const send = settingsMenu(page).getByRole('button', { name: 'Send copied text' })
  await expect(send).toHaveText('⌃⌥V')

  await send.click()
  await expect(send).toHaveText('Press the new keys')
  await expect(open).not.toHaveClass(/is-recording/)
  await page.keyboard.press('Control+Alt+KeyB')
  await expect(send).toHaveText('⌃⌥B')
  await expect(open).toHaveText('⌃⌥Space')

  await send.click()
  await page.keyboard.press('Control+Alt+Space')
  await expect(settingsMenu(page)).toContainText('Ctrl+Alt+Space already opens the list; choose other keys')
  await expect(send).toHaveText('⌃⌥B')
  const preferences = await (await page.request.get('/api/preferences')).json()
  expect(preferences).toMatchObject({ shortcut: 'Ctrl+Alt+Space', sendShortcut: 'Ctrl+Alt+B' })
})

test('a known update shows a badge, asks in the panel, then shows the first step', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-available' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const button = page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true })
  await expect(button).toBeVisible()
  await expect(button).toHaveAttribute('data-update', '0.97.0')
  const starts = sent(page, '/api/update/start')

  await button.click()
  const menu = page.getByRole('region', { name: 'Settings', exact: true })
  const entry = menu.getByRole('button', { name: 'Update to v0.97.0', exact: true })
  await expect(menu.locator('.menu-item:visible')).toHaveText(['Keyboard shortcuts', 'Updates', 'Hide Agnostic Companion', 'Quit Agnostic Companion'])
  await openUpdates(page)
  await entry.click()

  await expect(menu).toBeHidden()
  const question = page.getByRole('alertdialog', { name: 'Update to v0.97.0 and restart?' })
  await expect(question).toBeVisible()
  await expect(question.getByRole('button', { name: 'Later' })).toBeFocused()
  expect(starts).toEqual([])
  await question.getByRole('button', { name: 'Update and restart' }).click()

  await expect(question).toBeHidden()
  await expect(page.getByRole('region', { name: 'Update' }).getByRole('status')).toHaveText('Downloading v0.97.0…')
  expect(starts).toEqual(['/api/update/start'])
})

test('Later and Escape close the update question without updating', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-available' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const starts = sent(page, '/api/update/start')
  const question = page.getByRole('alertdialog', { name: 'Update to v0.97.0 and restart?' })
  for (const close of [() => question.getByRole('button', { name: 'Later' }).click(), () => page.keyboard.press('Escape')]) {
    await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
    await openUpdates(page)
    await page.getByRole('region', { name: 'Settings', exact: true }).getByRole('button', { name: 'Update to v0.97.0', exact: true }).click()
    await expect(question).toBeVisible()
    await close()
    await expect(question).toBeHidden()
  }
  expect(starts).toEqual([])
})

test('a failed update names the reason and the log, and Retry starts it again', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-failed' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const status = page.getByRole('region', { name: 'Update' })
  await expect(status.getByRole('status')).toHaveText('The update did not finish: the download did not match its checksum.')
  await expect(status).toContainText('Details: /Users/you/Library/Application Support/agnostic-ai/companion-update.log')
  await expect(status.getByRole('button', { name: 'Release page' })).toBeVisible()
  const starts = sent(page, '/api/update/start')

  await status.getByRole('button', { name: 'Retry' }).click()

  await expect(status.getByRole('status')).toHaveText('Downloading v0.97.0…')
  await expect(status.getByRole('button', { name: 'Retry' })).toBeHidden()
  expect(starts).toEqual(['/api/update/start'])
})

test('after a failed update the entry looks for a newer release and asks about that one', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-failed' } })
  expect(reset.ok()).toBe(true)
  const checks = sent(page, '/api/update')
  await page.route('**/api/update', (route) => {
    const found = route.request().method() === 'GET' && checks.length > 0
    return found ? route.fulfill({ json: { state: 'available', version: '0.98.0', current: '0.96.0' } }) : route.fallback()
  })
  await page.goto('/panel.html')
  await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
  await openUpdates(page)

  await settingsMenu(page).getByRole('button', { name: 'Update to v0.97.0', exact: true }).click()

  await expect(page.getByRole('alertdialog', { name: 'Update to v0.98.0 and restart?' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Update' })).toBeHidden()
  expect(checks).toEqual(['/api/update'])
})

test('Dismiss hides the update message until the update changes', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-failed' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const status = page.getByRole('region', { name: 'Update' })
  await expect(status).toBeVisible()

  await status.getByRole('button', { name: 'Dismiss' }).click()

  await expect(status).toBeHidden()
  await status.page().request.post('/api/update/start')
  await expect(status.getByRole('status')).toHaveText('Downloading v0.97.0…')
})

test('a companion that cannot update itself shows no update entry and no badge', async ({ page }) => {
  await openPanel(page)
  await expect(page.locator('#menu-button')).not.toHaveAttribute('data-update')
  await openSettings(page)
  await expect(settingsMenu(page).getByRole('button', { name: /update/i })).toHaveCount(0)
  await expect(settingsMenu(page).getByRole('switch', { name: 'Check for updates automatically' })).toHaveCount(0)
})

for (const [name, command, shell] of [
  ['update-copy', 'agnostic-ai upgrade', 'a terminal'],
  ['update-npm-copy', "'/tmp/npm prefix A/lib/node_modules/@agnostic-ai/darwin-arm64/agnostic-ai' upgrade", 'a terminal'],
  ['update-npm-copy-windows', String.raw`& 'C:\npm prefix A\agnostic-ai.exe' upgrade`, 'PowerShell'],
]) {
  test(`a manual update copies the command from its offer (${name})`, async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    const reset = await page.request.post('/dev/fixture', { data: { name } })
    expect(reset.ok()).toBe(true)
    await page.goto('/panel.html')
    const starts = sent(page, '/api/update/start')

    await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
    await openUpdates(page)
    await settingsMenu(page).getByRole('button', { name: 'Update to v0.97.0', exact: true }).click()
    const question = page.getByRole('alertdialog', { name: 'Update to v0.97.0', exact: true })
    await expect(question).toContainText(command)
    await expect(question).toContainText(`Run this in ${shell}`)
    await question.getByRole('button', { name: 'Copy command' }).click()

    await expect(page.locator('#toast')).toHaveText(`Copied ${command}. Paste it in ${shell}.`)
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)
    expect(starts).toEqual([])
  })
}

test('a refused update copy leaves the exact command selectable in the update notice', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: () => Promise.reject(new Error('Permission denied')) } })
  })
  await page.request.post('/dev/fixture', { data: { name: 'update-npm-copy-windows' } })
  await page.goto('/panel.html')
  await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
  await openUpdates(page)
  await settingsMenu(page).getByRole('button', { name: 'Update to v0.97.0', exact: true }).click()
  const offer = page.getByRole('alertdialog', { name: 'Update to v0.97.0', exact: true })
  const command = await offer.locator('code').innerText()
  await offer.getByRole('button', { name: 'Copy command' }).click()
  await expect(offer).toBeHidden()

  const status = page.getByRole('region', { name: 'Update' })
  await expect(status.locator('code:visible')).toHaveText(command)
  await expect(status.locator('code:visible')).toHaveCSS('user-select', 'text')
  await expect(status).toContainText('PowerShell')
  await expect(status.getByRole('button', { name: 'Copy command' })).toBeVisible()
  await page.getByRole('button', { name: 'Dismiss error' }).click()
  await expect(status).toBeVisible()
  await status.getByRole('button', { name: 'Dismiss', exact: true }).click()
  await expect(status).toBeHidden()
})

test('an open npm copy offer closes when its command is withdrawn for the same release', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-npm-copy' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')

  await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
  await openUpdates(page)
  await settingsMenu(page).getByRole('button', { name: 'Update to v0.97.0', exact: true }).click()
  const question = page.getByRole('alertdialog', { name: 'Update to v0.97.0', exact: true })
  await expect(question.getByRole('button', { name: 'Copy command' })).toBeVisible()

  const updated = await page.request.post('/dev/fixture', { data: { name: 'update-npm-manual' } })
  expect(updated.ok()).toBe(true)
  await expect(question).toBeHidden()
})

test('an npm install with unknown ownership offers the release page and package-manager guidance', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-npm-manual' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const starts = sent(page, '/api/update/start')
  const opened = sent(page, '/api/update/release-page')

  await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
  await openUpdates(page)
  await settingsMenu(page).getByRole('button', { name: 'Update to v0.97.0', exact: true }).click()
  const question = page.getByRole('alertdialog', { name: 'Update to v0.97.0', exact: true })
  await expect(question).toContainText('Use the package manager you installed agnostic-ai with.')
  await expect(question.getByRole('button', { name: 'Copy command' })).toHaveCount(0)
  await expect(question.getByRole('button', { name: 'Update and restart' })).toHaveCount(0)
  await expect(page.locator('#update-command')).toBeHidden()
  await question.getByRole('button', { name: 'Release page' }).click()

  await expect(question).toBeHidden()
  await expect.poll(() => opened).toEqual(['/api/update/release-page'])
  expect(starts).toEqual([])
})

test('a failed terminal update offers Retry and the command to copy', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-failed-terminal' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const status = page.getByRole('region', { name: 'Update' })
  await expect(status.getByRole('status')).toHaveText('The update did not finish: the package manager could not run from the companion.')
  await expect(status.getByRole('button', { name: 'Retry' })).toBeVisible()

  await status.getByRole('button', { name: 'Copy command' }).click()

  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('agnostic-ai upgrade')
})

test('an npm update that may have moved its CLI offers a fresh check and the release page', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-npm-check-again' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const status = page.getByRole('region', { name: 'Update' })
  await expect(status.getByRole('status')).toContainText('Check for updates again')
  await expect(status.getByRole('button', { name: 'Release page' })).toBeVisible()
  await expect(status.getByRole('button', { name: 'Copy command' })).toHaveCount(0)
  await expect(status.getByRole('button', { name: 'Retry' })).toHaveCount(0)
  const starts = sent(page, '/api/update/start')
  const checks = sent(page, '/api/update')

  await openSettings(page)
  await openUpdates(page)
  await settingsMenu(page).getByRole('button', { name: 'Check for updates', exact: true }).click()

  await expect.poll(() => checks).toEqual(['/api/update'])
  expect(starts).toEqual([])
  await expect(page.getByRole('alertdialog')).toHaveCount(0)
})

test('Check for updates automatically is on by default and turns off', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-available' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const saves = sent(page, '/api/preferences/check-for-updates')
  await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
  await openUpdates(page)
  const automatic = settingsMenu(page).getByRole('switch', { name: 'Check for updates automatically' })
  await expect(automatic).toHaveAttribute('aria-checked', 'true')

  await automatic.click()

  await expect(automatic).toHaveAttribute('aria-checked', 'false')
  expect(saves).toEqual(['/api/preferences/check-for-updates'])
  await expect(settingsMenu(page).getByRole('button', { name: 'Update to v0.97.0', exact: true })).toBeEnabled()
})

test('Updates opens with the keyboard and both controls stay reachable when automatic checks are off', async ({ page, context }) => {
  await page.request.post('/dev/fixture', { data: { name: 'update-older-cli' } })
  await page.goto('/panel.html')
  await openSettings(page)
  const menu = settingsMenu(page)
  const toggle = menu.getByRole('button', { name: 'Updates', exact: true })
  const manual = menu.getByRole('button', { name: 'Check for updates', exact: true })
  const automatic = menu.getByRole('switch', { name: 'Check for updates automatically' })
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(manual).toBeHidden()
  await expect(automatic).toBeHidden()
  await toggle.focus()
  await page.keyboard.press('Enter')
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await page.keyboard.press('Tab')
  await expect(manual).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(automatic).toBeFocused()
  await page.keyboard.press('Space')
  await expect(automatic).toHaveAttribute('aria-checked', 'false')

  const other = await context.newPage()
  await other.goto('/panel.html')
  await openSettings(other)
  await openUpdates(other)
  const otherAutomatic = settingsMenu(other).getByRole('switch', { name: 'Check for updates automatically' })
  await expect(otherAutomatic).toHaveAttribute('aria-checked', 'false')
  await otherAutomatic.click()
  await expect(automatic).toHaveAttribute('aria-checked', 'true')
  await otherAutomatic.click()
  await expect(automatic).toHaveAttribute('aria-checked', 'false')

  const checks = sent(page, '/api/update')
  await manual.click()
  await expect.poll(() => checks).toEqual(['/api/update'])
  await expect(menu).toBeHidden()
  await openSettings(page)
  await toggle.focus()
  await page.keyboard.press('Space')
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(manual).toBeHidden()
  await page.keyboard.press('Tab')
  await expect(menu.getByRole('button', { name: 'Hide Agnostic Companion', exact: true })).toBeFocused()
})

for (const [state, label, disabled] of [
  ['checking', 'Checking for updates…', true],
  ['updating', 'Updating to v0.97.0…', true],
  ['failed', 'Update to v0.97.0', false],
] as const) {
  test(`Updates keeps the ${state} action and automatic switch together`, async ({ page }) => {
    await page.route('**/api/update', (route) => route.fulfill({ json: { state, version: '0.97.0', current: '0.96.0' } }))
    await openPanel(page)
    await page.locator('#menu-button').click()
    await openUpdates(page)
    const manual = settingsMenu(page).getByRole('button', { name: label, exact: true })
    await expect(manual).toBeVisible()
    await expect(manual).toBeEnabled({ enabled: !disabled })
    await expect(settingsMenu(page).getByRole('switch', { name: 'Check for updates automatically' })).toBeEnabled()
  })
}

test('an older separate command line tool shows both versions and its upgrade command', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-older-cli' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  await expect(page.locator('#companion-version-text')).toHaveText('v0.96.0')
  const status = page.getByRole('region', { name: 'Update' })
  await expect(status.getByRole('status')).toHaveText('The agnostic-ai command at /opt/homebrew/bin/agnostic-ai is v0.95.0, older than this app (v0.96.0). Run this in a terminal to upgrade it.')
  await expect(status.getByRole('button', { name: 'Retry' })).toBeHidden()

  await status.getByRole('button', { name: 'Copy command' }).click()

  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("'/opt/homebrew/bin/agnostic-ai' upgrade")
})

test('where the companion cannot update itself, the question and a failure open the release page', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-copy' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  const opened = sent(page, '/api/update/release-page')

  await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
  await openUpdates(page)
  await settingsMenu(page).getByRole('button', { name: 'Update to v0.97.0', exact: true }).click()
  const question = page.getByRole('alertdialog', { name: 'Update to v0.97.0', exact: true })
  await question.getByRole('button', { name: 'Release page' }).click()

  await expect(question).toBeHidden()
  await expect.poll(() => opened).toEqual(['/api/update/release-page'])

  await page.request.post('/dev/fixture', { data: { name: 'update-failed-terminal' } })
  await page.goto('/panel.html')
  await page.getByRole('region', { name: 'Update' }).getByRole('button', { name: 'Release page' }).click()
  await expect.poll(() => opened.length).toBe(2)
})

test('a disk image update question offers no release page', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'update-available' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')

  await page.getByRole('button', { name: 'Settings: update to v0.97.0 available', exact: true }).click()
  await openUpdates(page)
  await settingsMenu(page).getByRole('button', { name: 'Update to v0.97.0', exact: true }).click()

  await expect(page.getByRole('alertdialog').getByRole('button', { name: 'Release page' })).toBeHidden()
})

test('the shield previews each level and saves edits only after confirmation', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 500 })
  await openPanel(page)
  const shield = page.locator('#permissions')
  await shield.click()
  const menu = settingsMenu(page)
  const levels = menu.getByRole('radiogroup', { name: 'Default approval level' })
  const supervised = levels.getByRole('radio', { name: 'Supervised' })
  const edits = levels.getByRole('radio', { name: 'Auto-accept edits' })
  const saves = sent(page, '/api/settings')
  await expect(supervised).toBeChecked()
  await expect(levels.getByRole('radio')).toHaveCount(4)
  await expect(edits).toHaveAccessibleDescription(/Approve supported project file edits/)
  await edits.hover()
  await expect(menu.getByText('Auto-accept edits', { exact: true })).toBeInViewport()
  await expect(supervised).toBeChecked()
  await menu.getByRole('heading', { name: 'Permissions' }).hover()
  await expect(menu.getByText('Leave permission requests to me.')).toBeVisible()
  await edits.click()
  await expect(menu.getByText(/replace file contents/)).toBeVisible()
  await page.keyboard.press('Escape')
  expect(saves).toEqual([])
  await shield.click()
  await expect(supervised).toBeChecked()
  await edits.click()
  await menu.getByRole('button', { name: 'Turn on' }).click()
  await expect(edits).toBeChecked()
  await expect(shield).toHaveAttribute('data-mode', 'edits')
  await expect(shield.locator('.edits')).toBeVisible()
  await expect(menu.getByText('Claude Code and Codex need setup.')).toBeVisible()
  await page.reload()
  await shield.click()
  await expect(edits).toBeChecked()
  await expect(edits).toBeFocused()
  expect(saves).toEqual(['/api/settings'])
})

test('a refused approval change leaves the previous level selected', async ({ page }) => {
  await openPanel(page)
  await page.route('**/api/settings', (route) => route.request().method() === 'POST'
    ? route.fulfill({ status: 403, json: { error: 'Permission denied.' } })
    : route.continue())
  await page.locator('#permissions').click()
  const menu = settingsMenu(page)
  await menu.getByRole('radio', { name: 'Auto-accept edits' }).click()
  await menu.getByRole('button', { name: 'Turn on' }).click()
  await expect(menu.getByText('Permission denied.')).toBeVisible()
  await expect(menu.getByRole('radio', { name: 'Supervised' })).toBeChecked()
  await expect(page.locator('#permissions')).toHaveAttribute('data-mode', 'ask')
})

test('Supervised clears an active edits override and dismisses any pending confirmation', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'edits-override' } })
  await page.goto('/panel.html')
  const shield = page.locator('#permissions')
  await expect(shield).toHaveAttribute('data-mode', 'edits')
  await shield.click()
  const menu = settingsMenu(page)
  await expect(menu.getByText('Default: Supervised. Shield: Auto-accept edits.')).toBeVisible()
  await menu.getByRole('radio', { name: 'Auto-review' }).click()
  await expect(menu.getByRole('button', { name: 'Turn on' })).toBeVisible()
  await menu.getByRole('radio', { name: 'Supervised' }).click()
  await expect(menu.getByRole('button', { name: 'Turn on' })).toBeHidden()
  await expect(shield).toHaveAttribute('data-mode', 'ask')
})

test('choosing Auto-approve asks first, then saves, and Finish setup… installs the hook', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const menu = settingsMenu(page)
  await expect(menu.getByRole('radio', { name: 'Supervised', exact: true })).toHaveAttribute('aria-checked', 'true')
  const saves = sent(page, '/api/settings')

  await menu.getByRole('radio', { name: 'Auto-approve' }).click()
  await expect(menu.getByText('Approve every call for you?')).toBeVisible()
  await menu.getByRole('button', { name: 'Cancel' }).click()
  expect(saves).toEqual([])
  await expect(menu.getByRole('radio', { name: 'Supervised', exact: true })).toHaveAttribute('aria-checked', 'true')

  await menu.getByRole('radio', { name: 'Auto-approve' }).click()
  const saved = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/settings' && request.method() === 'POST')
  await menu.getByRole('button', { name: 'Turn on' }).click()
  expect((await saved).postDataJSON()).toEqual({ key: 'approvals.mode', value: 'yolo', expected: 'ask' })
  await expect(menu.getByRole('radio', { name: 'Auto-approve' })).toHaveAttribute('aria-checked', 'true')
  await expect(menu.getByRole('radio', { name: 'Auto-approve' })).toBeFocused()
  await expect(menu.getByText('Claude Code and Codex need setup.')).toBeVisible()
  await expect(page.locator('#permissions')).toHaveAttribute('data-mode', 'yolo')

  await menu.getByRole('button', { name: 'Finish setup…' }).click()
  await expect(menu.getByText('Review all pending changes to your tool settings, including approvals, before applying them.')).toBeVisible()
  await expect(menu.getByText('create /Users/you/.codex/hooks.json')).toBeVisible()
  await menu.getByRole('button', { name: 'Apply', exact: true }).click()
  await expect(menu.getByText(/Applied: 2 files written\. Codex will show Hooks need review once/)).toBeVisible()
  await expect(menu.getByText(/need setup/)).toBeHidden()
  await expect(menu.getByRole('button', { name: 'Finish setup…' })).toBeHidden()
  await expect(menu.getByRole('switch', { name: 'Answer permission requests from the companion' })).toBeFocused()
})

test('Supervised saves at once, without a question', async ({ page }) => {
  const reset = await page.request.post('/dev/fixture', { data: { name: 'auto-approvals' } })
  expect(reset.ok()).toBe(true)
  await page.goto('/panel.html')
  await openSettings(page)
  const menu = settingsMenu(page)
  await expect(menu.getByRole('radio', { name: 'Auto-approve' })).toHaveAttribute('aria-checked', 'true')

  const saved = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/settings' && request.method() === 'POST')
  await menu.getByRole('radio', { name: 'Supervised', exact: true }).click()
  expect((await saved).postDataJSON()).toEqual({ key: 'approvals.mode', value: 'ask', expected: 'yolo' })
  await expect(menu.getByRole('radio', { name: 'Supervised', exact: true })).toHaveAttribute('aria-checked', 'true')
  await expect(page.locator('#permissions')).toHaveAttribute('data-mode', 'ask')
})

test('Supervised clears an active override even when the home default is already ask', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'approval-override' } })
  await page.goto('/panel.html')
  const shield = page.locator('#permissions')
  await expect(shield).toHaveAttribute('data-mode', 'yolo')
  await shield.click()
  const ask = settingsMenu(page).getByRole('radio', { name: 'Supervised', exact: true })
  await expect(ask).toBeFocused()
  const saved = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/settings' && request.method() === 'POST')
  await ask.click()
  expect((await saved).postDataJSON()).toEqual({ key: 'approvals.mode', value: 'ask', expected: 'ask' })
  await expect(shield).toHaveAttribute('data-mode', 'ask')
})

test('a change made elsewhere shows in the open menu within seconds', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const menu = settingsMenu(page)
  await expect(menu.getByRole('switch', { name: 'Answer permission requests from the companion' })).toHaveAttribute('aria-checked', 'false')

  const outside = await page.request.post('/api/settings', { data: { key: 'approvals.companion', value: true } })
  expect(outside.ok()).toBe(true)

  await expect(menu.getByRole('switch', { name: 'Answer permission requests from the companion' })).toHaveAttribute('aria-checked', 'true', { timeout: 4_000 })
})

test('the shield still offers Supervised when permission settings cannot load', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'auto-approvals' } })
  await page.goto('/panel.html')
  const shield = page.locator('#permissions')
  await expect(shield).toHaveAttribute('data-mode', 'yolo')
  await shield.click()
  await expect(settingsMenu(page).getByRole('radio', { name: 'Auto-approve' })).toBeFocused()
  await page.keyboard.press('Escape')
  await page.route('**/api/settings', (route) => route.fulfill({ status: 502, json: { error: 'Unavailable' } }))
  await shield.click()
  const menu = settingsMenu(page)
  await expect(menu.getByText('Could not load permission settings.')).toBeInViewport()
  const ask = menu.getByRole('button', { name: 'Supervised', exact: true })
  await expect(ask).toBeFocused()
  const saved = page.waitForRequest((request) => request.url().endsWith('/api/approvals/ask'))
  await ask.click()
  expect((await saved).postDataJSON()).toEqual({ mode: 'ask' })
  await expect(shield).toHaveAttribute('data-mode', 'ask')
  await expect(menu).toBeHidden()
})

test('the approvals rows hide when the settings cannot be read, and the rest of the menu works', async ({ page }) => {
  await page.route('**/api/settings', (route) => route.fulfill({ status: 502, contentType: 'application/json', body: '{"error":"The server is restarting."}' }))
  await openPanel(page)
  await openSettings(page)
  const menu = settingsMenu(page)
  await expect(menu.getByRole('switch', { name: 'Start at login' })).toBeVisible()
  await expect(menu.getByRole('radio', { name: 'Supervised', exact: true })).toBeHidden()
  await expect(menu.getByRole('switch', { name: 'Answer permission requests from the companion' })).toBeHidden()
  await menu.getByRole('switch', { name: 'Dim when idle' }).click()
  await expect(menu.getByRole('switch', { name: 'Dim when idle' })).toHaveAttribute('aria-checked', 'true')
})

test('the mode radios take one Tab stop, the arrows move between them, and Cancel returns the focus', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const menu = settingsMenu(page)
  const ask = menu.getByRole('radio', { name: 'Supervised', exact: true })
  await menu.getByRole('switch', { name: 'Small companion' }).focus()
  await page.keyboard.press('Tab')
  await expect(ask).toBeFocused()
  await page.keyboard.press('ArrowRight')
  await expect(menu.getByRole('radio', { name: 'Auto-accept edits' })).toBeFocused()
  await expect(menu.getByText('Approve supported project file edits.', { exact: false })).toBeVisible()
  await expect(ask).toBeChecked()
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  const yolo = menu.getByRole('radio', { name: 'Auto-approve' })
  await expect(yolo).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(menu.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(ask).toBeFocused()
  await expect(ask).toHaveAttribute('aria-checked', 'true')
})

test('the permission switch explains pending setup and previews changes before applying', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const menu = settingsMenu(page)
  await menu.getByRole('switch', { name: 'Answer permission requests from the companion' }).click()
  const permissionSwitch = menu.getByRole('switch', { name: 'Answer permission requests from the companion' })
  const finish = menu.getByRole('button', { name: 'Finish setup…' })
  await expect(permissionSwitch).toBeChecked()
  await expect(permissionSwitch).toHaveAccessibleDescription(/Setup required/)
  await expect(menu.getByText('Approve or deny requests on the chat row. You can still answer in the terminal.')).toBeVisible()
  await expect(menu.getByText('Setup required', { exact: true })).toBeVisible()
  await expect(menu.getByText('Setup changes your tools’ settings files, so you can review the changes first.')).toBeVisible()
  await finish.click()
  await expect(menu.getByText('create /Users/you/.codex/hooks.json')).toBeVisible()
  await menu.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(finish).toBeFocused()
  await expect(menu.getByText('Setup required', { exact: true })).toBeVisible()
  await finish.click()
  await menu.getByRole('button', { name: 'Apply', exact: true }).click()
  await expect(permissionSwitch).toBeChecked()
  await expect(menu.getByText('Setup required', { exact: true })).toBeHidden()
})

test('a saved change that is undone elsewhere shows again in the open menu', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const menu = settingsMenu(page)
  const buttons = menu.getByRole('switch', { name: 'Answer permission requests from the companion' })
  await buttons.click()
  await expect(buttons).toHaveAttribute('aria-checked', 'true')

  const outside = await page.request.post('/api/settings', { data: { key: 'approvals.companion', value: false } })
  expect(outside.ok()).toBe(true)

  await expect(buttons).toHaveAttribute('aria-checked', 'false', { timeout: 4_000 })
})

test('the menu stays inside the card and scrolls when the window is short', async ({ page }) => {
  await page.setViewportSize({ width: 432, height: 520 })
  await openPanel(page)
  await openSettings(page)

  const menu = await page.locator('#menu').boundingBox()
  const card = await page.locator('#card').boundingBox()
  expect(menu && card).toBeTruthy()
  expect(menu!.y).toBeGreaterThanOrEqual(card!.y)
  expect(await page.locator('#menu').evaluate((node) => node.scrollHeight > node.clientHeight)).toBe(true)
})

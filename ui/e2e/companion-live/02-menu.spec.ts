import path from 'node:path'
import { test, expect, openPanel, openSettings, readJSON, COMPANION_SETTINGS, CONFIG_DIR } from './live'

test.describe.configure({ mode: 'serial' })

const settingsRegion = (page: any) => page.getByRole('region', { name: 'Settings' })

async function flip(page: any, name: string, field: string, expected: (value: any) => boolean) {
  await openPanel(page)
  await openSettings(page)
  const control = settingsRegion(page).getByRole('switch', { name, exact: true })
  const was = (await control.getAttribute('aria-checked')) === 'true'
  await control.click()
  await expect(control).toHaveAttribute('aria-checked', String(!was))
  await expect.poll(() => expected(readJSON(COMPANION_SETTINGS)?.[field])).toBe(true)
  await page.reload()
  await openSettings(page)
  await expect(settingsRegion(page).getByRole('switch', { name, exact: true })).toHaveAttribute('aria-checked', String(!was))
  // And back, so the run leaves the default.
  await settingsRegion(page).getByRole('switch', { name, exact: true }).click()
  await expect(settingsRegion(page).getByRole('switch', { name, exact: true })).toHaveAttribute('aria-checked', String(was))
  await page.reload()
  await openSettings(page)
  await expect(settingsRegion(page).getByRole('switch', { name, exact: true })).toHaveAttribute('aria-checked', String(was))
}

test('flow 3 Appearance: Animate companion round-trips through companion.json', async ({ page }) => {
  await flip(page, 'Animate companion', 'animate', (value) => value === false)
  expect(readJSON(COMPANION_SETTINGS).animate).toBe(true)
})

test('flow 3 Appearance: Dim when idle round-trips through companion.json', async ({ page }) => {
  await flip(page, 'Dim when idle', 'dimWhenIdle', (value) => value === true)
  expect(readJSON(COMPANION_SETTINGS).dimWhenIdle ?? false).toBe(false)
})

test('flow 3 Appearance: Small companion round-trips and the appearance answer follows', async ({ page }) => {
  await flip(page, 'Small companion', 'smallCompanion', (value) => value === true)
  const looks = await (await page.request.get('/api/appearance')).json()
  expect(looks.smallCompanion ?? false).toBe(false)
})

test('flow 3 App: Check for updates automatically round-trips through companion.json', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  await settingsRegion(page).getByRole('button', { name: 'Updates', exact: true }).click()
  const control = settingsRegion(page).getByRole('switch', { name: 'Check for updates automatically' })
  await expect(control).toHaveAttribute('aria-checked', 'true')
  await control.click()
  await expect(control).toHaveAttribute('aria-checked', 'false')
  await expect.poll(() => readJSON(COMPANION_SETTINGS)?.checkForUpdates).toBe(false)
  await page.reload()
  await openSettings(page)
  await settingsRegion(page).getByRole('button', { name: 'Updates', exact: true }).click()
  await expect(settingsRegion(page).getByRole('switch', { name: 'Check for updates automatically' })).toHaveAttribute('aria-checked', 'false')
  await settingsRegion(page).getByRole('switch', { name: 'Check for updates automatically' }).click()
  await expect.poll(() => readJSON(COMPANION_SETTINGS)?.checkForUpdates).toBe(true)
})

test('flow 3 App: Start at login round-trips through the (stubbed) system login item', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const control = settingsRegion(page).getByRole('switch', { name: 'Start at login' })
  await control.click()
  await expect(control).toHaveAttribute('aria-checked', 'true')
  await page.reload()
  await openSettings(page)
  await expect(settingsRegion(page).getByRole('switch', { name: 'Start at login' })).toHaveAttribute('aria-checked', 'true')
  expect((await (await page.request.get('/api/preferences')).json()).startAtLogin).toBe(true)
  await settingsRegion(page).getByRole('switch', { name: 'Start at login' }).click()
  await expect(settingsRegion(page).getByRole('switch', { name: 'Start at login' })).toHaveAttribute('aria-checked', 'false')
})

test('flow 3 Shortcuts: a new open shortcut is saved to companion.json and survives a reload', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const open = settingsRegion(page).getByRole('button', { name: 'Open from anywhere' })
  await open.click()
  await page.keyboard.press('Control+Alt+KeyK')
  await expect(open).toHaveText('⌃⌥K')
  await expect.poll(() => readJSON(COMPANION_SETTINGS)?.shortcut).toBe('Ctrl+Alt+K')
  await page.reload()
  await openSettings(page)
  await expect(settingsRegion(page).getByRole('button', { name: 'Open from anywhere' })).toHaveText('⌃⌥K')
  const send = settingsRegion(page).getByRole('button', { name: 'Send copied text' })
  await send.click()
  await page.keyboard.press('Control+Alt+KeyK')
  await expect.poll(() => readJSON(COMPANION_SETTINGS)?.shortcut).toBe('Ctrl+Alt+K')
  expect(readJSON(COMPANION_SETTINGS)?.sendShortcut).not.toBe('Ctrl+Alt+K')
  await page.keyboard.press('Escape')
  if (!(await settingsRegion(page).isVisible())) await openSettings(page)
  await settingsRegion(page).getByRole('button', { name: 'Open from anywhere' }).click()
  await page.keyboard.press('Control+Alt+Space')
  await expect.poll(() => readJSON(COMPANION_SETTINGS)?.shortcut ?? 'Ctrl+Alt+Space').toBe('Ctrl+Alt+Space')
})

test('flow 3 Shortcuts: the Keyboard shortcuts sheet opens and closes', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  await settingsRegion(page).getByRole('button', { name: 'Keyboard shortcuts' }).click()
  await expect(page.getByText('Move between controls')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByText('Move between controls')).toBeHidden()
})

test('flow 5: Ask me before an agent sends a message round-trips through the mailbox settings file', async ({ page }) => {
  const file = path.join(CONFIG_DIR, 'mailbox', 'settings.json')
  await openPanel(page)
  await openSettings(page)
  const control = settingsRegion(page).getByRole('switch', { name: 'Ask me before an agent sends a message' })
  await expect(control).toHaveAttribute('aria-checked', 'true')
  await control.click()
  await expect(control).toHaveAttribute('aria-checked', 'false')
  await expect.poll(() => readJSON(file)?.approveAgentSends).toBe(false)
  await page.reload()
  await openSettings(page)
  await expect(settingsRegion(page).getByRole('switch', { name: 'Ask me before an agent sends a message' })).toHaveAttribute('aria-checked', 'false')
  await settingsRegion(page).getByRole('switch', { name: 'Ask me before an agent sends a message' }).click()
  await expect.poll(() => readJSON(file)?.approveAgentSends).toBe(true)
})

test('flow 3 App: Hide takes the circle off and the shell reports it; the shortcut path brings it back', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  await settingsRegion(page).getByRole('button', { name: 'Hide Agnostic Companion' }).click()
  await expect.poll(async () => (await (await page.request.get('/dev/state')).json()).presence).toBe('hidden')
  // The shortcut's handler is togglePanel; the panel toggle route runs it.
  await page.request.post('/api/panel/toggle', { data: {} })
  await expect.poll(async () => (await (await page.request.get('/dev/state')).json()).presence).toBe('shown')
})

test('flow 3 App: Quit asks first; cancel keeps the companion running', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  await settingsRegion(page).getByRole('button', { name: 'Quit Agnostic Companion' }).click()
  const cancel = page.getByRole('button', { name: /Cancel|Keep|Not now/i }).first()
  await expect(cancel).toBeVisible()
  await cancel.click()
  expect((await (await page.request.get('/dev/state')).json()).base).toMatch(/^http:\/\/127\.0\.0\.1:/)
})

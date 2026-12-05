import { test, expect } from './live'

test('the circle page reads the live count and a click asks the shell to open the list', async ({ page }) => {
  await page.goto('/')
  const inbox = await (await page.request.get('/api/inbox')).json()
  const circle = page.getByRole('button', { name: /^Conversations/ })
  await expect(circle).toHaveText(String(inbox.view.needsYou))
  await circle.click()
  await expect.poll(async () => (await (await page.request.get('/dev/state')).json()).panelVisible).toBe(true)
  await page.request.post('/api/panel/hide')
  await expect.poll(async () => (await (await page.request.get('/dev/state')).json()).panelVisible).toBe(false)
})

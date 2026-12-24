import { expect, test, type Page } from '@playwright/test'

test.beforeEach(async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'mixed' } })
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await page.goto('/panel.html')
  await expect(page.locator('.state.is-working')).toBeVisible()
})

test('working moves without changing opacity and is named once in its blue section header', async ({ page }) => {
  const mark = page.locator('.state.is-working')
  await expect(page.locator('.group-title.is-working')).toContainText('Working')
  await expect(page.locator('.group-title.is-working')).toHaveCSS('color', 'rgb(155, 189, 206)')
  await expect(page.locator('.why.is-working')).toHaveCount(0)
  const initial = await mark.locator('.work-traveller').first().evaluate((element) => getComputedStyle(element).transform)
  await expect.poll(() => mark.locator('.work-traveller').first().evaluate((element) => getComputedStyle(element).transform)).not.toBe(initial)
  const opacity = await mark.evaluate((element) => {
    const animations = element.getAnimations({ subtree: true })
    const samples: string[][] = []
    for (const time of [0, 700, 1400, 2800, 4800]) {
      for (const animation of animations) {
        animation.pause()
        animation.currentTime = time
      }
      samples.push([element, ...element.querySelectorAll('*')].map((part) => getComputedStyle(part).opacity))
    }
    return samples
  })
  for (const sample of opacity) expect(sample).toEqual(opacity[0])
})

test('both motion controls leave a still, readable working state', async ({ page }) => {
  const mark = page.locator('.state.is-working')
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await expect.poll(() => mark.evaluate((element) => element.getAnimations({ subtree: true }).length)).toBe(0)
  await expect(page.locator('.group-title.is-working')).toContainText('Working')
  await expect(mark).toBeVisible()

  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await expect.poll(() => mark.evaluate((element) => element.getAnimations({ subtree: true }).length)).toBeGreaterThan(0)
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('switch', { name: 'Animate companion' }).click()
  await expect(page.locator('html')).toHaveAttribute('data-motion', 'off')
  await expect.poll(() => mark.evaluate((element) => element.getAnimations({ subtree: true }).length)).toBe(0)
  await expect(page.locator('.group-title.is-working')).toContainText('Working')
  await expect(mark).toBeVisible()
})

// The page clock time at which the orbit was at zero. It does not move while the orbit runs,
// so how busy the machine is between two reads cannot change it.
const orbitOrigin = async (page: Page) => {
  const cage = page.locator('.work-cage')
  // Wait until the animation has a start time before comparing its timeline.
  await expect.poll(() => cage.evaluate((element) => Number(element.getAnimations()[0]?.currentTime))).toBeGreaterThan(100)
  return cage.evaluate((element) => {
    const animation = element.getAnimations()[0]
    const delay = animation.effect?.getTiming().delay
    if (delay === undefined) throw new Error('the work cage animation has no timing delay to compare')
    return Number(animation.startTime) + delay
  })
}

test('a redraw after animation is switched on again keeps the orbital phase', async ({ page }) => {
  await page.request.post('/dev/appearance', { data: { animate: false } })
  await expect(page.locator('html')).toHaveAttribute('data-motion', 'off')
  await page.request.post('/dev/appearance', { data: { animate: true } })
  const before = await orbitOrigin(page)
  await page.request.post('/dev/arrive')
  await expect(page.locator('.row').filter({ hasText: 'Answer the review comments' })).toBeVisible()
  expect(Math.abs(await orbitOrigin(page) - before)).toBeLessThan(1)
})

test('a redraw keeps the orbital phase, on a mark that stays and on one drawn again', async ({ page }) => {
  const before = await orbitOrigin(page)
  const oldCage = await page.locator('.work-cage').elementHandle()
  await page.request.post('/dev/arrive')
  await expect(page.locator('.row').filter({ hasText: 'Answer the review comments' })).toBeVisible()
  expect(await oldCage?.evaluate((element) => element.isConnected)).toBe(true)
  expect(Math.abs(await orbitOrigin(page) - before)).toBeLessThan(1)

  // Folding the group takes the mark away, so unfolding it draws a new one.
  await page.locator('.group-title.is-working').click()
  await expect(page.locator('.work-cage')).toHaveCount(0)
  await page.locator('.group-title.is-working').click()
  // A restart would move the origin by the whole time between the two draws, at least 100 ms.
  expect(Math.abs(await orbitOrigin(page) - before)).toBeLessThan(1)
})

test('adds one miniature fractal per native working sub-agent, with five plain base dots in each system', async ({ page }) => {
  await page.request.post('/dev/fixture', { data: { name: 'workers' } })
  const working = page.locator('#list').getByRole('listitem', { name: /Build the companion/ })
  await expect(working.locator('.state > .work-system .work-traveller')).toHaveCount(5)
  await expect(working.locator('.work-worker')).toHaveCount(3)
  await expect(working.locator('.work-worker .work-system')).toHaveCount(3)
  await expect(working.locator('.work-worker .work-traveller')).toHaveCount(15)
  await expect(working.locator('.work-worker .work-worker')).toHaveCount(0)
  await expect(working.locator('.work-fractal')).toHaveCount(0)
  await expect(working.locator('.worker-count')).toHaveText('3')
  await expect(working.locator('.worker-count svg')).toHaveCount(1)
  await expect(working.locator('.worker-count')).toHaveAttribute('title', '3 working sub-agents')
  await expect(working.getByRole('img', { name: '3 working sub-agents', exact: true })).toHaveCount(1)
  const waiting = page.locator('#list').getByRole('listitem', { name: /Review the implementation/ })
  await expect(waiting.locator('.work-worker')).toHaveCount(2)
  // Needs you names the wait; the meta line does not repeat it.
  await expect(waiting.locator('.meta')).not.toContainText('Waiting for you')
  const unknown = page.locator('#list').getByRole('listitem', { name: /Activity not available/ })
  await expect(unknown.locator('.work-worker')).toHaveCount(0)
  await expect(unknown.locator('.worker-count')).toHaveCount(0)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await expect.poll(() => working.locator('.state').evaluate((element) => element.getAnimations({ subtree: true }).length)).toBe(0)
  await expect(working.locator('.work-worker')).toHaveCount(3)
})

test('waiting and idle parents keep still dots, with the lock only where the circle counts the wait, while workers keep their own appearance', async ({ page }) => {
  const plainWaiting = await page.locator('.state.is-blocked').evaluate((element) => {
    const style = getComputedStyle(element)
    return { color: style.backgroundColor, width: style.width, shadow: style.boxShadow }
  })
  await page.request.post('/dev/fixture', { data: { name: 'workers' } })
  const working = page.locator('#list').getByRole('listitem', { name: /Build the companion/ })
  const waiting = page.locator('#list').getByRole('listitem', { name: /Review the implementation/ })
  const core = waiting.locator('.state')
  await expect(waiting.locator('.work-worker')).toHaveCount(2)
  await expect(core).toHaveClass('state is-blocked has-lock')
  await expect(core.locator(':scope > svg')).toHaveCount(1)
  await expect(core).toHaveCSS('background-color', plainWaiting.color)
  await expect(core).toHaveCSS('width', plainWaiting.width)
  await expect(core).toHaveCSS('box-shadow', plainWaiting.shadow)
  await expect(core.locator(':scope > .work-system')).toHaveCount(0)
  expect(await core.evaluate((element) => element.getAnimations().length)).toBe(0)

  const workingCore = await working.locator('.state > .work-system').evaluate((element) => getComputedStyle(element, '::before').backgroundImage)
  const satellite = waiting.locator('.work-worker .work-system').first()
  expect(await satellite.evaluate((element) => getComputedStyle(element, '::before').backgroundImage)).toBe(workingCore)
  await expect.poll(() => satellite.evaluate((element) => element.getAnimations({ subtree: true }).length)).toBeGreaterThan(0)

  for (const [name, state] of [
    ['Idle parent with a worker', 'active'],
    ['Codex parent after its turn', 'active'],
    ['Waiting parent already read', 'blocked'],
  ]) {
    const row = page.locator('#list').getByRole('listitem', { name: new RegExp(name) })
    // A wait already read sits under Working: the circle does not count it, so it has no lock.
    await expect(row.locator('.state')).toHaveClass(`state is-${state}`)
    await expect(row.locator('.state > svg')).toHaveCount(0)
    await expect(row.locator('.state > .work-system')).toHaveCount(0)
    await expect(row.locator('.work-worker')).toHaveCount(1)
  }
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await expect.poll(() => core.evaluate((element) => element.getAnimations({ subtree: true }).length)).toBe(0)
  await expect(waiting.locator('.work-worker')).toHaveCount(2)
})

/** Sends the copied text to the first row and says whether a chip flew and whether the banner slid in. */
async function sendAndWatch(page: import('@playwright/test').Page) {
  await page.evaluate(() => {
    const seen = { chip: false }
    ;(window as unknown as { seen: typeof seen }).seen = seen
    new MutationObserver(() => {
      if (document.querySelector('.pick-chip')) seen.chip = true
    }).observe(document.getElementById('card')!, { childList: true })
  })
  await page.keyboard.press('Meta+Shift+KeyV')
  const banner = page.getByRole('region', { name: 'Send the copied text' })
  await expect(banner).toBeVisible()
  const slid = await banner.evaluate((element) => element.classList.contains('is-entering'))
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'))
  await page.keyboard.press('Enter')
  await sent
  await expect(banner).toBeHidden()
  const chip = await page.evaluate(() => (window as unknown as { seen: { chip: boolean } }).seen.chip)
  return { chip, slid }
}

/** Presses the send shortcut on one typable row and says whether the banner named the row and a chip flew. */
async function sendStraightAndWatch(page: import('@playwright/test').Page) {
  await page.request.post('/dev/fixture', { data: { name: 'one-terminal' } })
  await page.goto('/panel.html')
  await expect(page.locator('#list .row').first()).toBeVisible()
  await page.evaluate(() => {
    const seen = { chip: false, named: false }
    ;(window as unknown as { seen: typeof seen }).seen = seen
    new MutationObserver(() => {
      if (document.querySelector('.pick-chip')) seen.chip = true
      if (document.getElementById('pick-title')?.textContent === 'Sending to Plan the sync dry run') seen.named = true
    }).observe(document.getElementById('card')!, { childList: true, subtree: true, characterData: true })
  })
  const sent = page.waitForRequest((request) => request.url().endsWith('/api/send'))
  await page.request.post('/dev/send-shortcut')
  expect((await sent).postDataJSON()).toMatchObject({ tool: 'claude', id: 'active-2' })
  await expect(page.getByRole('region', { name: 'Send the copied text' })).toBeHidden()
  return page.evaluate(() => (window as unknown as { seen: { chip: boolean; named: boolean } }).seen)
}

test('a straight send names the row and flies the chip into it, and with reduced motion it sends at once', async ({ page }) => {
  expect(await sendStraightAndWatch(page)).toEqual({ chip: true, named: true })

  await page.emulateMedia({ reducedMotion: 'reduce' })
  expect((await sendStraightAndWatch(page)).chip).toBe(false)
})

test('sending flies a chip into the picked row, and with animation off nothing moves', async ({ page }) => {
  expect(await sendAndWatch(page)).toEqual({ chip: true, slid: true })
  await expect(page.locator('.pick-chip')).toHaveCount(0)

  await page.goto('/panel.html')
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await expect(page.locator('.state.is-working')).toBeVisible()
  expect(await sendAndWatch(page)).toEqual({ chip: false, slid: false })
})

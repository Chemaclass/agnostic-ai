import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { findingDetails, openApp, saveScreenshot } from '../helpers'
import { itemEntryId } from '../../src/model/identity'
import type { ItemFinding, SectionItem } from '../../src/contract'

const fixture = JSON.parse(readFileSync(new URL('../../src/fixtures/overview.mock.json', import.meta.url), 'utf8'))

type Overview = typeof fixture
// The rail row names the counts first, then the status word.
const healthRow = (page: Page, summary: string) => page.locator('.sidenav').getByRole('link', { name: new RegExp(`^Setup health: ${summary}[, ]`) })
const section = (data: Overview, id: string) => data.sections.find((s: { id: string }) => s.id === id)

// One lint error on a hook and three doctor warnings on skills; the fixture's own finding is removed.
function scenario() {
  const data = structuredClone(fixture)
  for (const s of data.sections) {
    s.findings = []
    for (const item of s.items) item.findings = []
  }
  const hook: SectionItem = { kind: 'hook', name: 'prepare', label: 'Prepare session', description: '', path: '.agnostic-ai/hooks/prepare.yaml', layer: 'project', group: 'session-start', values: [], findings: [] }
  hook.findings = [{ source: 'lint', code: 'LINT001', severity: 'error', message: 'The hook has no command.', path: hook.path, fix: 'Add a command.' }]
  const lifecycle = section(data, 'lifecycle')
  lifecycle.items = [hook]
  lifecycle.kinds[0].count = 1
  const context = section(data, 'context')
  for (const name of ['review', 'deploy', 'docs']) {
    const finding: ItemFinding = { source: 'doctor', severity: 'warning', message: `Skill ${name} is not synced.`, path: `.agnostic-ai/skills/${name}/SKILL.md` }
    context.items.push({ kind: 'skill', name, label: name, description: '', path: `.agnostic-ai/skills/${name}/SKILL.md`, layer: 'project', values: [], findings: [finding] })
  }
  return { data, hook }
}

async function serve(page: Page, data: Overview) {
  await page.route('**/api/views/overview', (route) => route.fulfill({ json: data }))
}

test.describe('setup health', () => {
  test('counts findings in the rail, lists them by severity, and drops a fixed one after a recheck', async ({ page }) => {
    const { data, hook } = scenario()
    await serve(page, data)
    await page.goto('/?view=settings')
    const badge = healthRow(page, '1 to fix, 3 worth a look')
    await expect(badge).toHaveAccessibleName('Setup health: 1 to fix, 3 worth a look, 12 you could add Needs attention')
    await expect(badge.locator('.nav-dot')).toHaveClass(/is-error/)
    await badge.click()
    await expect(page).toHaveURL(/[?&]view=health(&|$)/)
    await expect(page.getByRole('heading', { level: 1, name: 'Setup health' })).toBeFocused()
    await expect(page.locator('.page-verdict')).toHaveText('1 thing needs a fix, and 3 more are worth a look.')
    await expect(page.locator('.page-facts')).toContainText('Checked just now')
    await expect(page.locator('.page-facts')).toContainText('12 features you could add')
    await expect(page.locator('.page-facts').getByRole('link', { name: /^Documentation for/ })).toBeVisible()
    await expect(badge).toHaveAttribute('aria-current', 'page')

    const errors = page.locator('.health-group', { has: page.getByRole('heading', { name: 'Fix first 1' }) })
    const warnings = page.locator('.health-group', { has: page.getByRole('heading', { name: 'Worth a look 3' }) })
    await expect(errors.locator('.finding')).toHaveCount(1)
    await expect(warnings.locator('.finding')).toHaveCount(3)
    await expect(warnings.locator('.finding-label').first()).toHaveText('Worth a look · Context')
    const finding = errors.locator('.finding', { hasText: 'LINT001' })
    await expect(finding.getByRole('button', { name: 'Copy prompt' })).toBeVisible()
    await expect(finding.locator('.finding-label')).toHaveText('Needs a fix · Lifecycle')
    await expect(finding.getByRole('button', { name: /^Recheck / })).toBeHidden()
    await expect(finding.getByRole('link', { name: /^Open / })).toBeHidden()
    const details = await findingDetails(finding)
    await expect(details.getByRole('button', { name: /^Recheck / })).toBeVisible()
    await expect(details.getByRole('button', { name: /^Copy path of / })).toBeVisible()
    await saveScreenshot(page, 'setup-health.png', { fullPage: true })

    await errors.getByRole('link', { name: 'Prepare session' }).click()
    await expect(page).toHaveURL(/view=lifecycle/)
    await expect(page.locator(`[data-entry="${itemEntryId(hook)}"]`)).toBeFocused()
    await page.goBack()
    await expect(page).toHaveURL(/view=health/)

    hook.findings = []
    await (await findingDetails(page.locator('.health-group .finding', { hasText: 'LINT001' }))).getByRole('button', { name: /^Recheck / }).click()
    const feedback = page.locator('.finding-rechecked')
    await expect(feedback).toHaveCount(1)
    await expect(feedback).toContainText('This finding no longer appears.')
    await expect(healthRow(page, '3 worth a look')).toBeVisible()
  })

  test('names each finding in its copy, details, and recheck actions', async ({ page }) => {
    await serve(page, scenario().data)
    await page.goto('/?view=health')
    for (const title of ['Skill review is not synced.', 'Skill deploy is not synced.']) {
      await expect(page.getByRole('button', { name: `Copy prompt for ${title}`, exact: true })).toBeVisible()
      await page.getByRole('button', { name: `Details for ${title}`, exact: true }).click()
      await expect(page.getByRole('button', { name: `Recheck ${title}`, exact: true })).toBeVisible()
    }
    await expect(page.getByRole('button', { name: 'Copy all fixes for 4 findings', exact: true })).toHaveText('Copy all fixes')
  })

  test('rechecks every section at once and says how many findings remain', async ({ page }) => {
    const { data, hook } = scenario()
    let loads = 0
    await page.route('**/api/views/overview', (route) => {
      loads++
      return route.fulfill({ json: data })
    })
    await page.goto('/?view=health')
    const recheckAll = page.locator('.page-facts').getByRole('button', { name: 'Recheck', exact: true })
    await expect(recheckAll).toBeVisible()
    const before = loads
    hook.findings = []
    await recheckAll.click()
    const result = page.locator('.health-recheck-result')
    await expect(result).toHaveText('Rechecked every finding. 1 finding no longer appears. 3 findings remain.')
    await expect(result.locator('.banner')).toHaveClass(/banner-warning/)
    expect(loads - before).toBe(1)
    await expect(page.locator('.health-group .finding', { hasText: 'LINT001' })).toHaveCount(0)
    await expect(healthRow(page, '3 worth a look')).toBeVisible()
  })

  test('says the last check failed when a recheck cannot refresh', async ({ page }) => {
    const { data } = scenario()
    let fail = false
    await page.route('**/api/views/overview', (route) => (fail ? route.fulfill({ status: 500, body: 'boom' }) : route.fulfill({ json: data })))
    await page.goto('/?view=health')
    await expect(page.locator('.page-facts')).toContainText('Checked just now')
    fail = true
    await page.locator('.page-facts').getByRole('button', { name: 'Recheck', exact: true }).click()
    const result = page.locator('.health-recheck-result')
    await expect(result.locator('.banner-error')).toContainText('The recheck did not finish')
    await expect(result).not.toHaveAttribute('role', 'status')
    await expect(page.locator('.page-facts')).toContainText('Last check failed; showing earlier results')
    await expect(page.locator('.page-facts')).not.toContainText('Checked just now')
  })

  test('shows one recheck result when an item has an error and a warning', async ({ page }) => {
    const { data, hook } = scenario()
    const warning: ItemFinding = { source: 'lint', code: 'LINT002', severity: 'warning', message: 'The hook has no timeout.', path: hook.path }
    section(data, 'lifecycle').items[0].findings.push(warning)
    await serve(page, data)
    await page.goto('/?view=health')
    await expect(healthRow(page, '1 to fix, 4 worth a look')).toBeVisible()
    section(data, 'lifecycle').items[0].findings = [warning]
    await (await findingDetails(page.locator('.finding', { hasText: 'LINT001' }))).getByRole('button', { name: /^Recheck / }).click()
    await expect(page.locator('.finding-rechecked')).toHaveCount(1)
    await expect(page.locator('.health-group', { has: page.getByRole('heading', { name: /^Fix first/ }) }).locator('.finding-rechecked')).toHaveCount(1)
    await expect(page.locator('.finding', { hasText: 'LINT002' })).toHaveCount(1)
    await expect(healthRow(page, '4 worth a look')).toBeVisible()
  })

  test('copies one prompt for every finding, errors first', async ({ page, context }) => {
    const { data } = scenario()
    await serve(page, data)
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await page.goto('/?view=health')
    await page.getByRole('button', { name: 'Copy all fixes for 4 findings' }).click()
    const prompt = await page.evaluate(() => navigator.clipboard.readText())
    expect(prompt).toMatch(/^Fix these 4 agnostic-ai findings/)
    expect(prompt.indexOf('1. Lifecycle: Prepare session')).toBeLessThan(prompt.indexOf('2. Context: review'))
  })

  test('copies one prompt for the picked findings and suggestions, errors first', async ({ page, context }) => {
    const { data } = scenario()
    await serve(page, data)
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await page.goto('/?view=health')
    const tray = page.getByRole('region', { name: 'Picked for one prompt' })
    await expect(tray).toBeHidden()

    const gaps = page.getByRole('region', { name: /^You could add/ })
    await gaps.getByRole('checkbox', { name: 'Add to prompt: Commands' }).check()
    await gaps.getByRole('checkbox', { name: 'Add to prompt: Skills' }).focus()
    await page.keyboard.press('Space')
    await expect(gaps.getByRole('checkbox', { name: 'Add to prompt: Skills' })).toBeChecked()
    await page.locator('.finding-error').getByRole('checkbox', { name: /^Add to prompt: / }).check()
    await expect(tray).toBeVisible()
    await expect(tray).toContainText('3 selected')
    await expect(page.getByRole('status').filter({ hasText: /^3 selected$/ })).toHaveCount(1)

    await tray.getByRole('button', { name: 'Copy prompt' }).click()
    await expect(tray.getByRole('button', { name: 'Copied' })).toBeVisible()
    const prompt = await page.evaluate(() => navigator.clipboard.readText())
    expect(prompt).toMatch(/^Work through these 3 agnostic-ai items in the project or user setup, errors first, then suggestions:/)
    expect(prompt.indexOf('1. Lifecycle: Prepare session')).toBeGreaterThan(0)
    expect(prompt.indexOf('1. Lifecycle: Prepare session')).toBeLessThan(prompt.indexOf('2. Context: Skills'))
    expect(prompt.indexOf('2. Context: Skills')).toBeLessThan(prompt.indexOf('3. Context: Commands'))
    expect(prompt).not.toContain('Skill review is not synced.')
    expect(prompt.match(/canonical specs, not generated files/g)).toHaveLength(1)

    await tray.getByRole('button', { name: 'Clear' }).click()
    await expect(tray).toBeHidden()
    await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0)
  })

  test('links a section finding to its folded list', async ({ page }) => {
    const { data } = scenario()
    section(data, 'settings').findings = [{ source: 'doctor', severity: 'warning', message: 'The configuration file is old.' }]
    await serve(page, data)
    await page.goto('/?view=health')
    const place = page.locator('.health-place', { hasText: 'The configuration file is old.' })
    await expect(place.locator('.health-place-name')).toHaveCount(0)
    await place.locator('.finding-label').getByRole('link', { name: 'Settings' }).click()
    await expect(page).toHaveURL(/view=settings/)
    await expect(page.locator('.finding', { hasText: 'The configuration file is old.' })).toBeFocused()
  })

  test('says when there is nothing to fix', async ({ page }) => {
    const { data } = scenario()
    section(data, 'lifecycle').items[0].findings = []
    for (const item of section(data, 'context').items) item.findings = []
    await serve(page, data)
    await page.goto('/?view=health')
    const badge = healthRow(page, 'Nothing to fix')
    await expect(badge).toHaveAccessibleName(/ All clear$/)
    await expect(badge.locator('.nav-dot')).toHaveClass(/is-clean/)
    await expect(page.locator('.page-verdict')).toHaveText('Nothing needs a fix.')
    await expect(page.locator('.health-group')).toHaveCount(0)
    await expect(page.getByRole('button', { name: /^Copy all fixes/ })).toHaveCount(0)
  })

  test('works from data with no server, without Recheck', async ({ page }) => {
    await openApp(page, '?view=health&mock=1')
    await expect(healthRow(page, '1 worth a look')).toBeVisible()
    const finding = page.locator('.health-group .finding', { hasText: 'LINT038' })
    await expect(finding).toBeVisible()
    const details = await findingDetails(finding)
    await expect(details.getByRole('button', { name: /^Copy path of / })).toBeVisible()
    await expect(details.getByRole('button', { name: 'Recheck' })).toHaveCount(0)
    await expect(finding.locator('.finding-recheck-result')).toHaveCount(0)
    await expect(page.locator('.page-facts').getByRole('button', { name: 'Recheck' })).toHaveCount(0)
    await expect(page.locator('.page-facts')).toContainText('From a saved snapshot')
    await expect(page.locator('.health-track-bar')).toHaveCount(14)
    await expect(page.locator('.health-track-bar.is-on')).toHaveCount(2)
    await expect(page.locator('.health-track')).toContainText('2 of 14 features your tools support are in use')
    await expect(page.locator('.page > .banner-info')).toContainText('Opening files, rechecks and switches need agnostic-ai view.')
    await expect(page.getByRole('button', { name: /^Copy (the|one) fix prompt/ })).toHaveCount(0)
  })

  test('leaves a recheck result from this page off the section page', async ({ page }) => {
    const { data, hook } = scenario()
    await serve(page, data)
    await page.goto('/?view=health')
    const recheck = (await findingDetails(page.locator('.finding', { hasText: 'LINT001' }))).getByRole('button', { name: /^Recheck / })
    await expect(recheck).toBeVisible()
    hook.findings = []
    await recheck.click()
    await expect(page.locator('.finding-rechecked')).toContainText('This finding no longer appears.')
    await page.locator('.health-group .finding-rechecked').locator('xpath=ancestor::div[contains(@class,"health-place")]').getByRole('link', { name: 'Prepare session' }).click()
    await expect(page).toHaveURL(/view=lifecycle/)
    await expect(page.locator(`[data-entry="${itemEntryId(hook)}"]`)).toBeFocused()
    await expect(page.locator('.finding-rechecked')).toHaveCount(0)
    await expect(page.locator('.section-warnings[open]')).toHaveCount(0)
  })

  test('keeps the badge compact on phones', async ({ page }) => {
    const { data } = scenario()
    await serve(page, data)
    for (const width of [320, 390]) {
      await page.setViewportSize({ width, height: 844 })
      await page.goto('/?view=health')
      const badge = page.locator('.topbar').getByRole('link', { name: 'Setup health: 1 error, 3 warnings', exact: true })
      await expect(badge).toBeInViewport({ ratio: 1 })
      expect((await badge.boundingBox())!.height).toBeGreaterThanOrEqual(44)
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
      await expect(badge).toHaveText(/^\s*1E\s*3W\s*$/, { useInnerText: true })
    }
    await page.locator('.topbar').getByRole('link', { name: /^Setup health/ }).click()
    const current = page.locator('.health-badge[aria-current="page"]')
    expect(await current.evaluate((element) => getComputedStyle(element).borderColor)).toBe(await current.evaluate((element) => getComputedStyle(element).color))
  })

  test('counts a user setup finding and lists it as User setup', async ({ page }) => {
    const { data } = scenario()
    const settings = section(data, 'settings')
    settings.findings = [{ source: 'lint', code: 'LINT007', severity: 'warn', message: 'Unknown key modl.', path: 'agents/helper.md', openPath: '/home/u/.agnostic-ai/agents/helper.md', layer: 'user' }]
    await serve(page, data)
    await page.goto('/?view=health')
    await expect(healthRow(page, '1 to fix, 4 worth a look')).toBeVisible()
    const warnings = page.locator('.health-group', { has: page.getByRole('heading', { name: 'Worth a look 4' }) })
    const place = warnings.locator('.health-place', { has: page.locator('.health-place-name', { hasText: /^User setup$/ }) })
    await expect(place.locator('.finding')).toHaveCount(1)
    await expect(place.locator('.finding .badge', { hasText: 'user' })).toBeVisible()
    await place.getByText('Details', { exact: true }).click()
    await expect(place.locator('textarea')).toHaveValue(/Source: \/home\/u\/\.agnostic-ai\/agents\/helper\.md/)
  })

  test('lists what the enabled tools could get below the findings, without counting it', async ({ page, context }) => {
    const data = structuredClone(fixture)
    for (const s of data.sections) {
      s.findings = []
      for (const item of s.items) item.findings = []
    }
    const fix = 'This agnostic-ai project has no skills, and claude, codex support them.'
    data.health = { gaps: [{ id: 'kind:skill', section: 'context', label: 'Skills', supported: ['claude', 'codex'], missing: 'no skill yet', fix }], improvements: { applied: 8, total: 9 } }
    await serve(page, data)
    await page.goto('/?view=health')
    await expect(healthRow(page, 'Nothing to fix, 1 you could add')).toBeVisible()
    await expect(page.locator('.health-track')).toContainText('8 of 9 features your tools support are in use')
    await expect(page.locator('.page-facts')).toContainText('1 feature you could add')
    await expect(page.locator('.page-facts')).not.toContainText('No findings')
    const gaps = page.getByRole('region', { name: /^You could add/ })
    await expect(gaps.getByRole('listitem')).toHaveCount(1)
    const gap = gaps.getByRole('listitem').first()
    await expect(gap.locator('.health-gap-name')).toHaveText('Skills')
    await expect(gap.locator('.health-gap-text')).toContainText('No skill yet. 2 of your tools can use one.')
    await expect(gap.locator('.health-gap-text .sr-only')).toHaveText('Supported by Claude Code and Codex.')
    await expect(gap.getByRole('button', { name: 'Copy prompt for Skills' })).toHaveText('Copy prompt')
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await gap.getByRole('button', { name: 'Copy prompt for Skills' }).click()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(fix)
    await gap.getByRole('link', { name: 'Skills' }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Context' })).toBeVisible()
  })

  test('shows the suggestion Copy prompt on hover, and behind a menu on phones after the first four', async ({ page }) => {
    const { data } = scenario()
    await serve(page, data)
    await page.goto('/?view=health')
    const gaps = page.getByRole('region', { name: /^You could add/ })
    const row = gaps.getByRole('listitem').filter({ hasText: 'Session start' })
    await expect(row.locator('.health-gap-text')).toHaveText(/^No hook yet\. \d+ of your tools can run one\./)
    const copy = row.getByRole('button', { name: 'Copy prompt for Session start' })
    await expect(copy).toHaveCSS('opacity', '0')
    await row.hover()
    await expect(copy).toHaveCSS('opacity', '1')

    await page.setViewportSize({ width: 390, height: 844 })
    const total = data.health.gaps.length
    await expect(gaps.locator('.health-gap:visible')).toHaveCount(4)
    await gaps.getByRole('button', { name: `Show ${total - 4} more` }).click()
    await expect(gaps.locator('.health-gap:visible')).toHaveCount(total)
    await expect(gaps.getByRole('listitem').nth(4).getByRole('checkbox')).toBeFocused()
    const first = gaps.getByRole('listitem').first()
    await first.getByRole('button', { name: /^More actions for / }).click()
    await expect(first.getByRole('button', { name: /^Copy prompt for / })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  })

  test('says every feature is in use and lists none', async ({ page }) => {
    const data = structuredClone(fixture)
    data.health = { gaps: [], improvements: { applied: 9, total: 9 } }
    await serve(page, data)
    await page.goto('/?view=health')
    await expect(page.locator('.health-track')).toContainText('All 9 features your tools support are in use')
    await expect(page.locator('.health-track-bar:not(.is-on)')).toHaveCount(0)
    await expect(page.getByRole('region', { name: /^You could add/ })).toHaveCount(0)
  })

  test('keeps the exact counts but no bars for an oversized feature total', async ({ page }) => {
    const data = structuredClone(fixture)
    data.health = { gaps: [], improvements: { applied: 1, total: 4294967296 } }
    await serve(page, data)
    await page.goto('/?view=health')
    await expect(page.locator('.health-track')).toContainText('1 of 4294967296 features your tools support are in use')
    await expect(page.locator('.health-track-bar')).toHaveCount(0)
  })

  test('hides the feature track without improvements data', async ({ page }) => {
    const data = structuredClone(fixture)
    data.health = { gaps: [] }
    await serve(page, data)
    await page.goto('/?view=health')
    await expect(page.locator('.page-verdict')).toBeVisible()
    await expect(page.locator('.health-track')).toHaveCount(0)
  })
})


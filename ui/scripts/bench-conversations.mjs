// Times typing in the Conversations search with generated chats, most of them archived.
//   npm run build && node scripts/bench-conversations.mjs [sizes, by default 50 300 1000]
import { chromium } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { preview } from 'vite'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const sizes = process.argv.length > 2 ? process.argv.slice(2).map(Number) : [50, 300, 1000]
const now = Date.now()
const quarterHour = 15 * 60_000
const words = 'fix build review release parser schema index login cache sync hooks tokens panel editor'.split(' ')
const tools = [['claude', 'cli'], ['codex', 'cli'], ['cursor', 'ide']]

function stateOf(at, size) {
  if (at < 8) return at < 4 ? 'blocked' : 'unread'
  if (at < 14) return 'working'
  return at < 14 + Math.min(40, size / 5) ? 'active' : 'dormant'
}

function chat(at, size) {
  const [tool, app] = tools[at % tools.length]
  const word = words[at % words.length]
  return {
    tool, app, id: `row-${at}`, state: stateOf(at, size), title: `${word} the build ${at}`,
    folder: `/work/project-${at % 23}`, branch: `feat/${word}-${at}`, model: 'claude-opus-5-5', effort: 'high',
    updatedAt: new Date(now - at * quarterHour).toISOString(), live: at < 60,
    prompt: 'Run the suite again and tell me which tests still fail.', reply: 'Two specs still fail.',
    open: { kind: 'terminal', label: 'Open in Terminal', command: `claude --resume row-${at}` },
  }
}

const listOf = (size) => ({
  schemaVersion: 'conversations/v1', needsYou: 8, generatedAt: new Date(now).toISOString(),
  from: new Date(now - size * quarterHour).toISOString(), to: new Date(now).toISOString(),
  tools: tools.map(([tool]) => ({ tool, label: tool, found: true, count: size, shown: size })),
  conversations: Array.from({ length: size }, (_, at) => chat(at, size)),
})

/** One key, from the input event until the browser has painted. */
const pressKey = (key) => new Promise((done) => {
  const field = document.activeElement
  const started = performance.now()
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(field, field.value + key)
  field.dispatchEvent(new Event('input', { bubbles: true }))
  requestAnimationFrame(() => setTimeout(() => done(performance.now() - started)))
})

const overview = JSON.parse(readFileSync(resolve(root, 'src/fixtures/overview.mock.json'), 'utf8'))
const server = await preview({ root, logLevel: 'error', preview: { host: '127.0.0.1', port: Number(process.env.PORT ?? 5198), strictPort: true } })
const browser = await chromium.launch({ executablePath: process.env.E2E_CHROMIUM_PATH })
try {
  for (const size of sizes) {
    const page = await browser.newPage({ viewport: { width: 1280, height: 900 } })
    const list = listOf(size)
    await page.route('**/api/**', (route) => {
      const url = route.request().url()
      if (url.includes('/views/conversations')) return route.fulfill({ json: list })
      return url.includes('/views/overview') ? route.fulfill({ json: overview }) : route.fulfill({ json: { version: 'bench' } })
    })
    await page.goto(server.resolvedUrls.local[0])
    await page.locator('.conversation-list').first().waitFor()
    await page.getByRole('searchbox', { name: 'Search conversations' }).focus()
    const times = []
    for (const key of 'release the build') {
      times.push(await page.evaluate(pressKey, key))
      await page.waitForTimeout(30)
    }
    times.sort((a, b) => a - b)
    const elements = await page.evaluate(() => document.querySelectorAll('*').length)
    console.log(`${size} chats: ${times[times.length >> 1].toFixed(1)} ms per key (slowest ${times.at(-1).toFixed(1)} ms), ${elements} page elements`)
    await page.close()
  }
} finally {
  await browser.close()
  await server.close()
}

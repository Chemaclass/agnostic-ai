import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const css = readFileSync(new URL('../frontend/tokens.css', import.meta.url), 'utf8')
const token = (name) => css.match(new RegExp(name + ': ([^;]+);'))[1]
const rgb = (hex) => hex.slice(1).match(/../g).map((channel) => parseInt(channel, 16))
const blend = (front, alpha, back) => back.map((channel, i) => front[i] * alpha + channel * (1 - alpha))

function luminance(color) {
  const [r, g, b] = color.map((channel) => {
    const s = channel / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

test('small gray text has at least 4.5:1 contrast on the card and the selected row', () => {
  const ink = rgb(token('--ink'))
  const paper = rgb(token('--paper'))
  const faint = token('--paper-faint').slice(5, -1).split(',').map(Number)
  const selected = Number(token('--row-lit').match(/var\(--paper\) (\d+)%/)[1]) / 100
  for (const background of [ink, blend(paper, selected, ink)]) {
    const ratio = (luminance(blend(faint, faint[3], background)) + 0.05) / (luminance(background) + 0.05)
    assert.ok(ratio >= 4.5, 'gray text contrast was ' + ratio.toFixed(2) + ':1')
  }
})

import { Events } from '/wails/runtime.js'

const region = document.getElementById('spoken')

/** How long a sentence stays in the page: long enough to be read, and gone before someone walks over it. */
const STAYS_MS = 10_000

// The shell sends a sentence where the system reads none for an app. Every page gets it, and the one in front takes it.
Events.On('spoken', ({ data: { sentence, page } }) => {
  if (page !== region.dataset.page) return
  const line = document.createElement('p')
  // NVDA skips a live region outside the program in front, but takes an alert from a window that stays on top.
  line.setAttribute('role', 'alert')
  line.textContent = sentence
  region.append(line)
  setTimeout(() => line.remove(), STAYS_MS)
})

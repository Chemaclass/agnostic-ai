import { Events, System } from '/wails/runtime.js'
import { CallError, readInbox, readKeptShells, togglePanel } from '/api.js'
import { circleLabelOf, isDrag, keptViewOf, waitingOf } from '/model.js'
// Waits for the person's animation choice, so a still circle never starts spinning.
import '/motion.js'

const bubble = document.getElementById('bubble')
const badge = document.getElementById('badge')
const badgeCount = document.getElementById('count')
let shownCount = 0
/** The last list read, so a kept shell's wake time can count it again with no new read. */
let lastReply
/** The stuck shells the person kept running; the panel's choice, so the circle counts what the list shows. */
let keptShells = []

function badgeText(count) {
  return count > 99 ? '99+' : String(count)
}

function show(reply) {
  lastReply = reply
  const { note } = reply
  const view = keptViewOf(reply.view, keptShells, Date.now())
  // The rows the list shows under Needs you with no search and place All, so the badge never counts a row it hides.
  const waiting = waitingOf(view)
  const count = waiting.blocked + waiting.unread
  const working = view.conversations.some((conversation) => conversation.state === 'working')
  bubble.classList.toggle('is-working', working)
  const troubled = Boolean(view.marksNote || note)
  bubble.classList.toggle('is-troubled', troubled)
  bubble.classList.toggle('is-idle', count === 0 && !troubled)
  bubble.setAttribute('aria-label', circleLabelOf(waiting))
  badge.hidden = count === 0
  badge.classList.toggle('is-blocked', waiting.blocked > 0)
  badge.classList.toggle('is-terminal', waiting.icon === 'terminal')
  badgeCount.textContent = badgeText(waiting.blocked || waiting.unread)
  if (count > shownCount && document.documentElement.dataset.motion !== 'off') {
    // Restart the pop, so each new arrival is noticed.
    badge.classList.remove('is-new')
    void badge.offsetWidth
    badge.classList.add('is-new')
  }
  shownCount = count
}

// A pop left over would play again when animation is turned back on.
badge.addEventListener('animationend', () => badge.classList.remove('is-new'))
document.addEventListener('motion', () => {
  if (document.documentElement.dataset.motion === 'off') badge.classList.remove('is-new')
  // The pointer may leave while the circle is off the screen, unreported.
  if (document.documentElement.dataset.presence === 'hidden') bubble.classList.remove('is-hovered')
})

/** No list could be read: an old count would be a guess, so none shows. */
function showTrouble(message) {
  lastReply = undefined
  bubble.classList.remove('is-working')
  bubble.classList.add('is-troubled')
  bubble.classList.remove('is-idle')
  bubble.setAttribute('aria-label', 'Conversations: ' + message)
  badge.hidden = true
  shownCount = 0
}

async function refresh() {
  let reply
  try {
    reply = await readInbox('')
  } catch (error) {
    if (!(error instanceof CallError)) throw error
    showTrouble(error.message)
    return
  }
  show(reply)
}

// A press becomes a drag once the pointer has travelled; until then it is a
// click. While the window system drags the window it keeps the mouse, so the
// release may never reach this page: the next press starts over.
const press = {
  /** Where the primary button went down; undefined when it is up or the drag began. */
  at: undefined,
  dragged: false,
}

// Ctrl+click on a Mac opens the menu; its release goes to the menu, not here.
bubble.addEventListener('mousedown', (event) => {
  if (event.button !== 0 || event.ctrlKey) return
  press.at = { x: event.screenX, y: event.screenY }
  press.dragged = false
})

window.addEventListener('mousemove', (event) => {
  if (!press.at) return
  if (!isDrag(press.at, { x: event.screenX, y: event.screenY })) return
  press.at = undefined
  press.dragged = true
  System.invoke('wails:drag')
})

window.addEventListener('mouseup', () => {
  press.at = undefined
})

window.addEventListener('contextmenu', () => {
  press.at = undefined
})

bubble.addEventListener('click', (event) => {
  // Only a mouse click can end a drag: keys and screen readers send detail 0 and no mousedown.
  if ((press.dragged && event.detail > 0) || event.ctrlKey) return
  // A working click reads the list again, since the shell sends no new one while it is unchanged.
  // While a row waits, the list opens on it.
  togglePanel(shownCount > 0).then(refresh, (error) => {
    if (!(error instanceof CallError)) throw error
    showTrouble(error.message)
  })
})
// The shell reports the pointer while another app is in front, where :hover may not fire.
Events.On('pointer', (event) => bubble.classList.toggle('is-hovered', event.data === true))
Events.On('inbox', refresh)
Events.On('kept-shells', (event) => {
  keptShells = event.data ?? []
  if (lastReply) show(lastReply)
})
setInterval(() => {
  if (lastReply) show(lastReply)
}, 30 * 1000)
readKeptShells().then(({ shells }) => {
  keptShells = shells
}, () => {}).finally(refresh)

/**
 * Redraws the list in place: `panel.js` builds it anew, and the list on screen takes over what changed. What did not
 * change keeps its element, so a screen reader, the keys, a text selection and a press stay where they are.
 */

/** The handlers a kept element takes over. The list sets them as properties, because a listener cannot be read back. */
const HANDLERS = ['onclick', 'oncontextmenu', 'oninput', 'onkeydown', 'onblur']

/** Tells a node from its siblings, so an element never turns into another chat's row, another button or another request. */
function partOf(node) {
  if (node.nodeType !== Node.ELEMENT_NODE) return node.nodeName
  return node.id || node.dataset.part || node.dataset.control || node.localName + '.' + (node.classList[0] ?? '')
}

function takeOver(kept, next) {
  if (kept.nodeType !== Node.ELEMENT_NODE) {
    if (kept.data !== next.data) kept.data = next.data
    return
  }
  for (const { name } of [...kept.attributes]) {
    if (!next.hasAttribute(name)) kept.removeAttribute(name)
  }
  for (const { name, value } of next.attributes) {
    if (kept.getAttribute(name) !== value) kept.setAttribute(name, value)
  }
  for (const handler of HANDLERS) kept[handler] = next[handler]
  redraw(kept, next)
}

/** Makes the content of `shown` read like the content of `next`, which is used up. */
export function redraw(shown, next) {
  const left = new Map()
  for (const node of shown.childNodes) {
    const part = partOf(node)
    if (left.has(part)) left.get(part).push(node)
    else left.set(part, [node])
  }
  const nodes = [...next.childNodes].map((node) => {
    const kept = left.get(partOf(node))?.shift()
    if (kept) takeOver(kept, node)
    return kept ?? node
  })
  for (const gone of [...left.values()].flat()) gone.remove()
  let at = shown.firstChild
  for (const node of nodes) {
    // One that moved down steps aside, so those it passed keep their place on the page.
    if (at && at !== node && at.nextSibling === node) {
      at.remove()
      at = node
    }
    if (at === node) at = at.nextSibling
    else shown.insertBefore(node, at)
  }
}

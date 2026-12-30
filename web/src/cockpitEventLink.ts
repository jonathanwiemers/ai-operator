// showEventCard is the end of an #event-<id> link (R4 of "Desk: a
// notification click opens the event it is about"): once the step holding
// the event is open, it scrolls the card (id anchor) into view, focuses it
// and highlights it for highlightMs, waiting up to frames animation frames
// for the card to render. Like an #issue-<iid> link's feed (followIntoView),
// the card stays in view while the Cockpit around it changes size.

const highlightMs = 2000
const userInput = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const
let highlight: ReturnType<typeof setTimeout> | undefined
let stopKeeping: (() => void) | undefined

export function stopEventCard() {
  stopKeeping?.()
}

export function showEventCard(anchor: string, frames = 10) {
  const card = document.getElementById(anchor)
  if (!card) {
    if (frames > 0) requestAnimationFrame(() => showEventCard(anchor, frames - 1))
    return
  }
  card.focus({ preventScroll: true })
  clearTimeout(highlight)
  document.querySelector('.event-highlight')?.classList.remove('event-highlight')
  card.classList.add('event-highlight')
  highlight = setTimeout(() => card.classList.remove('event-highlight'), highlightMs)
  followIntoView(card, 'center')
}

// followIntoView scrolls el into view and keeps it there whenever the
// Cockpit around it changes size (the pinned cards above load on their own
// and may push it out of view, on the ?open= landing of a phone too), until
// the user scrolls, taps or types, or stopEventCard.
export function followIntoView(el: HTMLElement, block: ScrollLogicalPosition) {
  stopKeeping?.()
  el.scrollIntoView({ block })
  const cockpit = el.closest('[data-cockpit]')
  if (!cockpit) return
  // The first call counts too: the cards above may have loaded since the scroll,
  // and then it already reports their size.
  const observer = new ResizeObserver(() => {
    if (el.isConnected) el.scrollIntoView({ block })
  })
  observer.observe(cockpit)
  const stop = () => {
    observer.disconnect()
    for (const t of userInput) window.removeEventListener(t, stop, true)
    stopKeeping = undefined
  }
  for (const t of userInput) window.addEventListener(t, stop, { capture: true, passive: true })
  stopKeeping = stop
}

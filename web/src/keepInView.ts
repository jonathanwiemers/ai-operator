import { nextTick } from 'vue'

// scroller is the element that scrolls the page around el: the nearest
// ancestor with a scrollable overflow (<main> from the tablet width up), else
// the document (a phone).
function scroller(el: HTMLElement): Element {
  for (let p = el.parentElement; p; p = p.parentElement) {
    const o = getComputedStyle(p).overflowY
    if ((o === 'auto' || o === 'scroll') && p.scrollHeight > p.clientHeight) return p
  }
  return document.scrollingElement ?? document.documentElement
}

// growAbove runs grow, which adds content above el's last line, and then
// scrolls the page by what it added, so the lines in view stay where they were.
export async function growAbove(el: HTMLElement | null | undefined, grow: () => void): Promise<void> {
  // The browser's own scroll anchoring must not also move the page, or the
  // adjustment below counts twice.
  if (el) el.style.overflowAnchor = 'none'
  const bottom = el?.getBoundingClientRect().bottom ?? 0
  grow()
  await nextTick()
  if (!el) return
  const moved = el.getBoundingClientRect().bottom - bottom
  if (moved) scroller(el).scrollBy(0, moved)
}

// keepRows holds the page and the focus still while an update moves rows of
// list. Call it before the DOM changes. moves names the rows that change their
// place or go; of the others the focused one, else the one that shows most,
// stays where it is on the screen.
// A node that moves loses its focus, so it gets it back, or the row's first
// control when the focused one is gone.
export async function keepRows(list: HTMLElement, moves: (row: HTMLElement) => boolean): Promise<void> {
  const rows = [...list.children] as HTMLElement[]
  const active = document.activeElement as HTMLElement | null
  const focused = rows.find((r) => r.contains(active))
  const page = scroller(list)
  const top = Math.max(0, page.getBoundingClientRect().top)
  const inView = (r: HTMLElement) => {
    const box = r.getBoundingClientRect()
    return Math.min(box.bottom, window.innerHeight) - Math.max(box.top, top)
  }
  const still = rows.filter((r) => !moves(r) && inView(r) > 0).sort((a, b) => inView(b) - inView(a))
  const held = still.find((r) => r === focused) ?? still[0]
  const was = held?.getBoundingClientRect().top ?? 0
  list.style.overflowAnchor = 'none' // as in growAbove
  await nextTick()
  // A moved node plays its opening animation again, from no height.
  for (const a of list.getAnimations({ subtree: true })) if (a.effect?.getComputedTiming().endTime !== Infinity) a.finish()
  if (active && focused?.isConnected && document.activeElement !== active) {
    const to = active.isConnected ? active : focused.querySelector<HTMLElement>('a, button')
    to?.focus({ preventScroll: true })
  }
  const moved = held?.isConnected ? held.getBoundingClientRect().top - was : 0
  if (moved) page.scrollBy(0, moved)
}

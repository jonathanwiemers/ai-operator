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

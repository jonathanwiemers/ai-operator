import { nextTick, onMounted, onUnmounted, ref, watch, type Ref } from 'vue'
import { keepOffset } from '../chatView'
import { addedOnTop } from '../listWindow'

// useNewOnTop keeps the reader's place in a list read newest first (Decision
// 4 of the "Desk: one scroll" milestone; DeskChat, later the Cockpit feed and
// the lists). The root's entries carry data-entry-key (stable) and
// data-entry-version (a key that changes when the entry grew, such as a pair
// with a new answer); keys are all entries' versions in order. When versions
// come in on top while the reader is below the first entry, the page scrolls
// by as much as the entry they read moved, so it stays in place, and
// newCount counts them; toTop scrolls to the root's top (the text box).
// Above the first entry nothing special happens. replaced: keys whose entry
// comes back under a new key (addedOnTop). The correction is measured after
// the DOM changed, so it adds nothing to what the browser's own scroll
// anchoring already did.
export function useNewOnTop(root: Readonly<Ref<HTMLElement | null>>, keys: () => string[], replaced?: (key: string) => boolean) {
  const newCount = ref(0)

  // scroller is the nearest scrolling ancestor, else the window.
  function scroller(el: HTMLElement): HTMLElement | Window {
    for (let p = el.parentElement; p; p = p.parentElement) {
      const y = getComputedStyle(p).overflowY
      if ((y === 'auto' || y === 'scroll') && p.scrollHeight > p.clientHeight) return p
    }
    return window
  }
  function viewTop(s: HTMLElement | Window): number {
    return s instanceof Window ? 0 : s.getBoundingClientRect().top
  }
  function entries(el: HTMLElement): HTMLElement[] {
    return [...el.querySelectorAll<HTMLElement>('[data-entry-key]')]
  }
  // below: the reader has scrolled past the top of the first entry.
  function below(el: HTMLElement, s: HTMLElement | Window): boolean {
    const first = entries(el)[0]
    return !!first && first.getBoundingClientRect().top < viewTop(s) - 1
  }

  watch(
    keys,
    (after, before) => {
      const el = root.value
      if (!el || !before?.length) return
      const s = scroller(el)
      if (!below(el, s)) return
      const added = addedOnTop(before, after, replaced)
      if (!added) return
      // The anchor: the first entry reaching into the view that stays as it
      // is (an entry that grew moves to the top); without one, the root's
      // bottom.
      const same = new Set(after)
      const top = viewTop(s)
      const on = entries(el).find((e) => same.has(e.dataset.entryVersion ?? '') && e.getBoundingClientRect().bottom > top)
      const key = on?.dataset.entryKey
      const was = on ? on.getBoundingClientRect().top : el.getBoundingClientRect().bottom
      newCount.value += added
      void nextTick(() => {
        const now = key ? entries(el).find((e) => e.dataset.entryKey === key) : el
        if (!now) return
        const rect = now.getBoundingClientRect()
        s.scrollBy({ top: keepOffset(was, key ? rect.top : rect.bottom) })
      })
    },
    { flush: 'pre' },
  )

  // Back above the first entry, the new ones are seen.
  function onScroll() {
    const el = root.value
    if (newCount.value && el && !below(el, scroller(el))) newCount.value = 0
  }
  onMounted(() => document.addEventListener('scroll', onScroll, { capture: true, passive: true }))
  onUnmounted(() => document.removeEventListener('scroll', onScroll, { capture: true }))

  function toTop() {
    newCount.value = 0
    root.value?.scrollIntoView({ block: 'start' })
  }

  return { newCount, toTop }
}

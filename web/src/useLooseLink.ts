import { nextTick, onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'

// opened resolves when what a reveal opens has its full height: until then
// its rows are not at their place.
async function opened(root: HTMLElement) {
  const running = root.getAnimations({ subtree: true }).filter((a) => a.effect?.getComputedTiming().endTime !== Infinity)
  await Promise.allSettled(running.map((a) => a.finished))
}

// What a reader does to move the page.
const moves = ['wheel', 'touchmove', 'pointerdown', 'keydown'] as const

// useLooseLink scrolls the Loose issues tab (root) to the card or row the
// route's hash names (looseAnchor, promptAnchor), once it is shown: data is
// what the sections show, and reveal opens and renders what hides the element.
// settled: what loads by itself above the rows (the pilot's conversation) has
// its content. Until then the element can still be pushed away, so the page
// scrolls to it again when settled turns true, unless the reader moved the page.
// Each navigation scrolls anew, a repeated link to the same card too:
// vue-router does not change the route then, but runs the afterEach hooks
// (navs) and the router's scroll, which this one follows a frame later.
export function useLooseLink(root: Readonly<Ref<HTMLElement | null>>, data: () => unknown, settled: () => boolean, reveal: (id: string) => void) {
  const route = useRoute()
  const navs = ref(0)
  let moved = false
  const onMove = () => void (moved = true)
  for (const m of moves) window.addEventListener(m, onMove, { passive: true })
  const stopNavs = useRouter().afterEach(() => void navs.value++)
  onBeforeUnmount(() => {
    stopNavs()
    for (const m of moves) window.removeEventListener(m, onMove)
  })
  // The navigations that scrolled, and those that scrolled for the last time.
  let scrolled = ''
  let done = ''
  watch(
    () => [route.hash, navs.value, data(), root.value, settled()] as const,
    async ([hash, nav, , , last]) => {
      const key = `${nav}${hash}`
      const skip = () => key === done || (key === scrolled && (!last || moved))
      if (!hash || skip()) return
      const id = hash.slice(1)
      await nextTick()
      reveal(id)
      await new Promise(requestAnimationFrame)
      if (root.value) await opened(root.value)
      const el = root.value?.querySelector(`[id="${CSS.escape(id)}"]`)
      if (!el || skip()) return
      if (key !== scrolled) moved = false
      scrolled = key
      if (last) done = key
      el.scrollIntoView({ block: 'nearest' })
    },
    { immediate: true },
  )
}

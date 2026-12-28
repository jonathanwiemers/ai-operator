import { nextTick, onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'

// opened resolves when what a reveal opens has its full height: until then
// its rows are not at their place.
async function opened(root: HTMLElement) {
  const running = root.getAnimations({ subtree: true }).filter((a) => a.effect?.getComputedTiming().endTime !== Infinity)
  await Promise.allSettled(running.map((a) => a.finished))
}

// useLooseLink scrolls the Loose issues tab (root) to the card or row the
// route's hash names (looseAnchor, promptAnchor), once it is shown: data is
// what the sections show, and reveal opens and renders what hides the element.
// Each navigation scrolls anew, a repeated link to the same card too:
// vue-router does not change the route then, but runs the afterEach hooks
// (navs) and the router's scroll, which this one follows a frame later.
export function useLooseLink(root: Readonly<Ref<HTMLElement | null>>, data: () => unknown, reveal: (id: string) => void) {
  const route = useRoute()
  const navs = ref(0)
  onBeforeUnmount(useRouter().afterEach(() => void navs.value++))
  // The navigation that scrolled last.
  let scrolled = ''
  watch(
    () => [route.hash, navs.value, data(), root.value] as const,
    async ([hash, nav]) => {
      const key = `${nav}${hash}`
      if (!hash || key === scrolled) return
      const id = hash.slice(1)
      await nextTick()
      reveal(id)
      await new Promise(requestAnimationFrame)
      if (root.value) await opened(root.value)
      const el = root.value?.querySelector(`[id="${CSS.escape(id)}"]`)
      if (!el || key === scrolled) return
      scrolled = key
      el.scrollIntoView({ block: 'nearest' })
    },
    { immediate: true },
  )
}

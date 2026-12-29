import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

// The reader takes over: no more scrolling to the link's section.
const takeover = ['wheel', 'touchmove', 'pointerdown', 'keydown'] as const

// useSectionLink scrolls to the section whose heading the route's hash
// names. The sections above it may still grow when their figures come, so
// it follows the section until loading is false or the reader scrolls.
// Each navigation scrolls anew, a repeated link too: vue-router does not
// change the route then, but runs the afterEach hooks (navs) and its own
// scroll, which this one follows a frame later. shown is what the page
// shows, watched for changes.
export function useSectionLink(shown: () => unknown, loading: () => boolean) {
  const route = useRoute()
  const navs = ref(0)
  let pending = route.hash
  let first = true
  onBeforeUnmount(
    useRouter().afterEach((to) => {
      pending = to.hash
      first = true
      navs.value++
    }),
  )
  const stop = () => (pending = '')
  onMounted(() => takeover.forEach((e) => window.addEventListener(e, stop, { passive: true })))
  onBeforeUnmount(() => takeover.forEach((e) => window.removeEventListener(e, stop)))

  watch(
    () => [navs.value, shown(), loading()] as const,
    async () => {
      if (!pending) return
      await nextTick()
      await new Promise(requestAnimationFrame)
      const heading = pending && document.getElementById(pending.slice(1))
      if (!heading) return
      ;(heading.closest('section') ?? heading).scrollIntoView({ block: 'start' })
      // The keyboard goes on from the section, as after a plain anchor.
      if (first) {
        heading.tabIndex = -1
        heading.focus({ preventScroll: true })
        first = false
      }
      if (!loading()) pending = ''
    },
    { immediate: true },
  )
}

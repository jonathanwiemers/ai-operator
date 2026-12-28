import { nextTick, onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { lessonAnchor } from './lessons'

// useLessonLink follows a #lesson-<id> link (wanted, 0 for none) in the view
// that shows it: once its row is there, the page scrolls to it and the focus
// moves to it. reveal opens the row before that. It returns the row to
// highlight for a moment, 0 for none. A live reload does not scroll or open
// again.
export function useLessonLink(wanted: () => number, rows: () => readonly { id: number }[], reveal?: (id: number) => void): Ref<number> {
  const linked = ref(0)
  let followed = 0
  let flash: ReturnType<typeof setTimeout> | undefined
  watch(
    [wanted, rows],
    async ([id, list]) => {
      if (!id) followed = 0
      if (!id || id === followed || !list.some((r) => r.id === id)) return
      followed = id
      reveal?.(id)
      await nextTick()
      const row = document.getElementById(lessonAnchor(id))
      row?.scrollIntoView({ block: 'start' })
      row?.focus({ preventScroll: true })
      linked.value = id
      clearTimeout(flash)
      flash = setTimeout(() => (linked.value = 0), 2000)
    },
    { immediate: true },
  )
  onBeforeUnmount(() => clearTimeout(flash))
  return linked
}

// holdSelection: while a pointer drag runs, the page selects no text and a
// long press opens no iOS callout (docs/contributing/web-ui.md, "Project
// Queue and Finishing", *Drag and menu*; and "SwipeTabs"). A hold clears the
// selection and sets user-select and -webkit-touch-callout to none as inline
// styles on the document element; the returned release puts the previous
// inline values back. Holds may overlap: the last release restores. Releasing
// twice does nothing.

const PROPS = ['user-select', '-webkit-user-select', '-webkit-touch-callout'] as const

let holds = 0
let saved: { value: string; priority: string }[] = []

export function holdSelection(): () => void {
  window.getSelection()?.removeAllRanges()
  const style = document.documentElement.style
  if (holds++ === 0) {
    saved = PROPS.map((p) => ({ value: style.getPropertyValue(p), priority: style.getPropertyPriority(p) }))
    for (const p of PROPS) style.setProperty(p, 'none')
  }
  let released = false
  return () => {
    if (released) return
    released = true
    if (--holds > 0) return
    PROPS.forEach((p, i) => {
      const s = saved[i]
      if (s?.value) style.setProperty(p, s.value, s.priority)
      else style.removeProperty(p)
    })
    saved = []
  }
}

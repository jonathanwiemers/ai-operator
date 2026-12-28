import type { LessonViewCounts } from './generated/views'

// The views of the Lessons page (Lessons.vue), in ?view=.
export type LessonView = 'decide' | 'results' | 'runs'

// lessonViews are the switch's items. The numbers are of the filtered
// projects; a view without lessons, or not loaded yet, shows none.
export function lessonViews(counts?: LessonViewCounts): { value: LessonView; label: string }[] {
  const label = (text: string, n = 0) => (n ? `${text} ${n}` : text)
  return [
    { value: 'decide', label: label('To decide', counts?.decide) },
    { value: 'results', label: label('Results', counts?.results) },
    { value: 'runs', label: 'Runs' },
  ]
}

// lessonView is the view ?view= names: its first known value. Without one it
// is To decide when a proposal is open, else Results; null while that is not
// known (open is null).
export function lessonView(v: string | null | undefined | (string | null)[], open: boolean | null): LessonView | null {
  const named = [v].flat().flatMap((x) => lessonViews().filter((y) => y.value === x))[0]?.value
  return named ?? (open === null ? null : open ? 'decide' : 'results')
}

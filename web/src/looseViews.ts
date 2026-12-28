import type { LooseItem } from './generated/views'

// The views of the Loose issues tab (LooseIssues.vue), in ?view=: Queue, the
// default without it, Add issues, Done, and Pilot when the queue has one.
export type LooseView = 'queue' | 'add' | 'done' | 'pilot'

// looseViews are the switch's items. count is the number of unfinished issues,
// in Queue's label unless it is 0.
export function looseViews(count: number, pilot: boolean): { value: LooseView; label: string }[] {
  return [
    { value: 'queue', label: count ? `Queue ${count}` : 'Queue' },
    { value: 'add', label: 'Add issues' },
    { value: 'done', label: 'Done' },
    ...(pilot ? [{ value: 'pilot' as const, label: 'Pilot' }] : []),
  ]
}

// looseView is the view ?view= names: its first known value, else Queue.
export function looseView(v: string | null | undefined | (string | null)[], pilot: boolean): LooseView {
  const views = looseViews(0, pilot)
  return [v].flat().flatMap((x) => views.filter((y) => y.value === x))[0]?.value ?? 'queue'
}

// hashView is the view of a link that names none: a finished issue
// (#loose-<iid>) is in Done, everything else in Queue.
export function hashView(hash: string, items: readonly Pick<LooseItem, 'iid' | 'section'>[]): LooseView {
  return items.some((it) => it.section === 'finished' && hash === `#loose-${it.iid}`) ? 'done' : 'queue'
}

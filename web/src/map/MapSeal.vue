<script setup lang="ts">
// The seal of a card on the live map: its outline says what it is, its colour
// and its mark how it stands (docs/contributing/live-map-design.md, "Seals").
// The parent gives its size, by its height, and says the same in words, beside it
// or in the name of the card or the button.
import type { Mark } from './describe'
import { stateLook } from './face'
import MapMark from './MapMark.vue'
import type { AnyCard } from './past'

// inked: on a tile that has the colour of the state already. The seal then has
// that of the tile's text.
defineProps<{ kind: AnyCard['kind']; mark: Mark; inked?: boolean }>()

// A draft is a milestone to be and a requirement an issue to be: the same outlines,
// dashed until they are created.
const dashed = (kind: AnyCard['kind'], mark: Mark) => kind === 'plan' || ((kind === 'draft' || kind === 'requirement') && mark !== 'done')

// A shape is an outline on Lucide's grid of 24 units, and the middle of the mark
// in it, in percent. open: paper with an edge, for what is a ring or not there
// yet.
interface Shape {
  d: string
  at: [x: number, y: number]
  open?: boolean
}
const square: Shape = { d: 'M7 3.5h10A3.5 3.5 0 0 1 20.5 7v10a3.5 3.5 0 0 1-3.5 3.500H7A3.5 3.5 0 0 1 3.5 17V7A3.5 3.5 0 0 1 7 3.500z', at: [50, 50] }
const pennant = 'M3.5 4H21l-4 8 4 8H3.500z'
const shapes: Partial<Record<AnyCard['kind'], Shape>> = {
  project: { d: 'M3 6.5A1.5 1.5 0 0 1 4.5 5H9l2 2.500h8.500A1.5 1.5 0 0 1 21 9v9.500a1.5 1.5 0 0 1-1.5 1.500h-15A1.5 1.5 0 0 1 3 18.500z', at: [50, 57.5] },
  milestone: { d: pennant, at: [43, 50] },
  past: { d: pennant, at: [43, 50] },
  // A leaf of a calendar.
  month: { d: 'M4 5h16v15.500H4zM4 9h16M8.500 2.500v4M15.500 2.500v4', at: [50, 61], open: true },
  draft: { d: pennant, at: [43, 50], open: true },
  requirement: { ...square, open: true },
  release: { d: 'M12 1.5 22.5 12 12 22.5 1.5 12z', at: [50, 50] },
  mergeRequest: { d: 'M3 4h11l8 8-8 8H3z', at: [45, 50] },
  agent: { d: 'M12 2a10 10 0 0 1 0 20 10 10 0 0 1 0-20z', at: [50, 50] },
  pipeline: { d: 'M12 3a9 9 0 0 1 0 18 9 9 0 0 1 0-18z', at: [50, 50], open: true },
  plan: { d: 'M5 2.500h9.500l5 5v14H5z', at: [50, 54], open: true },
  queue: { d: 'M7 2.500h12a2.5 2.5 0 0 1 2.5 2.500v12h-2V6a1.5 1.5 0 0 0-1.5-1.500H7zM5.5 6.500h9a2.5 2.5 0 0 1 2.5 2.500v9.500a2.5 2.5 0 0 1-2.5 2.500h-9A2.5 2.5 0 0 1 3 18.500V9a2.5 2.5 0 0 1 2.5-2.500z', at: [42, 57.5] },
}
const quiet = (mark: Mark) => ['wait', 'pause', 'off', 'idle'].includes(mark)
</script>

<template>
  <span class="relative block aspect-square shrink-0" :class="stateLook[mark]" aria-hidden="true" :data-map-seal="kind">
    <svg viewBox="0 0 24 24" class="absolute inset-0 size-full" stroke-linejoin="round">
      <path
        :d="(shapes[kind] ?? square).d"
        :class="[inked ? (quiet(mark) ? 'fill-none' : 'fill-(--ink)') : shapes[kind]?.open ? 'fill-(--surface)' : 'fill-(--fill)', inked ? 'stroke-(--ink)' : quiet(mark) ? 'stroke-(--map-rest)' : mark === 'done' ? 'stroke-(--map-done)' : 'stroke-(--edge)']"
        :stroke-width="kind === 'pipeline' ? 2.2 : shapes[kind]?.open ? 1.6 : 1"
        :stroke-dasharray="dashed(kind, mark) ? '3 2' : undefined"
      />
    </svg>
    <MapMark :mark="mark" class="absolute size-1/2! -translate-1/2" :class="shapes[kind]?.open ? 'text-(--word)' : inked && !quiet(mark) ? 'text-(--fill)' : 'text-(--ink)'" :style="{ left: `${(shapes[kind] ?? square).at[0]}%`, top: `${(shapes[kind] ?? square).at[1]}%` }" />
  </span>
</template>

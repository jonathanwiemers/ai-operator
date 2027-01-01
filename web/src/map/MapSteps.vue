<script setup lang="ts">
// The five steps of an issue in a row, on its large card on the live map: what is
// behind it has a green ring with a check, where it is one is filled, and what is to
// come is an empty ring. A screen reader hears a list with the state of each.
import type { Mark } from './describe'
import { stateLook } from './face'
import MapMark from './MapMark.vue'
import type { IssueStep } from './steps'

// ring is the size of a ring in pixels. names: there is room for the names below.
defineProps<{ steps: IssueStep[]; mark: Mark; of: string; ring: number; names: boolean }>()
const look = { done: 'border-(--tone-success-fg) bg-(--surface) text-(--tone-success-fg)', now: 'border-(--edge) bg-(--fill) text-(--ink)', next: 'border-(--map-rest)', unknown: 'border-(--map-rest) text-(--text-2)', none: '' }
const label = { done: 'done', now: 'now', next: 'to come', unknown: 'not known', none: '' }
const quiet = (mark: Mark) => ['wait', 'pause', 'off', 'idle', 'done'].includes(mark)
const past = (s: IssueStep) => s.state === 'done' || s.state === 'unknown'
</script>

<template>
  <ol class="m-0 flex min-w-0 flex-1 list-none p-0" :class="stateLook[mark]" :aria-label="`Steps of ${of}`" data-map-work-steps>
    <li v-for="(s, i) in steps" :key="s.key" class="relative flex min-w-0 flex-1 flex-col items-center text-map-note" :aria-current="s.state === 'now' ? 'step' : undefined" :data-map-step="s.key" :data-step-state="s.state">
      <!-- The line to the next one, green once it was gone. -->
      <span v-if="i < steps.length - 1" class="absolute h-0.5" :class="past(s) && steps[i + 1]!.state !== 'next' ? 'bg-(--tone-success-fg)' : 'bg-(--map-rest)'" :style="{ top: `${ring / 2 - 1}px`, left: `calc(50% + ${ring / 2}px)`, right: `calc(-50% + ${ring / 2}px)` }" aria-hidden="true" />
      <span class="grid shrink-0 place-items-center rounded-full border-2" :class="[look[s.state], s.state === 'now' && quiet(mark) && 'border-(--map-rest)!']" :style="{ width: `${ring}px`, height: `${ring}px` }" aria-hidden="true" data-map-step-ring>
        <MapMark v-if="s.state === 'done' || s.state === 'now'" :mark="s.state === 'done' ? 'done' : mark" />
        <template v-else-if="s.state === 'unknown'">?</template>
      </span>
      <span :class="names ? ['max-w-full truncate leading-[1.4]', s.state === 'now' ? 'font-medium text-(--text)' : 'text-(--text-2)'] : 'sr-only'">{{ s.title }}<span class="sr-only">, {{ label[s.state] }}</span></span>
    </li>
  </ol>
</template>

<script setup lang="ts">
// An agent on the live map: a circle, since it goes when its run ends. Two
// short arcs turn slowly around it: it works, and nobody knows how long it
// will take, so they are no progress bar. They keep to the circle on every frame
// of a zoom; the words are laid out anew when it rests, and stay in the middle.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, defineAsyncComponent, inject } from 'vue'
import { durationShort } from '../format'
import { describe, markOf, roleNames, workOf } from './describe'
import { fitting, flyKey, plainClick, type Face } from './face'
import MapLinks from './MapLinks.vue'
import MapMark from './MapMark.vue'

const MapCost = defineAsyncComponent(() => import('./MapCost.vue'))

const props = defineProps<Face>()
const mark = computed(() => markOf(props.card, props.text.tone))
const since = computed(() => (props.card.agentInfo?.since ? durationShort(Math.max(0, (props.now - Date.parse(props.card.agentInfo.since)) / 1000)) : ''))
const work = computed(() => workOf(props.card, props.now))
// doing: what it does now, its run's line when the server sent one. That has the
// time in it.
const run = computed(() => !!props.card.agentInfo?.run)
const doing = computed(() => (run.value ? props.text.line : work.value.doing))
const time = computed(() => (big.value ? work.value.time : run.value && props.step > 1 ? '' : since.value))
const word = computed(() => (mark.value !== 'run' || props.text.word === 'Slow' ? props.text.word : ''))
const colour = computed(() => ({ needs: 'text-(--tone-warning-fg)', run: 'text-(--tone-progress-fg)' })[mark.value as string] ?? 'text-(--tone-danger-fg)')
const fly = inject(flyKey)
const big = computed(() => props.step > 2)
const kind = computed(() => (big.value ? props.text.kind : fitting(roleNames(props.card.agentInfo?.role), props.room.w * 0.82 - (mark.value === 'run' ? 0 : props.room.line * 1.1), props.room.line) || props.text.kind))
</script>

<template>
  <div class="absolute inset-0 overflow-clip rounded-full">
    <svg v-if="room.w > 34" class="absolute inset-0 size-full animate-spin [animation-duration:9s] motion-reduce:animate-none" :class="mark === 'fail' ? 'text-(--tone-danger-fg)' : 'text-(--tone-progress-fg)'" viewBox="0 0 100 100" aria-hidden="true" data-map-ring>
      <path d="M50 1.5A48.5 48.5 0 0 1 84.3 15.7M50 98.5A48.5 48.5 0 0 1 15.7 84.3" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" vector-effect="non-scaling-stroke" />
    </svg>
    <div class="absolute top-1/2 left-1/2 flex -translate-1/2 flex-col items-center justify-center overflow-clip rounded-full text-center" :class="big && 'gap-1.5'" :style="{ width: `${room.w}px`, height: `${room.h}px`, paddingInline: `${room.w * (big ? 0.14 : 0.09)}px` }" data-map-words>
      <MapMark v-if="room.w < 62" :mark="mark" class="text-map" :class="mark === 'fail' ? 'text-(--tone-danger-fg)' : 'text-(--tone-progress-fg)'" />
      <template v-else>
        <span class="flex max-w-full items-center gap-1 text-map-note" :class="big && 'text-(--text-2)'">
          <MapMark v-if="mark !== 'run'" :mark="mark" :class="colour" />
          <span class="truncate" :class="!big && 'font-medium'">{{ kind }}</span>
          <span v-if="big && text.ref" class="font-mono">{{ text.ref }}</span>
        </span>
        <span v-if="big" class="line-clamp-2 text-map-title font-medium [overflow-wrap:anywhere]">{{ card.title }}</span>
        <span v-if="word && step > 1" class="text-map-note font-medium" :class="colour">{{ word }}</span>
        <span v-if="step > 1 && doing" class="line-clamp-2 text-map text-(--text-2) [overflow-wrap:anywhere]"><template v-if="big && !run"><span class="text-(--text)">Now:</span>{{ ' ' }}</template>{{ doing }}</span>
        <span v-if="time" class="text-map-note text-(--text-2)">{{ time }}</span>
        <template v-if="big">
          <span v-for="f in text.facts.filter((x) => x.label === 'Command')" :key="f.label" class="line-clamp-2 max-w-full font-mono text-map-note text-(--text-2) [overflow-wrap:anywhere]">{{ f.text }}</span>
          <dl v-if="step > 3" class="m-0 flex items-baseline gap-1.5 text-map"><MapCost :card="card" /></dl>
          <span v-if="step > 3 && connected.length" class="flex max-w-full flex-wrap justify-center gap-1.5" data-map-connected>
            <UButton v-for="o in connected.flatMap((c) => c.cards).slice(0, 2)" :key="o.id" class="pointer-events-auto min-h-6 max-w-60" size="xs" color="neutral" variant="soft" :icon="describe(o, now).icon" :to="{ name: 'map', query: { at: o.id } }" :label="describe(o, now).ref || o.title" @click="plainClick($event) && fly?.(o.id)" :ui="{ label: 'truncate' }" />
          </span>
          <span class="flex gap-1.5"><MapLinks :card="card" :step="step" :room="room" /></span>
        </template>
      </template>
    </div>
  </div>
</template>

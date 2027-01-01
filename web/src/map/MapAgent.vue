<script setup lang="ts">
// An agent on the live map: a circle, since it goes when its run ends. Its
// colour is that of the tile of its issue; close up it is paper with an edge.
// The words are laid out anew when a zoom rests, and stay in the middle.
import UButton from '@nuxt/ui/components/Button.vue'
import UIcon from '@nuxt/ui/components/Icon.vue'
import { computed, defineAsyncComponent, inject } from 'vue'
import { durationShort } from '../format'
import { insideKey, mapAt } from './address'
import { describe, roleNames, shortName, stateName, workOf } from './describe'
import { fitting, flyKey, plainClick, type Face } from './face'
import MapLinks from './MapLinks.vue'
import MapMark from './MapMark.vue'
import MapSeal from './MapSeal.vue'

const MapCost = defineAsyncComponent(() => import('./MapCost.vue'))

const props = defineProps<Face>()
const mark = computed(() => props.text.mark)
const since = computed(() => (props.card.agentInfo?.since ? durationShort(Math.max(0, (props.now - Date.parse(props.card.agentInfo.since)) / 1000)) : ''))
const work = computed(() => workOf(props.card, props.now))
// doing: what it does now, its run's line when the server sent one. That has the
// time in it.
const run = computed(() => !!props.card.agentInfo?.run)
const doing = computed(() => (run.value ? props.text.line : work.value.doing))
const time = computed(() => (big.value ? work.value.time : run.value && props.step > 1 ? '' : since.value))
const word = computed(() => (mark.value !== 'run' ? props.text.word : ''))
const fly = inject(flyKey)
const inside = inject(insideKey, undefined)
const big = computed(() => props.step > 2)
const kind = computed(() => (big.value ? props.text.kind : fitting(roleNames(props.card.agentInfo?.role), props.room.w * 0.86 - (mark.value === 'run' ? 0 : props.room.line * 1.1), props.room.line) || props.text.kind))
</script>

<template>
  <div class="absolute inset-0 overflow-clip rounded-full">
    <div class="absolute top-1/2 left-1/2 flex -translate-1/2 flex-col items-center justify-center overflow-clip rounded-full text-center" :class="big && 'gap-1.5'" :style="{ width: `${room.w}px`, height: `${room.h}px`, paddingInline: `${room.w * (big ? 0.14 : 0.06)}px` }" data-map-words>
      <UIcon v-if="room.w < 62 && mark === 'run'" name="i-lucide-bot" class="size-[min(1.25rem,60%)]" />
      <MapMark v-else-if="room.w < 62" :mark="mark" class="text-map" />
      <template v-else>
        <UIcon v-if="!big && mark === 'run' && room.h > room.line * 5.2" name="i-lucide-bot" class="size-4.5 shrink-0" />
        <span class="flex max-w-full items-center gap-1" :class="big ? 'text-map-note text-(--text-2)' : room.w < room.line * 5.5 ? 'text-map-note' : 'text-meta'">
          <MapMark v-if="mark !== 'run'" :mark="mark" :class="big && 'text-(--word)'" />
          <span class="truncate" :class="!big && 'font-medium'">{{ kind }}</span>
          <span v-if="big && text.ref" class="font-mono">{{ text.ref }}</span>
        </span>
        <span v-if="big" class="line-clamp-2 text-map-title font-medium [overflow-wrap:anywhere]">{{ card.title }}</span>
        <span v-if="word && step > 1" class="text-map-note font-medium" :class="big && 'text-(--word)'">{{ word }}</span>
        <span v-if="step > 1 && doing" class="line-clamp-2 text-map [overflow-wrap:anywhere]" :class="big && 'text-(--text-2)'"><template v-if="big && !run"><span class="text-(--text)">Now:</span>{{ ' ' }}</template>{{ doing }}</span>
        <span v-if="big && card.agentInfo?.noTranscript" class="line-clamp-2 text-map text-(--text-2)" data-map-no-transcript>{{ text.line }}</span>
        <span v-if="time" class="text-map-note" :class="big && 'text-(--text-2)'">{{ time }}</span>
        <template v-if="big">
          <span v-for="f in text.facts.filter((x) => x.label === 'Command')" :key="f.label" class="line-clamp-2 max-w-full font-mono text-map-note text-(--text-2) [overflow-wrap:anywhere]">{{ f.text }}</span>
          <dl v-if="step > 3" class="m-0 flex items-baseline gap-1.5 text-map"><MapCost :card="card" /></dl>
          <span v-if="step > 3 && connected.length" class="flex max-w-full flex-wrap justify-center gap-1.5" data-map-connected>
            <UButton v-for="o in connected.flatMap((c) => c.cards).slice(0, 2)" :key="o.id" class="pointer-events-auto min-h-6 max-w-60" size="xs" color="neutral" variant="soft" :to="mapAt({ inside, at: o.id })" :label="shortName(o, describe(o, now))" :aria-label="stateName(shortName(o, describe(o, now)), describe(o, now))" @click="plainClick($event) && fly?.(o.id)" :ui="{ label: 'truncate' }"><template #leading><MapSeal :kind="o.kind" :mark="describe(o, now).mark" class="h-4" /></template></UButton>
          </span>
          <span class="flex gap-1.5"><MapLinks :card="card" :step="step" :room="room" /></span>
        </template>
      </template>
    </div>
  </div>
</template>

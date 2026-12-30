<script setup lang="ts">
// The foot of a card close up on the live map: its facts, what it cost, and
// the cards it has lines to, each a way to fly there. A row each, as many as
// there is room for.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, defineAsyncComponent, inject } from 'vue'
import type { MapCard } from '../generated/views'
import { describe } from './describe'
import { flyKey, lines, plainClick, type Face } from './face'

const MapCost = defineAsyncComponent(() => import('./MapCost.vue'))

// taken is the height of what stands above, in lines of text.
const props = defineProps<{ face: Pick<Face, 'card' | 'text' | 'room' | 'now' | 'connected'>; taken: number }>()
const room = computed(() => Math.floor((lines(props.face.room, 24) - props.taken) / 2))
const facts = computed(() => props.face.text.facts.slice(0, Math.max(0, room.value)))
const linked = computed(() => props.face.connected.slice(0, Math.max(0, room.value - facts.value.length)))
const fly = inject(flyKey)
function labelOf(c: MapCard, short: boolean): string {
  const t = describe(c, props.face.now)
  if (c.kind === 'agent') return t.kind
  return short ? t.ref || c.title : [t.ref, c.title].filter(Boolean).join(' ')
}
const cost = computed(() => props.face.connected.length > 0 && room.value > facts.value.length + linked.value.length)
</script>

<template>
  <dl v-if="facts.length || linked.length || cost" class="m-0 grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-4 gap-y-2 text-map">
    <template v-for="f in facts" :key="f.label">
      <dt class="text-map-note text-(--text-2)">{{ f.label }}</dt>
      <dd class="m-0 line-clamp-2 [overflow-wrap:anywhere]">{{ f.text }}</dd>
    </template>
    <MapCost v-if="cost" :card="face.card" />
    <template v-for="c in linked" :key="c.word">
      <dt class="text-map-note text-(--text-2)">{{ c.word }}</dt>
      <dd class="m-0 flex min-w-0 gap-1.5" data-map-connected>
        <UButton v-for="o in c.cards.slice(0, 3)" :key="o.id" class="pointer-events-auto min-h-6 min-w-0" size="xs" color="neutral" variant="soft" :icon="describe(o, face.now).icon" :to="{ name: 'map', query: { at: o.id } }" :label="labelOf(o, c.cards.length > 1)" @click="plainClick($event) && fly?.(o.id)" :ui="{ label: 'truncate' }" />
        <span v-if="c.cards.length > 3" class="self-center text-map-note text-(--text-2)">and {{ c.cards.length - 3 }} more</span>
      </dd>
    </template>
  </dl>
</template>

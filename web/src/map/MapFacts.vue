<script setup lang="ts">
// The foot of a card close up on the live map: its facts, what it cost, and
// the cards it has lines to, each a way to fly there. A row each, as many as
// there is room for.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, defineAsyncComponent, inject } from 'vue'
import type { MapCard } from '../generated/views'
import { insideKey, mapAt } from './address'
import { describe, shortName, stateName } from './describe'
import { flyKey, footOf, plainClick, type Face } from './face'
import MapSeal from './MapSeal.vue'

const MapCost = defineAsyncComponent(() => import('./MapCost.vue'))

// taken is the height of what stands above, in lines of text.
const props = defineProps<{ face: Pick<Face, 'card' | 'text' | 'room' | 'now' | 'connected'>; taken: number }>()
const foot = computed(() => footOf(props.face, props.taken))
const fly = inject(flyKey)
const inside = inject(insideKey, undefined)
function labelOf(c: MapCard, short: boolean): string {
  const t = describe(c, props.face.now)
  if (c.kind === 'agent') return t.kind
  return short || c.kind === 'pipeline' ? shortName(c, t) : [t.ref, c.title].filter(Boolean).join(' ')
}
const cost = computed(() => props.face.connected.length > 0 && foot.value.more)
</script>

<template>
  <dl v-if="foot.facts.length || foot.linked.length || cost" class="m-0 grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-4 gap-y-2 text-map">
    <template v-for="f in foot.facts" :key="f.label">
      <dt class="text-map-note text-(--text-2)">{{ f.label }}</dt>
      <dd class="m-0 line-clamp-2 [overflow-wrap:anywhere]" :class="f.code && 'font-mono text-map-note'">{{ f.text }}</dd>
    </template>
    <MapCost v-if="cost" :card="face.card" />
    <template v-for="c in foot.linked" :key="c.word">
      <dt class="text-map-note text-(--text-2)">{{ c.word }}</dt>
      <dd class="m-0 flex min-w-0 gap-1.5" data-map-connected>
        <UButton v-for="o in c.cards.slice(0, 3)" :key="o.id" class="pointer-events-auto min-h-6 min-w-0" size="xs" color="neutral" variant="soft" :to="mapAt({ inside, at: o.id })" :label="labelOf(o, c.cards.length > 1)" :aria-label="stateName(labelOf(o, c.cards.length > 1), describe(o, face.now))" @click="plainClick($event) && fly?.(o.id)" :ui="{ label: 'truncate' }"><template #leading><MapSeal :kind="o.kind" :mark="describe(o, face.now).mark" class="h-4" /></template></UButton>
        <span v-if="c.cards.length > 3" class="self-center text-map-note text-(--text-2)">and {{ c.cards.length - 3 }} more</span>
      </dd>
    </template>
  </dl>
</template>

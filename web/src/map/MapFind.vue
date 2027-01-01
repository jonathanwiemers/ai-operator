<script setup lang="ts">
// Find on the live map: the cards by title and number. An issue at work is also found
// by what it took in, its agent and its merge requests. On the map of a project its
// finished milestones are found too, also in a month that is closed. A hit is a link to
// /map?at=<id>, so the map flies there.
import UCommandPalette from '@nuxt/ui/components/CommandPalette.vue'
import UModal from '@nuxt/ui/components/Modal.vue'
import type { InputProps } from '@nuxt/ui'
import { computed, inject, ref, watch } from 'vue'
import type { MapCard } from '../generated/views'
import { insideKey, mapAt } from './address'
import { allOf, type Parts } from './atWork'
import { describe } from './describe'
import { found } from './mapStore'
import MapSeal from './MapSeal.vue'
import type { AnyCard } from './past'

const open = defineModel<boolean>('open', { required: true })
const props = defineProps<{ cards: AnyCard[]; parts?: Map<string, Parts>; now: number; fullscreen: boolean }>()
const inside = inject(insideKey, undefined)
const term = ref('')
watch(open, (v) => v || (term.value = ''))
const searchInput = { 'aria-label': 'Find on the map' } as InputProps

const labelOf = (c: AnyCard) => {
  const t = describe(c, props.now)
  return `${t.ref ? `${t.ref} ` : ''}${c.title}`
}
const wordsOf = (c: AnyCard) => `${labelOf(c)} ${describe(c, props.now).kind} ${c.project}`
const textOf = (c: AnyCard) => allOf(c as MapCard, props.parts).map(wordsOf).join(' ')
const groups = computed(() => [
  {
    id: 'cards',
    ignoreFilter: true,
    items: (term.value.trim() ? found(props.cards, term.value, textOf) : props.cards.filter((c) => c.kind === 'milestone' || c.kind === 'agent' || props.parts?.has(c.id))).slice(0, 40).map((c) => {
      const t = describe(c, props.now)
      return { label: labelOf(c), suffix: `${t.word} · ${t.kind} · ${c.project}`, seal: { kind: c.kind, mark: t.mark }, to: mapAt({ inside: inside?.value, at: c.id }) }
    }),
  },
])
</script>

<template>
  <UModal v-model:open="open" title="Find on the map" :description="`${inside ? 'Milestones, also the finished ones' : 'Projects, milestones'}, issues, merge requests, agents and plans with their drafts`" :fullscreen="fullscreen" :ui="{ overlay: 'z-40', content: 'z-40 tablet:max-w-xl' }">
    <template #content>
      <UCommandPalette
        v-model:search-term="term"
        :groups="groups"
        placeholder="Find a card by title or number"
        :input="searchInput"
        :close="{ class: 'min-h-11 min-w-11 justify-center tablet:min-h-0 tablet:min-w-0' }"
        close-icon="i-lucide-x"
        class="h-full tablet:h-auto tablet:max-h-[min(32rem,80dvh)]"
        data-map-find
        @update:model-value="open = false"
        @update:open="open = $event"
      >
        <template #item-leading="{ item }"><MapSeal v-bind="item.seal" class="h-5" /></template>
      </UCommandPalette>
    </template>
  </UModal>
</template>

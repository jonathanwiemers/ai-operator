<script setup lang="ts">
// What a card needs from its owner, on the live map: a button each, which opens
// the panel where one answers (MapCanvas). A long question is cut with an
// ellipsis; a screen reader hears all of it, also what it blocks and how long it
// waits. These stand below where there is room (spare), else only in the panel.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed } from 'vue'
import type { InboxItem, MapCard } from '../generated/views'
import { useNow } from '../live'
import { needName, restLine } from '../needText'
import { asksFor } from './describe'

// most is how many there is room for. wide: a button may take the whole width.
// spare: the room of a button that is not there is for the lines below.
const props = defineProps<{ card: MapCard; needs: InboxItem[]; most: number; wide?: boolean; spare?: boolean }>()
const now = useNow()
const lines = computed(() => props.spare && props.most > props.needs.length)
</script>

<template>
  <ul v-if="most > 0" class="m-0 flex list-none flex-wrap gap-1.5 p-0">
    <li v-for="n in needs.slice(0, most)" :key="n.key" class="flex min-w-0 max-w-full" :class="lines && 'flex-wrap gap-0.5'">
      <UButton size="xs" color="warning" variant="solid" icon="i-lucide-hand" :label="asksFor(n, card) || 'Needs you'" :aria-label="needName(n, now, card.title) || 'Needs you'" class="pointer-events-auto min-h-6 min-w-0 bg-(--accent-2) text-(--on-accent-2) hover:bg-(--accent-2)" :class="wide ? 'max-w-full' : 'max-w-80 max-tablet:max-w-64'" :ui="{ label: 'truncate' }" :data-map-need-button="n.key" />
      <span v-if="lines && restLine(n, now, 3)" class="w-full truncate text-map-note text-(--text-2)" aria-hidden="true" data-map-need-rest>{{ restLine(n, now, 3) }}</span>
    </li>
  </ul>
</template>

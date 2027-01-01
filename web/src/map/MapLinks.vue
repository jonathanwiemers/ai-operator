<script setup lang="ts">
// The links of a card close up on the live map: Open goes on to its page over the
// map (MapPage) or to the map of a project, or without one to its page in the Desk, and
// one to GitLab. Talk
// opens the panel on it (MapCanvas), where somebody reads (readersOf) and the
// card has room: beside a milestone's title that is more.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, inject } from 'vue'
import { safeURL } from '../format'
import type { MapCard } from '../generated/views'
import { insideKey, mapAt, pageAt } from './address'
import type { Step } from './camera'
import { pageOf } from './describe'
import { endKey, rem, type Room } from './face'

const props = defineProps<{ card: MapCard; step: Step; room: Room }>()
const inside = inject(insideKey, undefined)
const endOf = inject(endKey, () => null)
// over is where Open leads on the map: to a page, or to the map of a project, whose page
// in the Desk has a link of its own where both fit.
const over = computed(() => {
  const end = endOf(props.card)
  if (!end || 'month' in end) return null
  return 'map' in end ? mapAt({ inside: end.map }) : pageAt(end.page, 'map', { inside: inside?.value })
})
const page = computed(() => (over.value && (props.card.kind !== 'project' || props.room.w < 21 * rem()) ? null : pageOf(props.card)))
const gitlab = computed(() => safeURL(props.card.url))
const talks = computed(() => {
  const { kind, agentInfo } = props.card
  if (kind === 'draft') return props.room.w >= 19 * rem()
  if (kind === 'project' || (kind === 'agent' && !['implement', 'pilot', 'planner'].includes(agentInfo?.role ?? ''))) return false
  return props.room.w >= (kind === 'milestone' || kind === 'queue' ? 36 : 19) * rem()
})
</script>

<template>
  <UButton v-if="talks" class="pointer-events-auto min-h-6 min-w-6 justify-center" size="xs" color="neutral" variant="outline" icon="i-lucide-message-square" :aria-label="`Talk about ${card.title}`" data-map-card-talk />
  <UButton v-if="over" class="pointer-events-auto min-h-6" size="xs" color="neutral" variant="outline" icon="i-lucide-maximize-2" :to="over" label="Open" :aria-label="`Open ${card.title}`" data-map-open />
  <UButton v-if="page" class="pointer-events-auto min-h-6" size="xs" color="neutral" variant="outline" :to="page" label="Open page" />
  <UButton v-if="gitlab && (step > 3 || (!page && !over))" class="pointer-events-auto min-h-6" size="xs" color="neutral" variant="outline" :to="gitlab" target="_blank" label="GitLab" trailing-icon="i-lucide-external-link" />
</template>

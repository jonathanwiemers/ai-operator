<script setup lang="ts">
// The links of a card close up on the live map: to its page and to GitLab. Talk
// opens the panel on it (MapCanvas), where somebody reads (readersOf) and the
// card has room: beside a milestone's title that is more.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed } from 'vue'
import { safeURL } from '../format'
import type { MapCard } from '../generated/views'
import type { Step } from './camera'
import { pageOf } from './describe'
import { rem, type Room } from './face'

const props = defineProps<{ card: MapCard; step: Step; room: Room }>()
const page = computed(() => pageOf(props.card))
const gitlab = computed(() => safeURL(props.card.url))
const talks = computed(() => {
  const { kind, agentInfo } = props.card
  if (kind === 'project' || (kind === 'agent' && !['implement', 'pilot', 'planner'].includes(agentInfo?.role ?? ''))) return false
  return props.room.w >= (kind === 'milestone' || kind === 'queue' ? 38 : 19) * rem()
})
</script>

<template>
  <UButton v-if="talks" class="pointer-events-auto min-h-6 min-w-6 justify-center" size="xs" color="neutral" variant="outline" icon="i-lucide-message-square" :aria-label="`Talk about ${card.title}`" data-map-card-talk />
  <UButton v-if="page" class="pointer-events-auto min-h-6" size="xs" color="neutral" variant="outline" :to="page" label="Open page" />
  <UButton v-if="gitlab && (step > 3 || !page)" class="pointer-events-auto min-h-6" size="xs" color="neutral" variant="outline" :to="gitlab" target="_blank" label="GitLab" trailing-icon="i-lucide-external-link" />
</template>

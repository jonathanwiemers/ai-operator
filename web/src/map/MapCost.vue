<script setup lang="ts">
// What the task of an issue or an agent has cost so far, on the closest view of
// its card. It is not in the stream, so it loads when the card is that big.
import { computed } from 'vue'
import { getTask } from '../client'
import { costChip } from '../format'
import type { MapCard } from '../generated/views'
import { useResource } from '../live'

const props = defineProps<{ card: MapCard }>()
const task = computed(() => props.card.issueInfo?.task ?? props.card.agentInfo?.task ?? null)
const { data } = useResource(
  () => task.value,
  (name) => getTask(props.card.namespace, props.card.project, name),
  ['task'],
)
const cost = computed(() => costChip(data.value?.cost))
</script>

<template>
  <template v-if="cost">
    <dt class="text-map-note text-(--text-2)">Cost so far</dt>
    <dd class="m-0" data-map-cost>{{ cost }}</dd>
  </template>
</template>

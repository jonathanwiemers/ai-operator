<script setup lang="ts">
import { computed } from 'vue'
import type { WorkState } from '../generated/views'
import { useNow } from '../live'
import { shownState, stateColor, stateWord } from '../workState'
import Badge from './Badge.vue'

// The word of what goes on in an issue, for a table, a list or a card;
// WorkLine says the rest. A run turns slow here without a request.
const props = defineProps<{ work: WorkState }>()
const now = useNow()
const state = computed(() => shownState(props.work, now.value).state)
</script>

<template>
  <Badge :tone="stateColor[state]" :data-work-state="state">{{ stateWord[state] }}</Badge>
</template>

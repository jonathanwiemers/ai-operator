<script setup lang="ts">
import UChip from '@nuxt/ui/components/Chip.vue'
import { stateDot, type StateKind } from '../workState'

// The dot of a state, always next to its word (docs/contributing/web-ui.md,
// "Project state").
defineProps<{ state: StateKind }>()
</script>

<template>
  <!-- A chip around nothing drops its attributes, so they are on a span. Its
       ring sets it off what it overlaps; here that is nothing. -->
  <span class="inline-flex shrink-0" aria-hidden="true" :data-dot="state">
    <UChip standalone inset :ui="{ base: ['ring-transparent', stateDot[state]] }" />
  </span>
</template>

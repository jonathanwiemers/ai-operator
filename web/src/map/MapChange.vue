<script setup lang="ts">
// What the last change did to a draft or a requirement on the live map: New or
// Changed. Its sign and its word tell, not its colour: the colours are for states.
import UBadge from '@nuxt/ui/components/Badge.vue'

defineProps<{ change: string }>()
</script>

<template>
  <UBadge color="neutral" variant="outline" size="sm" class="shrink-0 gap-1 bg-(--surface) px-1.5 py-0 text-(--text)" :icon="change === 'New' ? 'i-lucide-plus' : 'i-lucide-pencil'" :label="change" :ui="{ leadingIcon: 'size-3' }" data-map-change />
</template>

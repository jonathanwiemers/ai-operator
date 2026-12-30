<script setup lang="ts">
// What a card needs from its owner, on the live map: a link to where one
// answers, each. A long question is cut with an ellipsis; a screen reader hears
// all of it.
import UButton from '@nuxt/ui/components/Button.vue'
import type { InboxItem } from '../generated/views'
import { inboxReason, inboxRoute } from '../inboxRoute'

// most is how many there is room for.
defineProps<{ needs: InboxItem[]; most: number }>()
</script>

<template>
  <ul v-if="most > 0" class="m-0 flex list-none flex-wrap gap-1.5 p-0">
    <li v-for="n in needs.slice(0, most)" :key="n.key" class="flex min-w-0 max-w-full">
      <UButton size="xs" color="warning" variant="solid" icon="i-lucide-hand" :to="inboxRoute(n)" :label="n.title || inboxReason(n) || 'Needs you'" class="pointer-events-auto min-h-6 min-w-0 max-w-80 bg-(--accent-2) text-(--on-accent-2) hover:bg-(--accent-2) max-tablet:max-w-64" :ui="{ label: 'truncate' }" />
    </li>
  </ul>
</template>

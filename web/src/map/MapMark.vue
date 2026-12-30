<script setup lang="ts">
// The sign of a card's state on the live map: a shape each, so the colour is
// never the only thing that tells. The word stands beside it or in the name of
// the card.
import UIcon from '@nuxt/ui/components/Icon.vue'
import type { Mark } from './describe'

defineProps<{ mark: Mark }>()
const icons: Partial<Record<Mark, string>> = { needs: 'i-lucide-hand', done: 'i-lucide-check', fail: 'i-lucide-triangle-alert', pause: 'i-lucide-pause', off: 'i-lucide-x' }
</script>

<template>
  <span class="grid size-[1.1em] shrink-0 place-items-center" aria-hidden="true" :data-map-mark="mark">
    <UIcon v-if="icons[mark]" :name="icons[mark]" class="size-full" />
    <span v-else class="size-[0.62em] rounded-full" :class="mark === 'run' ? 'bg-current' : 'border-[1.5px] border-current'" />
  </span>
</template>

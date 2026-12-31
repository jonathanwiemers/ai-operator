<script setup lang="ts">
// The sign of a card's state on the live map: a shape each, so the colour is
// never the only thing that tells. The word stands beside it or in the name of
// the card.
import UIcon from '@nuxt/ui/components/Icon.vue'
import type { Mark } from './describe'

defineProps<{ mark: Mark }>()
const icons: Partial<Record<Mark, string>> = { needs: 'i-lucide-hand', slow: 'i-lucide-hourglass', done: 'i-lucide-check', pause: 'i-lucide-pause', off: 'i-lucide-x', idle: 'i-lucide-minus' }
</script>

<template>
  <span class="grid size-[1.1em] shrink-0 place-items-center" aria-hidden="true" :data-map-mark="mark">
    <UIcon v-if="icons[mark]" :name="icons[mark]" class="size-full" />
    <!-- Lucide has an exclamation mark only inside another shape. -->
    <svg v-else-if="mark === 'fail'" viewBox="0 0 24 24" class="size-full" fill="none" stroke="currentColor" stroke-width="3.5" stroke-linecap="round"><path d="M12 4v9M12 19.500v.01" /></svg>
    <span v-else class="size-[56%] rounded-full" :class="mark === 'run' ? 'bg-current' : 'border-[1.5px] border-current'" />
  </span>
</template>

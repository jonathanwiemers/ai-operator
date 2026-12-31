<script setup lang="ts">
// The buttons in the bar on top of the live map, also over a page on it: whether
// it is up to date, what needs the owner, Talk and Find. More of them are the
// slot's.
import UButton from '@nuxt/ui/components/Button.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { computed } from 'vue'
import type { MapSnapshot } from '../generated/views'
import MapHealth from './MapHealth.vue'

const props = defineProps<{ map: MapSnapshot | null; connected: boolean; now: number; needs: number; panel: boolean }>()
const emit = defineEmits<{ need: [keys: boolean]; talk: []; find: [] }>()
const word = computed(() => (props.needs ? `${props.needs} ${props.needs === 1 ? 'needs' : 'need'} you` : 'Nothing needs you'))
// The bar scrolls when its buttons do not fit, for the keyboard too.
const onControl = (e: FocusEvent) => {
  const on = e.target as HTMLElement
  if (on.matches(':focus-visible')) on.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}
</script>

<template>
  <div class="controls pointer-events-auto ms-auto flex h-11 min-w-0 items-center overflow-x-auto rounded-lg border border-(--border-strong) bg-(--surface) px-0.5 *:shrink-0 *:scroll-mx-4" role="group" aria-label="Map controls" @focusin="onControl">
    <MapHealth :problems="map?.problems ?? null" :connected="connected" :now="now" />
    <UButton color="neutral" variant="ghost" :disabled="!needs" :aria-label="word" data-map-needs @click="emit('need', !$event.detail)">
      <span class="size-2.5 shrink-0 rounded-sm" :class="needs ? 'bg-(--accent-2)' : 'bg-(--border-strong)'" aria-hidden="true" />
      <span class="max-tablet:hidden">{{ word }}</span>
      <span class="tablet:hidden">{{ needs }}</span>
    </UButton>
    <UTooltip text="Talk (T)">
      <UButton color="neutral" variant="ghost" icon="i-lucide-message-square" aria-label="Talk" :aria-expanded="panel" class="max-tablet:min-w-11 max-tablet:justify-center" data-map-talk-button @click="emit('talk')" />
    </UTooltip>
    <UTooltip text="Find (/)">
      <UButton color="neutral" variant="ghost" icon="i-lucide-search" aria-label="Find on the map" aria-haspopup="dialog" @click="emit('find')" />
    </UTooltip>
    <slot />
  </div>
</template>

<style scoped>
/* A shade at the end of the bar where more buttons are: it stays, and the
   surface over it scrolls with them. */
.controls {
  background:
    linear-gradient(to right, var(--surface) 50%, transparent) left / 2.5rem 100% no-repeat local,
    linear-gradient(to left, var(--surface) 50%, transparent) right / 2.5rem 100% no-repeat local,
    linear-gradient(to right, var(--border-strong), transparent) left / 1.25rem 100% no-repeat scroll,
    linear-gradient(to left, var(--border-strong), transparent) right / 1.25rem 100% no-repeat scroll,
    var(--surface);
}
</style>

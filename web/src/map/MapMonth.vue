<script setup lang="ts">
// A month of finished milestones on the shelf of a project's map: its name and how many
// they are. The newest one is open, and another opens and closes like a fold.
import UIcon from '@nuxt/ui/components/Icon.vue'
import type { ShelfFace } from './face'
import MapPaper from './MapPaper.vue'

defineProps<ShelfFace>()
</script>

<template>
  <MapPaper :id="card.id" :room="room" middle class="px-2">
    <template #header>
      <span class="flex w-full items-center gap-1.5" :style="{ height: `${room.h}px` }">
        <UIcon v-if="!card.monthInfo?.newest" :name="card.monthInfo?.open ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'" class="size-4 shrink-0 text-(--text-2)" />
        <span class="truncate text-map font-semibold">{{ card.title }}</span>
        <span class="shrink-0 text-map-note text-(--text-2)">· {{ text.word }}</span>
      </span>
    </template>
  </MapPaper>
</template>

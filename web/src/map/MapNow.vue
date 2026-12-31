<script setup lang="ts">
// What happens in a milestone now, in a free part of it, while the tile of that
// issue has no room to say it: its title, what its agent does and for how long.
// It is a second picture of the tile, so a click on it goes there, and neither
// the keyboard nor a screen reader meets it. What does not fit whole wraps into
// a column nobody sees, as in MapPaper.vue.
import { computed } from 'vue'
import type { MapCard } from '../generated/views'
import { describe, workOf } from './describe'
import { plainClick } from './face'
import type { Area } from './places'

const props = defineProps<{ card: MapCard; agent?: MapCard; area: Area; now: number }>()
const emit = defineEmits<{ open: [card: MapCard, e: MouseEvent] }>()
const style = computed(() => ({ left: `${props.area.x * 100}%`, top: `${props.area.y * 100}%`, width: `${props.area.w * 100}%`, height: `${props.area.h * 100}%` }))
const work = computed(() => workOf(props.agent, props.now))
</script>

<template>
  <div class="absolute" :style="style">
    <RouterLink :to="{ name: 'map', query: { at: card.id } }" class="pointer-events-auto flex max-h-full flex-col flex-wrap content-start gap-x-8 gap-y-1 overflow-clip rounded-lg border border-(--border-strong) bg-(--surface) px-3.5 py-2.5 text-(--text)! no-underline! *:w-full *:shrink-0" tabindex="-1" aria-hidden="true" draggable="false" data-map-now @click="plainClick($event) && emit('open', card, $event)">
      <span class="text-map text-(--tone-progress-fg)">Now</span>
      <span class="line-clamp-2 text-map-title font-medium [overflow-wrap:anywhere]">{{ card.title }}</span>
      <span class="line-clamp-2 text-map text-(--text-2) [overflow-wrap:anywhere]">{{ work.doing || describe(card, now).line }}</span>
      <span v-if="work.time" class="truncate font-mono text-map-note text-(--text-2)">{{ work.time }}</span>
    </RouterLink>
  </div>
</template>

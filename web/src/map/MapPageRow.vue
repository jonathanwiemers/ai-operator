<script setup lang="ts">
// An issue on the page of its milestone: a tile in the colour of its state, dashed
// while it has not begun. All of it leads to its page,
// or to where to says.
import { computed, inject } from 'vue'
import { useRoute, type RouteLocationRaw } from 'vue-router'
import Markdown from '../components/Markdown.vue'
import type { MapCard } from '../generated/views'
import { insideKey, pageAt } from './address'
import type { CardText } from './describe'
import { stateLook } from './face'
import MapSeal from './MapSeal.vue'

// about is what it is for or what it changed, note what it does, waits for or
// went out with.
const props = defineProps<{ card: MapCard; text: CardText; about?: string; note: string; planned?: boolean; to?: RouteLocationRaw }>()
const route = useRoute()
const inside = inject(insideKey, undefined)
const solid = computed(() => ['run', 'slow', 'needs', 'fail'].includes(props.text.mark))
</script>

<template>
  <li class="relative grid grid-cols-[1.5rem_minmax(0,1fr)_auto] gap-x-3 rounded-lg border px-4 py-3" :class="[stateLook[text.mark], solid ? 'border-transparent bg-(--fill) text-(--ink) [--link:currentColor]' : planned ? 'border-dashed border-(--map-rest)' : 'border-(--border) bg-(--surface)']" :data-map-page-row="card.id">
    <MapSeal kind="issue" :mark="text.mark" :inked="solid" class="mt-0.5 h-6" />
    <div class="grid min-w-0 gap-1">
      <RouterLink :to="to ?? pageAt(card.id, 'page', { inside, list: route.query.view === 'list' })" class="font-semibold text-inherit [overflow-wrap:anywhere] after:absolute after:inset-0 after:rounded-lg" :aria-label="`${text.ref} ${card.title}, ${text.word}`">{{ card.title }}</RouterLink>
      <span v-if="about" class="line-clamp-3 text-sm"><Markdown :text="about" mode="inline" /></span>
      <span class="text-meta" :class="!solid && 'text-(--text-2)'">{{ note }}</span>
    </div>
    <span class="font-mono text-meta" :class="!solid && 'text-(--text-2)'">{{ text.ref }}</span>
  </li>
</template>

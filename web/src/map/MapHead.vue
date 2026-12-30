<script setup lang="ts">
// The first row of a card on the live map: its number, its state, and close by
// its links. What is given stands before the links.
import { computed } from 'vue'
import { markOf } from './describe'
import { markText, type Face, type Room } from './face'
import MapLinks from './MapLinks.vue'
import MapMark from './MapMark.vue'

// links: with the links to its page and to GitLab, in a card of that size.
// solid: on what is orange. bare: without the state, which the place says.
const props = defineProps<{ face: Pick<Face, 'card' | 'text' | 'step'>; links?: Room; solid?: boolean; bare?: boolean }>()
const mark = computed(() => markOf(props.face.card, props.face.text.tone))
</script>

<template>
  <span class="shrink-0 font-mono text-map-note" :class="!solid && 'text-(--text-2)'">{{ face.text.ref || face.text.kind }}</span>
  <span v-if="!bare" class="flex min-w-0 items-center gap-1 text-map-note" :class="!solid && markText[mark]">
    <MapMark :mark="mark" />
    <span class="truncate" :class="solid && 'font-medium'">{{ face.text.word }}</span>
  </span>
  <span class="ms-auto flex shrink-0 items-center gap-1.5">
    <slot />
    <MapLinks v-if="links" :card="face.card" :step="face.step" :room="links" />
  </span>
</template>

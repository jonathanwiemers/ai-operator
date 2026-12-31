<script setup lang="ts">
// The first row of a card on the live map: its seal, its number, its state, and
// close by its links. What is given stands before the links.
import { stateLook, type Face, type Room } from './face'
import MapLinks from './MapLinks.vue'
import MapMark from './MapMark.vue'
import MapSeal from './MapSeal.vue'

// links: with the links to its page and to GitLab, in a card of that size.
// bare: without the state, which the place says. seal: with its seal, where
// nothing else has it.
defineProps<{ face: Pick<Face, 'card' | 'text' | 'step'>; links?: Room; bare?: boolean; seal?: boolean }>()
</script>

<template>
  <MapSeal v-if="seal" :kind="face.card.kind" :mark="face.text.mark" class="h-6" />
  <span v-if="face.text.ref || face.text.kind" class="shrink-0 text-map-note text-(--text-2)" :class="face.text.ref && 'font-mono'">{{ face.text.ref || face.text.kind }}</span>
  <!-- A word that does not fit whole wraps into a row nobody sees; its sign stays. -->
  <span v-if="!bare" class="flex h-[1.3em] min-w-[1.1em] flex-wrap content-start items-center gap-x-1 gap-y-2 overflow-clip text-map-note text-(--word)" :class="stateLook[face.text.mark]" data-map-state>
    <MapMark :mark="face.text.mark" />
    <span class="whitespace-nowrap">{{ face.text.word }}</span>
  </span>
  <span class="ms-auto flex shrink-0 items-center gap-1.5">
    <slot />
    <MapLinks v-if="links" :card="face.card" :step="face.step" :room="links" />
  </span>
</template>

<script setup lang="ts">
// The paper of a card on the live map: a header, a body and a footer. It is as
// high as what it says, at most as high as the card's place, and tells the
// canvas so (MapCanvas.vue): the edge, the lines and the click area end where
// the paper does. It keeps the width it was laid out for while the zoom
// changes. A line of text that does not fit whole is left out: it wraps into a
// column nobody sees, and what is there is no target (hideCut). What the owner
// has to do therefore stands right below the header. The card one reads is cut
// nowhere. fill: as high as its place, for a small tile. middle: a single row or
// a tile, which stays in the middle of its card while the zoom changes.
import { inject, onBeforeUnmount, onMounted, onUpdated, useTemplateRef } from 'vue'
import { hideCut, papersKey, type Room } from './face'

const props = defineProps<{ id: string; room: Room; fill?: boolean; middle?: boolean }>()
const papers = inject(papersKey)
const el = useTemplateRef<HTMLElement>('el')
onMounted(() => papers?.add(el.value!, props.id))
onUpdated(() => hideCut(el.value!))
onBeforeUnmount(() => papers?.drop(el.value!, props.id))
</script>

<template>
  <div ref="el" class="absolute left-0 flex flex-col flex-wrap content-start gap-x-12 overflow-clip *:w-full *:shrink-0" :style="{ width: `${room.w}px`, maxHeight: room.whole ? undefined : `${room.h}px`, minHeight: fill ? `${room.h}px` : undefined }" :class="middle ? 'top-1/2 -translate-y-1/2' : 'top-0'" data-map-paper :data-middle="middle || undefined">
    <header class="flex min-w-0 items-center gap-2"><slot name="header" /></header>
    <slot />
    <footer v-if="$slots.footer" class="empty:hidden"><slot name="footer" /></footer>
  </div>
</template>

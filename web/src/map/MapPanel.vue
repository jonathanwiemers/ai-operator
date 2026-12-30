<script setup lang="ts">
// The frame of the live map's panel (docs/specs/desk-live-map.spec.md, "A. Act
// on the map"): from 1180 px a column on the right over the map or beside the
// list, below it a sheet from the right. MapPanelBody is what is in it; Map.vue
// opens and closes it.
import { defineAsyncComponent } from 'vue'

defineProps<{ open: boolean; sheet: boolean }>()
const emit = defineEmits<{ close: []; closed: [] }>()
const USlideover = defineAsyncComponent(() => import('@nuxt/ui/components/Slideover.vue'))

// The focus goes where the body puts it, and back to the card (closed).
const noFocus = (e: Event) => e.preventDefault()
// An input method takes its own Escape.
const onEscapeKeyDown = (e: KeyboardEvent) => e.isComposing && e.preventDefault()
function onClosed(e: Event) {
  e.preventDefault()
  emit('closed')
}
</script>

<template>
  <USlideover
    v-if="sheet"
    :open="open"
    side="right"
    title="Act on the card"
    description="What needs you, and who reads your message"
    :content="{ onOpenAutoFocus: noFocus, onCloseAutoFocus: onClosed, onEscapeKeyDown }"
    :ui="{ overlay: 'z-40', content: 'z-40 w-full max-w-none tablet:w-[min(440px,88vw)] pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] pr-[env(safe-area-inset-right)]' }"
    @update:open="(v: boolean) => v || emit('close')"
  >
    <template #content><slot /></template>
  </USlideover>
  <section v-else-if="open" class="fixed inset-y-0 right-0 z-30 flex w-100 border-l border-(--border-strong) bg-(--surface)" aria-label="Act on the card">
    <slot />
  </section>
</template>

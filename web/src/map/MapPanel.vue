<script setup lang="ts">
// The frame of the live map's panel (docs/specs/desk-live-map.spec.md, "A. Act
// on the map"): from 1180 px a column on the right over the map or beside the
// list, below it a sheet from the right. MapPanelBody is what is in it; Map.vue
// opens and closes it. Its body waits for who is signed in.
import { defineAsyncComponent } from 'vue'
import { session } from '../api'
import MapPanelLoading from './MapPanelLoading.vue'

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
    :ui="{ overlay: 'z-40', content: 'z-40 w-full max-w-none tablet:w-[min(440px,88vw)] pt-[env(safe-area-inset-top)] pb-[max(env(safe-area-inset-bottom),var(--keyboard-inset,0px))] pr-[env(safe-area-inset-right)]' }"
    @update:open="(v: boolean) => v || emit('close')"
  >
    <template #content><slot v-if="session.me" /><MapPanelLoading v-else sheet @close="emit('close')" /></template>
  </USlideover>
  <section v-else-if="open" class="fixed inset-y-0 right-0 z-30 flex w-[400px] border-l border-(--border-strong) bg-(--surface)" aria-label="Act on the card">
    <slot v-if="session.me" />
    <MapPanelLoading v-else class="self-start flex-1" :sheet="false" @close="emit('close')" />
  </section>
</template>

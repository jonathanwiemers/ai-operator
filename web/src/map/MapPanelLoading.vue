<script setup lang="ts">
// The live map's panel until the Desk knows who is signed in: the texts one
// types are kept by user (drafts.ts). It has the header of MapPanelBody, so
// nothing moves.
import UButton from '@nuxt/ui/components/Button.vue'
import { onMounted, useTemplateRef } from 'vue'

const props = defineProps<{ sheet: boolean }>()
const emit = defineEmits<{ close: [] }>()
const title = useTemplateRef<HTMLElement>('title')
onMounted(() => props.sheet && title.value?.focus({ preventScroll: true }))
</script>

<template>
  <header class="flex items-start gap-2 border-b border-(--border) py-3 ps-4 pe-2" data-map-panel-loading>
    <div class="grid min-w-0 flex-1 gap-1">
      <p class="m-0 text-map-note" aria-hidden="true">&nbsp;</p>
      <h2 ref="title" tabindex="-1" class="m-0 text-map-title font-medium focus:outline-none" role="status">Loading…</h2>
    </div>
    <UButton color="neutral" variant="ghost" icon="i-lucide-x" aria-label="Close" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" @click="emit('close')" />
  </header>
</template>

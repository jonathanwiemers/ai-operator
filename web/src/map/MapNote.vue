<script setup lang="ts">
// A line of the shelf on a project's map that is no card: what it waits for, or why
// something is not there.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed } from 'vue'
import type { NoteKind } from './past'

const props = defineProps<{ says: NoteKind; project: string }>()
const emit = defineEmits<{ again: [] }>()
const words: Record<NoteKind, string> = {
  idle: 'Nothing runs in this project now.',
  empty: 'Nothing is here yet.',
  loading: 'The past is loading…',
  failed: 'The past did not load.',
  noHistory: 'Older finished milestones are missing: they need the history database.',
  more: 'Even older ones are only on the Desk.',
}
const older = computed(() => {
  const [namespace, name] = props.project.split('/') as [string, string]
  return { name: 'stream-project' as const, params: { namespace, name }, query: { tab: 'history' } }
})
</script>

<template>
  <div class="flex items-center gap-3 px-2 text-map text-(--text-2)" :role="says === 'loading' || says === 'failed' ? 'status' : undefined" :data-map-note-line="says">
    <span class="line-clamp-2 min-w-0">{{ words[says] }}</span>
    <UButton v-if="says === 'failed'" class="min-h-6 shrink-0" size="xs" color="neutral" variant="outline" label="Try again" @click="emit('again')" />
    <UButton v-if="says === 'more'" class="min-h-6 shrink-0" size="xs" color="neutral" variant="outline" label="All finished milestones" :to="older" />
  </div>
</template>

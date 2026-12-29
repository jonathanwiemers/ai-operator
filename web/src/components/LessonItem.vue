<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import type { Tone } from '../format'
import type { LessonRow } from '../generated/views'
import { lessonAnchor, visible } from '../lessons'
import Badge from './Badge.vue'

// LessonItem is a row of To decide and of Results: a badge, the title, a line
// and what stands at its end (the slot aside), and its details once open. It is
// an <li> of a list with three columns. A row that was open once
// stays mounted. The title is untrusted: plain text, with hidden characters
// written out.
defineProps<{ row: LessonRow; badge: { label: string; tone: Tone }; line: string; open: boolean | undefined; linked: boolean }>()
const emit = defineEmits<{ toggle: [] }>()
</script>

<template>
  <li
    :id="lessonAnchor(row.id)"
    tabindex="-1"
    :aria-labelledby="`${lessonAnchor(row.id)}-title`"
    class="relative grid min-w-0 scroll-mt-4 grid-cols-[auto_minmax(0,1fr)] items-center gap-x-2 gap-y-1 py-3 text-sm transition-colors duration-300 motion-reduce:transition-none tablet:col-span-full tablet:grid-cols-subgrid tablet:items-start tablet:gap-x-4"
    :class="{ 'bg-(--tone-progress-bg)': linked }"
    :data-lesson="row.id"
    :data-lesson-state="row.state"
    :data-linked="linked || undefined"
  >
    <Badge :tone="badge.tone" class="w-fit" data-lesson-badge>{{ badge.label }}</Badge>
    <span v-if="$slots.aside" class="text-meta text-(--text-2) tabular-nums tablet:col-start-3 tablet:row-start-1 tablet:text-right"><slot name="aside" /></span>
    <div class="col-span-full row-start-2 grid min-w-0 gap-0.5 tablet:col-span-1 tablet:col-start-2 tablet:row-start-1">
      <!-- On a phone the chevron stands in the first line, still part of the button. -->
      <UButton
        color="neutral"
        variant="link"
        class="min-h-11 min-w-0 justify-between p-0 text-left font-semibold text-(--text) tablet:min-h-0"
        :ui="{ trailingIcon: 'max-tablet:absolute max-tablet:top-3 max-tablet:right-0' }"
        :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
        :aria-expanded="!!open"
        data-lesson-toggle
        @click="emit('toggle')"
      >
        <span :id="`${lessonAnchor(row.id)}-title`" class="min-w-0 wrap-anywhere">{{ visible(row.title) }}</span>
      </UButton>
      <p class="m-0 min-w-0 text-meta text-(--text-2) wrap-anywhere" data-lesson-line>{{ line }}</p>
    </div>
    <div v-if="open !== undefined" v-show="open" class="col-span-full grid min-w-0 gap-3 pt-2 tablet:col-span-1 tablet:col-start-2" data-lesson-details><slot /></div>
  </li>
</template>

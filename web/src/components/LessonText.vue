<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
import type { LessonRow } from '../generated/views'
import { hidesText, visible } from '../lessons'
import LessonEvidenceList from './LessonEvidenceList.vue'

// LessonText: what a proposal changes, and why with its evidence; part shows
// only one of the two. An owner approves the exact text, so the change shows
// as it is, in wrapped lines (D1170-P2). All of it is untrusted: plain text
// only, with hidden characters written out (visible). The warning about them
// covers the title and the why too, and stands with the change.
defineProps<{ row: LessonRow; part?: 'change' | 'why' }>()
const label = 'text-xs font-semibold text-(--text-3)'
</script>

<template>
  <template v-if="part !== 'why'">
    <UAlert
      v-if="hidesText(row)"
      :color="alertColor('warning')"
      variant="subtle"
      icon="i-lucide-triangle-alert"
      description="This proposal has characters that are normally invisible. They are written as \u{…} here. Check them before you accept: they can hide instructions."
      data-lesson-hidden
    />
    <div class="grid min-w-0 gap-1">
      <span :class="label">The change</span>
      <ul class="m-0 list-none p-0 font-mono text-xs [overflow-wrap:anywhere]" aria-label="Changes">
        <li v-for="f in row.files" :key="f">{{ visible(f) }}</li>
      </ul>
      <pre class="m-0 min-w-0 rounded-(--radius-sm) border border-(--border) bg-(--surface-2) p-3 font-mono text-xs [overflow-wrap:anywhere] whitespace-pre-wrap" data-lesson-change>{{ visible(row.change) }}</pre>
    </div>
  </template>
  <template v-if="part !== 'change'">
    <div class="grid min-w-0 gap-1">
      <span :class="label">Why</span>
      <p class="m-0 min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]">{{ visible(row.why) }}</p>
    </div>
    <div class="grid min-w-0 gap-1">
      <span :class="label">Evidence</span>
      <LessonEvidenceList :evidence="row.evidence" label="Evidence" refs data-lesson-evidence />
    </div>
  </template>
</template>

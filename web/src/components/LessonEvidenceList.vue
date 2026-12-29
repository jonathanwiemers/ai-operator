<script setup lang="ts">
import type { LessonEvidence } from '../generated/views'
import { evidenceLabel, visible } from '../lessons'
import ExtLink from './ExtLink.vue'

// LessonEvidenceList: evidence of a lesson with its links, untrusted plain
// text. refs shows each item's name in its run's digest, which only the
// proposal's own evidence has in common.
defineProps<{ evidence: readonly LessonEvidence[]; label: string; refs?: boolean }>()
</script>

<template>
  <ul class="m-0 grid list-none gap-1.5 p-0" :aria-label="label">
    <li v-for="(e, n) in evidence" :key="n" class="min-w-0 wrap-anywhere">
      <span class="text-(--text-2)"><template v-if="refs">{{ e.ref }} · </template>{{ evidenceLabel(e) }}:</span> {{ visible(e.text) }}
      <span class="inline-flex flex-wrap gap-x-2 text-xs">
        <ExtLink v-for="m in e.milestones" :key="`m${m.iid}`" :href="m.webURL" class="min-h-6">%{{ m.iid }}</ExtLink>
        <ExtLink v-for="i in e.issues" :key="`i${i.iid}`" :href="i.webURL" class="min-h-6">#{{ i.iid }}</ExtLink>
      </span>
    </li>
  </ul>
</template>

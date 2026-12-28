<script setup lang="ts">
import { computed } from 'vue'
import type { LessonRow } from '../generated/views'
import { lessonAnchor, lessonBadge, lessonFigures, metricLabel, targetLabel, visible } from '../lessons'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import LessonText from './LessonText.vue'
import RelTime from './RelTime.vue'

// LessonCard: one proposal of the Lessons page, with its change, why and
// evidence (LessonText). Title and reason are untrusted: plain text only, with
// hidden characters written out (visible).
// linked: a #lesson-<id> link opened this one, a short highlight. The slot
// holds what the caller may do with an open one.
const props = defineProps<{ row: LessonRow; linked?: boolean }>()
const badge = computed(() => lessonBadge(props.row))
const figures = computed(() => lessonFigures(props.row))
const label = 'text-xs font-semibold text-(--text-3)'
const text = 'm-0 min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]'
</script>

<template>
  <article
    :id="lessonAnchor(row.id)"
    tabindex="-1"
    :aria-labelledby="`${lessonAnchor(row.id)}-title`"
    class="grid min-w-0 scroll-mt-4 gap-3 py-4 text-sm outline-offset-4 transition-colors duration-300 motion-reduce:transition-none"
    :class="{ 'bg-(--tone-progress-bg)': linked }"
    :data-lesson="row.id"
    :data-lesson-state="row.state"
    :data-linked="linked || undefined"
  >
    <header class="grid min-w-0 gap-1">
      <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
        <h2 :id="`${lessonAnchor(row.id)}-title`" class="m-0 min-w-0 text-base font-semibold [overflow-wrap:anywhere]">{{ visible(row.title) }}</h2>
        <Badge :tone="badge.tone">{{ badge.label }}</Badge>
      </div>
      <p class="m-0 text-meta text-(--text-2) [overflow-wrap:anywhere]">{{ row.project }} · {{ targetLabel(row.target) }} · proposed <RelTime :time="row.createdAt" /></p>
    </header>

    <div v-if="row.state !== 'open'" class="grid min-w-0 gap-1 rounded-(--radius-sm) bg-(--surface-2) px-3 py-2 text-(--text)" data-lesson-decision>
      <p class="m-0 [overflow-wrap:anywhere]">
        {{ badge.label }}<template v-if="row.decidedBy"> by {{ row.decidedBy }}</template>{{ ' ' }}<RelTime v-if="row.decidedAt" :time="row.decidedAt" />
        <template v-if="row.issue"> · <ExtLink :href="row.issue.webURL" data-lesson-issue>#{{ row.issue.iid }}</ExtLink></template>
        <template v-else-if="row.state === 'accepted'"> · its issue is not recorded yet</template>
      </p>
      <p v-if="row.reason" :class="text" data-lesson-reason>Reason: {{ visible(row.reason) }}</p>
      <template v-if="figures">
        <p class="m-0" data-lesson-before>Before: {{ figures.before }}</p>
        <p class="m-0" data-lesson-after>After: {{ figures.after }}</p>
      </template>
    </div>

    <LessonText :row="row" />
    <p v-if="row.metric" class="m-0" data-lesson-metric><span :class="label">Should improve</span> {{ metricLabel(row.metric) }}</p>
    <slot />
  </article>
</template>

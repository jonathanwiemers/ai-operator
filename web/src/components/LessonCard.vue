<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { computed } from 'vue'
import { alertColor } from '../badgeTone'
import type { LessonRow } from '../generated/views'
import { evidenceLabel, hidesText, lessonAnchor, lessonBadge, lessonFigures, metricLabel, targetLabel, visible } from '../lessons'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import RelTime from './RelTime.vue'

// LessonCard: one proposal of the Lessons page. An owner approves the exact
// text, so the change shows as it is, in wrapped lines (D1170-P2). Title,
// files, change, why, evidence and reason are untrusted: plain text only,
// with hidden characters written out (visible).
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

    <UAlert
      v-if="hidesText(row)"
      :color="alertColor('warning')"
      variant="subtle"
      icon="i-lucide-triangle-alert"
      description="This proposal has characters that are normally invisible. They are written as \u{…} here. Check them before you accept: they can hide instructions."
      data-lesson-hidden
    />
    <div class="grid min-w-0 gap-1">
      <span :class="label">Changes</span>
      <ul class="m-0 list-none p-0 font-mono text-xs [overflow-wrap:anywhere]" aria-label="Changes">
        <li v-for="f in row.files" :key="f">{{ visible(f) }}</li>
      </ul>
      <pre class="m-0 min-w-0 rounded-(--radius-sm) border border-(--border) bg-(--surface-2) p-3 font-mono text-xs [overflow-wrap:anywhere] whitespace-pre-wrap" data-lesson-change>{{ visible(row.change) }}</pre>
    </div>
    <div class="grid min-w-0 gap-1">
      <span :class="label">Why</span>
      <p :class="text">{{ visible(row.why) }}</p>
    </div>
    <div class="grid min-w-0 gap-1">
      <span :class="label">Evidence</span>
      <ul class="m-0 grid list-none gap-1.5 p-0" aria-label="Evidence" data-lesson-evidence>
        <li v-for="e in row.evidence" :key="e.ref" class="min-w-0 [overflow-wrap:anywhere]">
          <span class="text-(--text-2)">{{ e.ref }} · {{ evidenceLabel(e) }}:</span> {{ visible(e.text) }}
          <span class="inline-flex flex-wrap gap-x-2 text-xs">
            <ExtLink v-for="m in e.milestones" :key="`m${m.iid}`" :href="m.webURL" class="min-h-6">%{{ m.iid }}</ExtLink>
            <ExtLink v-for="i in e.issues" :key="`i${i.iid}`" :href="i.webURL" class="min-h-6">#{{ i.iid }}</ExtLink>
          </span>
        </li>
      </ul>
    </div>
    <p v-if="row.metric" class="m-0" data-lesson-metric><span :class="label">Should improve</span> {{ metricLabel(row.metric) }}</p>
    <slot />
  </article>
</template>

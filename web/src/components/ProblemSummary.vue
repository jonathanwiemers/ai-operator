<script setup lang="ts">
import { computed } from 'vue'
import { confidenceText, handOverText, tryResults, type Fix } from '../problemSummary'
import type { ProblemReport } from '../types'
import ExtLink from './ExtLink.vue'
import Markdown from './Markdown.vue'
import ProblemFixes from './ProblemFixes.vue'
import RelTime from './RelTime.vue'

// ProblemSummary explains an open problem: why it is there and how sure that
// is, what was tried and how each try ended, what shows it, and the fixes the page has nowhere else
// (summaryFixes). What is wrong is the title of the card or thread around it.
// Every text is untrusted: markdown without HTML, links through ExtLink.
//
// canSend: the viewer may send commands, so a fix with one is a button (fix is
// emitted); else its command shows as text. sending: the key of the fix on its
// way.
const props = defineProps<{ report: ProblemReport; fixes?: Fix[]; canSend?: boolean; sending?: string | null }>()
const emit = defineEmits<{ fix: [f: Fix] }>()

const summary = computed(() => props.report.summary)
const unsure = computed(() => confidenceText(summary.value))
const asked = computed(() => handOverText(props.report))
const list = 'm-0 grid list-none gap-1.5 p-0'
</script>

<template>
  <div class="grid min-w-0 gap-2 wrap-anywhere [&_p]:m-0" data-problem-summary>
    <Markdown v-if="summary?.why" :text="summary.why" />
    <p v-if="unsure" class="font-medium text-(--tone-warning-fg)" data-confidence>{{ unsure }}</p>
    <ul v-if="summary?.evidence?.length" :class="list" class="text-meta" data-evidence>
      <li v-for="(e, i) in summary.evidence" :key="i" class="min-w-0">
        <ExtLink v-if="e.url" :href="e.url" nofollow class="min-h-6">{{ e.text }}</ExtLink>
        <Markdown v-else :text="e.text" />
      </li>
    </ul>
    <div v-if="report.tried.length" data-tried>
      <h3 class="my-1 text-sm">What was tried</h3>
      <ul :class="list" class="text-meta">
        <li v-for="(t, i) in report.tried" :key="i" class="min-w-0">
          <Markdown mode="inline" :text="t.what" />
          <span class="faint"> · </span><RelTime class="faint" :time="t.at" />
          <template v-if="tryResults[t.result ?? '']">
            <span class="faint"> · </span><b class="font-medium" :class="tryResults[t.result ?? '']!.class" data-try-result>{{ tryResults[t.result ?? '']!.text }}</b>
          </template>
          <ul v-if="t.steps?.length" class="muted m-0 list-none p-0 ps-3">
            <li v-for="(step, k) in t.steps" :key="k"><Markdown mode="inline" :text="step" /></li>
          </ul>
        </li>
      </ul>
    </div>
    <p v-if="asked || summary?.limits" class="muted text-meta" data-limits>
      {{ asked }} <Markdown v-if="summary?.limits" mode="inline" :text="summary.limits" />
    </p>
    <div v-if="fixes?.length">
      <h3 class="my-1 text-sm">Ways to fix it</h3>
      <ProblemFixes :fixes="fixes" :can-send="canSend" :sending="sending" @fix="emit('fix', $event)" />
    </div>
  </div>
</template>

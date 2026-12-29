<script setup lang="ts">
import { computed } from 'vue'
import { triesText } from '../problemSummary'
import type { ProblemReport } from '../types'
import Badge from './Badge.vue'
import RelTime from './RelTime.vue'

// ProblemProgress is what the operator or its pilot does about a problem now
// and how many tries are gone. It shows while no owner has to act, so it has
// no button. The step in the text is the runner's: plain text.
// plain: the page says beside it that the operator is on it.
const props = defineProps<{ progress: NonNullable<ProblemReport['progress']>; plain?: boolean }>()
const tries = computed(() => triesText(props.progress))
</script>

<template>
  <div class="grid min-w-0 gap-1 wrap-anywhere" data-problem-progress>
    <p class="m-0 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <Badge v-if="!plain" tone="info">Operator on it</Badge>
      <span class="min-w-0 font-medium">{{ progress.text }}</span>
      <RelTime v-if="progress.since" class="faint text-meta" :time="progress.since" />
    </p>
    <p class="muted m-0 text-meta">{{ tries }}</p>
  </div>
</template>

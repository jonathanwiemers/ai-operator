<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import type { JobDetail } from '../generated/views'
import { appName, callbackText, jobCost, jobDuration, jobSpan, promptNote, toolName, usd } from '../jobs'
import { visible } from '../lessons'
import { useNow } from '../live'
import ExtLink from './ExtLink.vue'

// JobDetails is an open row of the Jobs page. The texts of the app and its
// agent are untrusted: plain text, with hidden characters written out.
const props = defineProps<{ job: JobDetail }>()
const now = useNow()
const reading = ref(false)
// The runner reports turns and tools once, at the end: without turns nothing is
// known about the tools.
const facts = computed(() => {
  const j = props.job
  const ran = jobDuration(j, now.value)
  return [
    { label: 'Tools', value: j.tools.map((t) => `${visible(toolName(t.name))} ${t.calls}×`).join(', ') || (j.turns ? 'None used' : '—') },
    { label: 'Turns', value: j.turns || '—' },
    { label: 'Cost', value: `${jobCost(j) || '—'} of at most ${usd(j.maxCostUSD)}` },
    { label: 'Time', value: `${ran || '—'} of at most ${jobSpan(j.timeoutSeconds * 1000)}` },
    { label: 'Web search', value: j.webSearch ? 'Allowed' : 'Off' },
    { label: 'MCP server', value: j.mcpHost },
    { label: 'Callback', value: [callbackText(j), j.callbackError && visible(j.callbackError)].filter(Boolean).join(': ') },
  ]
})
</script>

<template>
  <div class="grid min-w-0 gap-3 text-sm">
    <p v-if="job.message" class="m-0 whitespace-pre-wrap wrap-anywhere" data-job-message>{{ visible(job.message) }}</p>
    <dl class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1">
      <template v-for="f in facts" :key="f.label">
        <dt class="text-(--text-3)">{{ f.label }}</dt>
        <dd class="m-0 min-w-0 wrap-anywhere tabular-nums">{{ f.value }}</dd>
      </template>
    </dl>
    <div v-if="job.prompt" class="min-w-0" data-job-prompt>
      <UButton color="neutral" variant="link" class="min-h-11 w-fit px-0 tablet:min-h-0" :trailing-icon="reading ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'" :aria-expanded="reading" @click="reading = !reading">Instructions</UButton>
      <p v-if="reading" class="m-0 mt-1 whitespace-pre-wrap wrap-anywhere text-(--text-2)">{{ visible(job.prompt) }}</p>
    </div>
    <p v-else class="m-0 text-meta text-(--text-3)" data-job-no-prompt>{{ promptNote(job) }}</p>
    <ExtLink v-if="job.link" :href="job.link" nofollow class="min-h-11 w-fit tablet:min-h-0" data-job-link>Open in {{ appName(job.client) }}</ExtLink>
  </div>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UProgress from '@nuxt/ui/components/Progress.vue'
import { computed } from 'vue'
import type { JobRow } from '../generated/views'
import { appName, jobBadge, jobCost, jobDuration, jobTitle, usd } from '../jobs'
import { visible } from '../lessons'
import { useNow } from '../live'
import Badge from './Badge.vue'
import RelTime from './RelTime.vue'

// JobItem is a row of the Jobs page: the state, the title, one line and the
// cost against its limit, and the details (the slot) while it is open. It is an
// <li> of a list with three columns; on a phone it has two lines. Title and
// message are untrusted: plain text, with hidden characters written out.
const props = defineProps<{ job: JobRow; open: boolean }>()
const emit = defineEmits<{ toggle: [] }>()
const now = useNow()
const badge = computed(() => jobBadge(props.job))
const spent = computed(() => jobCost(props.job))
const span = computed(() => jobDuration(props.job, now.value))
// Why a job failed or waits, cut to two lines. The details have it in full.
const reason = computed(() => (!props.open && (props.job.state === 'failed' || props.job.state === 'waiting') ? props.job.message : undefined))
const limit = computed(() => `${spent.value} of at most ${usd(props.job.maxCostUSD)}`)
</script>

<template>
  <li
    class="relative grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-center gap-x-2 py-2 text-sm tablet:col-span-full tablet:grid-cols-subgrid tablet:items-start tablet:gap-x-4 tablet:py-3"
    :aria-labelledby="`job-${job.uid}`"
    :data-job="job.uid"
    :data-job-state="job.state"
  >
    <Badge :tone="badge.tone" class="w-fit" data-job-badge>{{ badge.label }}</Badge>
    <UButton
      color="neutral"
      variant="link"
      class="min-h-11 min-w-0 justify-between p-0 text-left font-semibold text-(--text) tablet:col-start-2 tablet:min-h-0"
      :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
      :aria-expanded="open"
      data-job-toggle
      @click="emit('toggle')"
    >
      <span :id="`job-${job.uid}`" class="min-w-0 truncate tablet:whitespace-normal tablet:wrap-anywhere">{{ visible(jobTitle(job)) }}</span>
    </UButton>
    <div class="hidden w-24 gap-1 text-right text-meta text-(--text-2) tabular-nums tablet:col-start-3 tablet:row-start-1 tablet:grid" data-job-cost>
      <span>{{ spent }}</span>
      <UProgress v-if="job.costUSD !== undefined && job.maxCostUSD > 0" size="2xs" color="neutral" :model-value="Math.min(job.costUSD, job.maxCostUSD)" :max="job.maxCostUSD" :get-value-label="() => limit" />
    </div>
    <div class="col-span-full grid min-w-0 gap-0.5 text-meta text-(--text-2) tablet:col-span-1 tablet:col-start-2">
      <p class="m-0 min-w-0 wrap-anywhere tabular-nums" data-job-line>
        {{ appName(job.client) }} · {{ job.model }} · <RelTime :time="job.startedAt ?? job.createdAt" short /><template v-if="span"> · {{ span }}</template><span v-if="spent" class="tablet:hidden"> · {{ spent }}</span>
      </p>
      <p v-if="reason" class="m-0 line-clamp-2 min-w-0 wrap-anywhere" :class="{ 'text-(--tone-danger-fg)': job.state === 'failed' }" data-job-reason>{{ visible(reason) }}</p>
    </div>
    <div v-if="open" class="col-span-full min-w-0 pt-2 tablet:col-span-1 tablet:col-start-2" data-job-details><slot /></div>
  </li>
</template>

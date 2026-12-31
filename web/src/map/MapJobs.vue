<script setup lang="ts">
// The CI jobs of one pipeline on a page of the live map, a row each: the sign and
// the word of its state, its name with the way to its log, its stage and its time.
// Names and stages are untrusted text.
import { computed, onBeforeUpdate, onUpdated, useTemplateRef } from 'vue'
import ExtLink from '../components/ExtLink.vue'
import type { MapPipelineJobs } from '../generated/views'
import { stateLook } from './face'
import { jobRows } from './jobs'
import MapMark from './MapMark.vue'

const props = defineProps<{ pipeline: MapPipelineJobs; now: number; label: string }>()
const list = computed(() => jobRows(props.pipeline, props.now))

// A job that ends goes to another place, and an element that is moved loses the
// focus: it gets it back there.
const root = useTemplateRef<HTMLElement>('root')
let held: HTMLElement | null = null
onBeforeUpdate(() => {
  const at = document.activeElement
  held = at instanceof HTMLElement && root.value?.contains(at) ? at : null
})
onUpdated(() => {
  if (held?.isConnected && document.activeElement !== held) held.focus({ preventScroll: true })
})
</script>

<template>
  <ul ref="root" class="m-0 grid list-none gap-1 p-0" :aria-label="label" data-map-jobs>
    <li v-for="j in list.rows" :key="j.id" class="grid min-h-6 grid-cols-[1.25rem_minmax(0,1fr)_auto] items-baseline gap-x-2 max-tablet:min-h-11 max-tablet:content-center" :class="stateLook[j.mark]" :data-map-job="j.id" :data-job-state="j.mark">
      <MapMark :mark="j.mark" class="self-center text-(--word)" />
      <span class="flex min-w-0 flex-wrap items-baseline gap-x-2">
        <ExtLink v-if="j.url" :href="j.url" class="max-tablet:min-h-11"><span class="min-w-0 font-mono text-meta [overflow-wrap:anywhere]">{{ j.name }}</span><span class="sr-only">, its log on GitLab</span></ExtLink>
        <span v-else class="min-w-0 font-mono text-meta [overflow-wrap:anywhere]">{{ j.name }}</span>
        <span v-if="j.stage" class="text-meta text-(--text-2) [overflow-wrap:anywhere]">{{ j.stage }}</span>
      </span>
      <span class="text-end text-meta"><span class="text-(--word)">{{ j.word }}</span>{{ ' ' }}<span v-if="j.time" class="text-(--text-2)">{{ j.time }}</span></span>
    </li>
    <li v-if="list.more" class="text-meta text-(--text-2)" data-map-jobs-more>
      <ExtLink v-if="pipeline.url" :href="pipeline.url">{{ list.more }} more on GitLab</ExtLink>
      <template v-else>{{ list.more }} more on GitLab</template>
    </li>
  </ul>
</template>

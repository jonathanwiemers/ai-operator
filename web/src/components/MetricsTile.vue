<script setup lang="ts" generic="K extends PartName">
// A stat tile on top of a Metrics tab (docs/contributing/web-ui.md, "Metrics
// page"), of one request: a placeholder until its answer is there, "—" when
// it failed, dimmed while its figures are older than the tab's.
import USkeleton from '@nuxt/ui/components/Skeleton.vue'
import { computed, inject } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { isOld, partsKey, type Part, type PartData, type PartName } from '../metricsParts'
import type { MetricsTileView } from '../metricsTiles'
import SparkLine from '../ui/charts/SparkLine.vue'
import StatTile from './StatTile.vue'

const props = defineProps<{
  part: K
  label: string
  view: (data: PartData[K]) => MetricsTileView
  to?: RouteLocationRaw
}>()

const { parts, shown } = inject(partsKey)!
const part = computed(() => parts[props.part] as Part<PartData[K]>)
const old = computed(() => isOld(parts, shown.value, part.value))
const tile = computed<MetricsTileView | null>(() => {
  if (part.value.data) return props.view(part.value.data as PartData[K])
  return part.value.state === 'failed' ? { value: '—', sub: 'Could not be loaded' } : null
})
</script>

<template>
  <USkeleton v-if="!tile" class="h-30 tablet:h-24" aria-hidden="true" />
  <StatTile
    v-else
    :label="label"
    :to="to"
    :delta="tile.before?.text"
    :tone="old ? 'neutral' : tile.before?.tone"
    :sub="tile.sub"
    :aria-busy="old || undefined"
    :class="old && '[--text-2:var(--text-3)] [--text:var(--text-3)] [&_svg]:opacity-40'"
  >
    <span class="flex min-w-0 items-end justify-between gap-3">
      <span class="shrink-0" :class="{ italic: tile.unknown }">{{ tile.value }}</span>
      <SparkLine v-if="tile.spark" :values="tile.spark" />
    </span>
  </StatTile>
</template>

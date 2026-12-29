<script setup lang="ts">
// A small line without axes in a stat tile (docs/contributing/web-ui.md,
// "Charts"): the shape of a figure over the range. An SVG, not a canvas:
// it needs no Chart.js. The tile's text has the figures, so it is hidden from
// screen readers. A bucket without a value (null) is skipped; with fewer than
// two values there is no line.
import { computed } from 'vue'
import { sparkPoints } from '../../chartData'

const props = defineProps<{ values: (number | null)[] }>()
const points = computed(() => sparkPoints(props.values))
</script>

<template>
  <svg v-if="points" viewBox="0 0 100 24" preserveAspectRatio="none" class="h-6 w-full max-w-24 min-w-0 text-(--chart-1)" aria-hidden="true" data-spark>
    <polyline :points="points" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
  </svg>
</template>

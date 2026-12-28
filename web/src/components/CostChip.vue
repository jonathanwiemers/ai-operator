<script setup lang="ts">
import { computed } from 'vue'
import { costChip, costTooltip } from '../format'
import type { Cost } from '../types'

// CostChip shows what a project, milestone or task cost: "$12.34 · 1.2M
// tok", "n/a" when the cost is unknown, with the breakdown as its tooltip.
// On the type scale: 12 px (text-xs), --radius-sm corners, no shadow.
const props = defineProps<{ cost?: Cost | null }>()

const text = computed(() => costChip(props.cost))
</script>

<template>
  <span
    v-if="cost && text"
    class="inline-flex cursor-default h-5 items-center rounded-(--radius-sm) bg-(--surface-3) px-2 text-xs font-medium whitespace-nowrap text-(--text-2) tabular-nums"
    :class="{ italic: !cost.costKnown }"
    :title="costTooltip(cost)"
  >
    {{ text }}
  </span>
</template>

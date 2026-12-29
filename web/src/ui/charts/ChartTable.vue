<script setup lang="ts">
// A chart's table view (docs/contributing/web-ui.md, "Charts"): a row per bucket, a column per
// series, the total and the calls of unknown cost. The "Show as table" toggle shows
// it; hidden, it is visually hidden only, so screen readers always reach the
// values a canvas cannot give them. Without sum (a line chart's cumulative
// values) there is no total column; a value null (no point) is "–".
// notesLabel names the column of the chart's notes.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import { formatPercent, metered, unitFormat, unknownNote, type ChartUnit, type ChartView } from '../../chartData'
import DataList, { type DataListColumn } from '../DataList.vue'

const props = withDefaults(
  defineProps<{ chart: ChartView; label: string; unit?: ChartUnit; rowLabel?: string; sum?: boolean; notesLabel?: string }>(),
  { unit: 'usd', rowLabel: 'Period', sum: true, notesLabel: '' },
)

const open = ref(false)
// The open table shows its first rows, then "Show more"; the visually hidden one lists all.
const more = ref(false)
const format = computed(() => unitFormat(props.unit))

// Series keys may hold any character; the columns are numbered.
const columns = computed<DataListColumn[]>(() => [
  { key: 'bucket', label: props.rowLabel },
  ...props.chart.series.map((s, i) => ({ key: `s${i}`, label: s.label, numeric: true })),
  ...(props.sum ? [{ key: 'total', label: 'Total', numeric: true, class: 'font-semibold' }] : []),
  // Count and hours charts have no calls of unknown cost: no column.
  ...(metered(props.unit) || props.chart.notes ? [{ key: 'unknown', label: props.notesLabel || (props.unit === 'tokens' ? 'Not metered' : 'Unknown cost') }] : []),
])

const allRows = computed(() =>
  props.chart.labels.map((bucket, b) => {
    const row: Record<string, string> = { id: String(b), bucket }
    let total = 0
    props.chart.series.forEach((s, i) => {
      const v = s.values[b] ?? null
      if (!s.percent) total += v ?? 0
      row[`s${i}`] = v === null ? '–' : s.percent ? formatPercent(v) : format.value(v)
    })
    if (props.sum) row.total = format.value(total)
    row.unknown = props.chart.notes ? (props.chart.notes[b] ?? '') : unknownNote(props.chart.unknown[b] ?? 0)
    return row
  }),
)
const rows = computed(() => (open.value && !more.value ? allRows.value.slice(0, 20) : allRows.value))
</script>

<template>
  <div data-chart-table>
    <UButton
      :label="open ? 'Hide table' : 'Show as table'"
      icon="i-lucide-table"
      color="neutral"
      :variant="open ? 'soft' : 'outline'"
      size="sm"
      class="min-h-11 tablet:min-h-0"
      :aria-pressed="open"
      data-chart-table-toggle
      @click="open = !open"
    />
    <!-- Closed, the table is for screen readers only: it does not scroll
         and takes no keyboard stop. -->
    <div class="text-xs" :class="open ? 'mt-3' : 'sr-only [&>div]:overflow-visible'" role="group" :aria-label="label">
      <DataList :columns="columns" :rows="rows" :row-key="(r) => r.id!" scroll :tabbable="open" />
      <UButton v-if="open && !more && allRows.length > 20" label="Show more" variant="link" @click="more = true" />
    </div>
  </div>
</template>

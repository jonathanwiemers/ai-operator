<script setup lang="ts">
// A line with a dashed comparison line (docs/contributing/web-ui.md, "Charts"): series 0 is
// solid, series 1 the comparison, dashed and in its muted token. The
// Chart.js options of every such chart live here; the view passes the shaped
// data (chartData.ts's cumulativeMonth). Same options policy as
// StackedBars.vue: no animation, tooltips on hover and tap, fewer ticks on
// phones; the canvas is role="img" with the summary as its aria-label.
import './register'
import type { ChartData, ChartOptions } from 'chart.js'
import { computed, onBeforeUnmount, ref } from 'vue'
import { Line } from 'vue-chartjs'
import { unitFormat, type ChartUnit, type ChartView } from '../../chartData'
import { useChartColors } from './useChartColors'

const props = withDefaults(
  defineProps<{
    chart: ChartView
    // summary is the canvas's aria-label (chartData.ts's monthSummary).
    summary: string
    unit?: ChartUnit
    // points marks every value and joins the line over buckets without one
    // (few buckets, some empty); a cumulative line has neither.
    points?: boolean
    // title prefixes a tooltip's label ("Day 12").
    title?: string
  }>(),
  { title: '', unit: 'usd' },
)

const colors = useChartColors()
const format = computed(() => unitFormat(props.unit))
const font = getComputedStyle(document.body).fontFamily

// Fewer ticks below the tablet width (760 px, docs/contributing/design.md "Widths").
const phoneQuery = window.matchMedia('(max-width: 759.98px)')
const phone = ref(phoneQuery.matches)
const onPhone = (e: MediaQueryListEvent) => (phone.value = e.matches)
phoneQuery.addEventListener('change', onPhone)
onBeforeUnmount(() => phoneQuery.removeEventListener('change', onPhone))

const data = computed<ChartData<'line'>>(() => ({
  labels: props.chart.labels,
  datasets: props.chart.series.map((s, i) => {
    const color = colors.value.series[s.token]
    return {
      label: s.label,
      data: s.values,
      borderColor: color,
      backgroundColor: color,
      borderWidth: i === 0 ? 2.5 : 2,
      borderDash: s.dashed ? [6, 4] : [],
      pointRadius: props.points ? 3 : 0,
      pointHoverRadius: props.points ? 4 : 3,
      pointHitRadius: 6,
      spanGaps: props.points,
      // The solid line is drawn over the dashed one.
      order: i === 0 ? 0 : 1,
    }
  }),
}))

const options = computed<ChartOptions<'line'>>(() => {
  const c = colors.value
  const ticks = { color: c.muted, font: { family: font, size: 12 } }
  return {
    animation: false,
    responsive: true,
    maintainAspectRatio: false,
    // Hover and tap show both lines of the day.
    interaction: { mode: 'index', intersect: false },
    plugins: {
      tooltip: {
        backgroundColor: c.tooltipBg,
        borderColor: c.tooltipBorder,
        borderWidth: 1,
        titleColor: c.tooltipText,
        bodyColor: c.tooltipText,
        cornerRadius: 6,
        padding: { x: 10, y: 6 },
        footerColor: c.muted,
        titleFont: { family: font },
        bodyFont: { family: font },
        footerFont: { family: font, weight: 'normal' },
        // A line without a point that day (after today) has no line.
        filter: (item) => item.parsed.y !== null && item.parsed.y !== undefined,
        callbacks: {
          title: (items) => (items[0] ? `${props.title}${items[0].label}` : ''),
          label: (item) => ` ${item.dataset.label}: ${format.value(item.parsed.y ?? 0)}`,
          footer: (items) => (items[0] ? (props.chart.notes?.[items[0].dataIndex] ?? '') : ''),
        },
      },
    },
    scales: {
      x: {
        grid: { display: false },
        border: { color: c.grid },
        ticks: { ...ticks, maxRotation: 0, autoSkip: true, maxTicksLimit: phone.value ? 6 : 16 },
      },
      y: {
        beginAtZero: true,
        grid: { color: c.grid },
        border: { display: false },
        ticks: { ...ticks, maxTicksLimit: phone.value ? 4 : 6, callback: (v) => format.value(Number(v)) },
      },
    },
  }
})
</script>

<template>
  <!-- Chart.js fills the container: the height is fixed, the width follows it. -->
  <div class="relative h-60 min-w-0 tablet:h-72" data-chart-canvas>
    <Line role="img" :data="data" :options="options" :aria-label="summary" />
  </div>
</template>

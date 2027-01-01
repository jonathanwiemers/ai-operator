<script setup lang="ts">
// The last lines of an agent's live transcript, below a line that says what they are.
// Their room is the same with and without lines, so nothing around them moves when one
// comes. Each is cut to one row. They are no live region: a screen reader would be
// flooded.
import { computed } from 'vue'
import type { TranscriptStream } from '../transcriptStreams'
import { headOf, lastLines } from './transcriptLines'

// row is the height of a row.
const props = defineProps<{ stream: TranscriptStream | null; over: boolean; rows: number; row: string }>()
const lines = computed(() => lastLines(props.stream?.entries ?? [], props.rows))
const head = computed(() => headOf(props.stream, props.over))
</script>

<template>
  <div class="grid min-w-0 grid-cols-[minmax(0,1fr)] overflow-clip text-map" :style="{ gridTemplateRows: `repeat(${rows + 1}, ${row})` }" data-map-lines>
    <p class="m-0 truncate text-map-note leading-[1.47] text-(--text-2)" data-map-lines-head>{{ head }}</p>
    <p v-for="(line, n) in lines" :key="n" class="m-0 truncate" data-map-said>{{ line }}</p>
    <p v-if="!lines.length && head === 'Live transcript'" class="m-0 truncate text-(--text-2)">Waiting for the run…</p>
  </div>
</template>

<script setup lang="ts">
import { absTime, doneTime, relTime } from '../format'
import { useNow } from '../live'

// short writes the done form ("10m ago", "8 Dec", doneTime) instead of
// relTime's long one.
defineProps<{ time: string | undefined | null; short?: boolean }>()
const now = useNow()
</script>

<template>
  <time v-if="time" :datetime="time" :title="absTime(time)">{{ short ? doneTime(time, now) : relTime(time, now) }}</time>
  <span v-else class="faint">—</span>
</template>

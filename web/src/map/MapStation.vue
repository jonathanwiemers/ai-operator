<script setup lang="ts">
// One station of a track on the live map: a diamond on a thin line, and below
// it what it is. high is the height of the track, 16 px unless there is less:
// the diamond gets smaller with it. Stations stand side by side, so their lines make the track.
defineProps<{ look: 'done' | 'next' | 'later' | 'fail'; label: string; high?: number; note?: string; first?: boolean; last?: boolean }>()
const diamond = {
  done: 'border-(--tone-success-fg) bg-(--tone-success-fg)',
  next: 'border-(--tone-progress-fg) bg-(--surface)',
  later: 'border-(--map-rest) bg-(--surface)',
  fail: 'border-(--tone-danger-fg) bg-(--tone-danger-bg)',
}
</script>

<template>
  <div class="grid justify-items-center gap-1 text-center">
    <div class="relative grid w-full place-items-center" :style="{ height: `${high ?? 16}px` }">
      <span class="absolute top-1/2 h-px -translate-y-1/2 bg-(--border-strong)" :class="[first ? 'left-1/2' : 'left-0', last ? 'right-1/2' : 'right-0']" />
      <span class="relative aspect-square h-[62%] min-h-1 rotate-45 rounded-xs border-[1.5px]" :class="diamond[look]" :data-look="look" />
    </div>
    <span v-if="label" class="max-w-full truncate px-1 font-mono text-map-note" :class="look === 'fail' ? 'text-(--tone-danger-fg)' : 'text-(--text-2)'">{{ label }}</span>
    <span v-if="note" class="max-w-full truncate px-1 text-map-note text-(--text-2)">{{ note }}</span>
  </div>
</template>

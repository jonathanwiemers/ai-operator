<script setup lang="ts">
// One station of a track on the live map: a diamond on a thin line, and below
// it what it is. Stations stand side by side, so their lines make the track.
defineProps<{ look: 'done' | 'next' | 'later' | 'fail'; label: string; note?: string; first?: boolean; last?: boolean }>()
const diamond = {
  done: 'border-(--tone-success-fg) bg-(--tone-success-fg)',
  next: 'border-(--tone-progress-fg) bg-(--surface)',
  later: 'border-(--map-rest) bg-(--surface)',
  fail: 'border-(--tone-danger-fg) bg-(--tone-danger-bg)',
}
</script>

<template>
  <div class="grid justify-items-center gap-1 text-center">
    <div class="relative grid h-4 w-full place-items-center">
      <span class="absolute top-1/2 h-px -translate-y-1/2 bg-(--border-strong)" :class="[first ? 'left-1/2' : 'left-0', last ? 'right-1/2' : 'right-0']" />
      <span class="relative size-2.5 rotate-45 rounded-xs border-[1.5px]" :class="diamond[look]" :data-look="look" />
    </div>
    <span v-if="label" class="max-w-full truncate px-1 font-mono text-map-note" :class="look === 'fail' ? 'text-(--tone-danger-fg)' : 'text-(--text-2)'">{{ label }}</span>
    <span v-if="note" class="max-w-full truncate px-1 text-map-note text-(--text-2)">{{ note }}</span>
  </div>
</template>

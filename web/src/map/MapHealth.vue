<script setup lang="ts">
// The operator's version and health in the live map's top bar: one word, and
// on click the reasons, the newest release and how much of each engine's usage
// is gone.
import UButton from '@nuxt/ui/components/Button.vue'
import UPopover from '@nuxt/ui/components/Popover.vue'
import { computed } from 'vue'
import { aboutLine } from '../about'
import { session } from '../api'
import ExtLink from '../components/ExtLink.vue'
import type { MapProblem } from '../generated/views'
import { usageMeters } from '../railMeters'
import { problemText } from './describe'

const props = defineProps<{ problems: MapProblem[] | null; connected: boolean; now: number }>()
const reasons = computed(() => (props.problems ?? []).map((p) => problemText(p, props.now)))
const word = computed(() => (!props.connected ? 'Offline' : !props.problems ? 'Loading' : (reasons.value[0]?.word ?? 'Healthy')))
const dot = computed(() => (!props.connected || !props.problems ? 'bg-(--text-3)' : reasons.value.length ? 'bg-(--tone-danger-fg)' : 'bg-(--tone-success-fg)'))
const about = computed(() => (session.about ? aboutLine(session.about) : null))
const meters = computed(() => usageMeters(session.projects, props.now))
</script>

<template>
  <UPopover :content="{ align: 'end' }" :ui="{ content: 'z-40 w-80 max-w-[calc(100vw-2rem)] p-4 text-sm' }">
    <UButton color="neutral" variant="ghost" class="min-w-0 max-tablet:px-3" :aria-label="`Operator: ${word}${session.about ? `, version ${session.about.version}` : ''}`" data-map-health>
      <span class="size-2.5 shrink-0 rounded-full" :class="dot" aria-hidden="true" />
      <span class="truncate" :class="word === 'Healthy' && 'max-tablet:sr-only'">{{ word }}</span>
      <span v-if="session.about" class="text-(--text-2) max-desktop:sr-only">{{ session.about.version }}</span>
    </UButton>
    <template #content>
      <div class="grid gap-3" data-map-reasons>
        <p v-if="!connected" class="m-0">The connection to the Desk is lost. The map shows what was last known.</p>
        <p v-else-if="!reasons.length" class="m-0">The projects sync, and no limit is reached.</p>
        <ul v-else class="m-0 grid list-none gap-2 p-0">
          <li v-for="(r, i) in reasons" :key="i">
            <span class="font-semibold">{{ r.word }}</span><br />
            <span class="text-(--text-2)">{{ r.text }}</span>
          </li>
        </ul>
        <p v-if="about" class="m-0">
          <ExtLink :href="about.href">{{ about.text }}</ExtLink>
          <template v-if="about.note"><br /><span class="text-(--text-2)">{{ about.note }}</span></template>
        </p>
        <dl v-if="meters.length" class="m-0 grid grid-cols-[1fr_auto] gap-x-3 gap-y-1">
          <template v-for="m in meters" :key="m.key">
            <dt class="text-(--text-2)">{{ m.label }}</dt>
            <dd class="m-0 text-end tabular-nums" :title="m.title || m.resetTitle">{{ m.percent }} %<template v-if="m.reset"> · {{ m.reset.text }}</template></dd>
          </template>
        </dl>
      </div>
    </template>
  </UPopover>
</template>

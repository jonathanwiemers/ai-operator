<script setup lang="ts">
// An issue at work on the live map as one large card, with what works on it
// (docs/specs/desk-live-map.spec.md, "L2. The large card"): a band in the colour of
// its state, its steps, a large sign for the one it is at with what happens now, what
// that step says and, in a wide card, what the issue is for. What it says is in
// workCard.ts, and how much of it: the heights here are those of workShows. One that
// was merged while it was in view is drawn here too. The card one reads has the last lines
// of its transcript, for who may see it.
import UIcon from '@nuxt/ui/components/Icon.vue'
import { computed } from 'vue'
import { useTranscript } from '../useTranscript'
import { plain } from './describe'
import type { Face } from './face'
import { jobsTogether } from './jobs'
import MapCardNeeds from './MapCardNeeds.vue'
import MapLines from './MapLines.vue'
import MapLinks from './MapLinks.vue'
import MapMark from './MapMark.vue'
import MapPaper from './MapPaper.vue'
import MapRing from './MapRing.vue'
import MapSteps from './MapSteps.vue'
import { opensAfter, useIssueRun } from './useIssueRun'
import { detailRow, transcriptRows, workGap, workHeight, workShows, type WorkSaid } from './workCard'

const props = defineProps<Face & { said: WorkSaid }>()
const info = computed(() => props.card.issueInfo?.facts)
const needs = computed(() => props.card.needs ?? [])
const { of: transcript, over } = useIssueRun(() => props.card, () => !!props.room.whole)
const has = computed(() => ({ details: props.said.details.length, needs: needs.value.length > 0, lines: transcript.value ? transcriptRows : 0, goal: !!info.value?.goal, points: info.value?.acceptance?.length ?? 0 }))
// place is the room it takes. The card one reads may be higher, if it has more to say.
const place = computed(() => (props.room.whole ? { ...props.room, h: Math.min(props.room.h, Math.max(props.room.least ?? 0, workHeight(props.room, has.value))) } : props.room))
const shows = computed(() => workShows(place.value, has.value))
const { stream } = useTranscript(() => (shows.value?.lines ? transcript.value : null), opensAfter, () => !over.value)
const mark = computed(() => props.text.mark)
// Only what runs moves: not what is stuck, waits or needs its owner.
const runs = computed(() => mark.value === 'run' || mark.value === 'slow')
// In CI the sign is the ring of its jobs.
const jobs = computed(() => (props.said.at === 'ci' ? jobsTogether(props.card.pipelines) : undefined))
const icons = { write: 'i-lucide-pencil', review: 'i-lucide-eye', ci: 'i-lucide-list-checks', merge: 'i-lucide-git-merge', release: 'i-lucide-tag', over: 'i-lucide-check' }
const more = computed(() => (info.value?.acceptance?.length ?? 0) - (shows.value?.points ?? 0) + (info.value?.acceptanceLeftOut ?? 0))
const px = (lines: number) => `${lines * place.value.line}px`
</script>

<template>
  <MapPaper v-if="shows" :id="card.id" :room="place" fill>
    <template #header>
      <span class="flex w-full min-w-0 items-center gap-2 bg-(--fill) px-3 text-(--ink)" :style="{ height: `${shows.head}px` }" data-map-work-head>
        <MapMark :mark="mark" class="text-map" />
        <span class="shrink-0 font-mono text-map">{{ text.ref }}</span>
        <span class="min-w-0 truncate font-medium" :class="shows.links ? 'text-map-lead' : 'text-map-title'" data-map-name>{{ card.title }}</span>
        <span class="ms-auto shrink-0 text-map font-medium" data-map-state>{{ text.word }}</span>
        <span v-if="shows.links" class="flex shrink-0 items-center gap-1.5"><MapLinks :card="card" :step="step" :room="place" /></span>
      </span>
    </template>
    <div class="flex min-w-0 gap-5 overflow-clip px-3" :style="{ height: `${place.h - shows.head}px`, paddingTop: px(workGap) }">
      <div class="flex min-w-0 flex-1 flex-col *:shrink-0" :style="{ rowGap: px(workGap) }">
        <div class="flex min-w-0 items-center gap-2">
          <MapSteps :steps="said.steps" :mark="mark" :of="text.ref" :ring="shows.ring" :names="shows.names" />
          <span v-if="!shows.says" class="max-w-1/2 shrink-0 truncate text-map font-medium">{{ said.title }}</span>
        </div>
        <div v-if="shows.says" class="flex min-w-0 items-center gap-3" :style="{ height: `${shows.sign}px` }">
          <MapRing v-if="jobs" :jobs="jobs" :size="shows.sign" :moves="runs" class="aspect-square h-full shrink-0" data-map-sign />
          <span v-else class="relative grid h-full shrink-0 place-items-center" :style="{ width: `${shows.sign}px` }" aria-hidden="true" data-map-sign>
            <span v-if="runs" class="absolute inset-0 animate-[map-pulse_2.4s_ease-out_infinite] rounded-full bg-(--fill) opacity-0" />
            <span class="absolute inset-0 rounded-full bg-(--fill)" />
            <UIcon :name="said.at ? icons[said.at] : 'i-lucide-circle'" class="relative size-1/2 text-(--ink)" />
          </span>
          <span class="flex min-w-0 flex-col">
            <span class="truncate text-map-title font-semibold" :class="mark === 'fail' && 'text-(--word)'" data-map-now-step>{{ said.title || text.word }}</span>
            <span class="truncate text-map" data-map-now>{{ said.says }}{{ said.time && ' ' }}<span v-if="said.time" class="text-(--text-2)">{{ said.time }}</span></span>
          </span>
        </div>
        <MapCardNeeds v-if="shows.says && needs.length" :card="card" :needs="needs" :most="place.w >= place.line * 40 ? 2 : 1" wide class="flex-nowrap!" />
        <dl v-if="shows.details" class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 text-map" :style="{ gridAutoRows: `minmax(${px(detailRow)}, auto)` }" data-map-details>
          <template v-for="d in said.details.slice(0, shows.details)" :key="d.label">
            <dt class="text-map-note leading-[1.47] text-(--text-2)">{{ d.label }}</dt>
            <dd class="m-0 line-clamp-(--lines) self-start [overflow-wrap:anywhere]" :class="d.code && 'font-mono text-map-note'" :style="{ '--lines': shows.rows }">{{ plain(d.text) }}</dd>
          </template>
        </dl>
        <MapLines v-if="shows.lines" :stream="stream" :over="over" :rows="shows.lines" :row="px(detailRow)" />
      </div>
      <div v-if="shows.goal || shows.points" class="w-[32%] shrink-0 border-s border-(--border-strong) ps-4 text-map *:m-0" data-map-aim>
        <template v-if="shows.goal">
          <p class="text-map-note leading-[1.47] text-(--text-2)">Goal</p>
          <p class="line-clamp-(--lines) [overflow-wrap:anywhere]" :style="{ '--lines': shows.goal }" data-map-goal>{{ plain(info!.goal) }}</p>
        </template>
        <template v-if="shows.points">
          <p class="text-map-note leading-[1.47] text-(--text-2)" :class="!!shows.goal && 'mt-[0.5lh]!'">Done when</p>
          <ul class="list-disc ps-4" data-map-points><li v-for="(a, n) in info!.acceptance!.slice(0, shows.points)" :key="n"><span class="line-clamp-2 [overflow-wrap:anywhere]">{{ plain(a) }}</span></li></ul>
          <p v-if="more" class="text-(--text-2)">and {{ more }} more</p>
        </template>
      </div>
    </div>
  </MapPaper>
</template>

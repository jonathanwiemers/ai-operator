<script setup lang="ts">
// One card of the live map (docs/specs/desk-live-map.spec.md, "The look"): its
// link, its edge and its colour (docs/contributing/live-map-design.md). What it
// says is in a component per kind.
// MapCanvas gives its place and the room its face was laid out for. Texts are
// untrusted and cut: nothing scrolls in a card.
//
// The card's link lies below the face, which lets every click through but on
// its own buttons (pointer-events-auto). So no face may sit under the link,
// whatever stacks as one.
import { computed, inject, type Component } from 'vue'
import type { MapCard } from '../generated/views'
import { insideKey, mapAt } from './address'
import type { Step } from './camera'
import { comesAfter, describe, doneWords, type Segment } from './describe'
import { closeUp, plainClick, stateLook, unnamed, type Room } from './face'
import MapAgent from './MapAgent.vue'
import MapDraft from './MapDraft.vue'
import MapIssue from './MapIssue.vue'
import { needName } from '../needText'
import MapMerge from './MapMerge.vue'
import MapMerged from './MapMerged.vue'
import MapMark from './MapMark.vue'
import MapMilestone from './MapMilestone.vue'
import MapMonth from './MapMonth.vue'
import MapPast from './MapPast.vue'
import MapPipeline from './MapPipeline.vue'
import MapPlan from './MapPlan.vue'
import MapProject from './MapProject.vue'
import MapRelease from './MapRelease.vue'
import MapSeal from './MapSeal.vue'
import MapWork from './MapWork.vue'
import type { Parts } from './atWork'
import type { AnyCard } from './past'
import type { Form, Layout } from './places'
import { saidOf, workLabel, workShows } from './workCard'

const props = defineProps<{
  card: AnyCard
  form: Form
  step: Step
  room: Room
  now: number
  current: boolean
  // small: too small for a click or the focus, or covered; its milestone stands
  // for it.
  small: boolean
  marked: boolean
  hot: boolean
  connected: { word: string; cards: AnyCard[] }[]
  of?: string
  // lost are the cards it comes after without an arrow that says so.
  lost: AnyCard[]
  agent?: AnyCard
  // parts is what an issue at work took in.
  parts?: Parts
  bar?: Segment[]
  head?: number
  alone: boolean
  busy?: MapCard[]
  requirements?: MapCard[]
  // merged stands for the merged issues in this milestone while they are too
  // small to read.
  merged?: ReturnType<Layout['stands']['get']>
}>()
const emit = defineEmits<{ open: [card: AnyCard, e: MouseEvent] }>()

function onClick(e: MouseEvent) {
  if (plainClick(e)) emit('open', props.card, e)
}
const text = computed(() => describe(props.card, props.now))
// needs: it needs you, by an item on this card or, for a project, on any in it.
const needs = computed(() => text.value.mark === 'needs')
// after is what the card waits for or comes after, or why it is held: not every
// tile has room to say so, and an arrow without a way is not drawn.
const after = computed(() => comesAfter(props.card, text.value, props.lost))
const said = computed(() => (props.form === 'work' ? saidOf(props.card as MapCard, props.now, props.parts) : undefined))
const label = computed(() => {
  const states = said.value ? [workLabel(text.value.word, said.value)] : [text.value.word !== 'Held' && text.value.word]
  return `${[text.value.kind, text.value.ref, text.value.title].filter(Boolean).join(' ')}, ${[...states, text.value.change, (props.form === 'draft' || props.form === 'past') && text.value.line, text.value.jobs, after.value !== said.value?.says && after.value, !!props.card.projectInfo?.done && doneWords(props.card.projectInfo.done), ...asked.value].filter(Boolean).join(', ')}`
})
// asked is all that waits for an owner: a small card has no room for it.
const asked = computed(() => (props.card.needs ?? []).map((n) => needName(n, props.now, props.card.title)))
const inside = inject(insideKey, undefined)
const to = computed(() => mapAt({ inside: inside?.value, at: props.card.id }))

// large: an issue at work has room for its card. Else it is a tile, as the others.
const large = computed(() => props.form === 'work' && !!workShows(props.room, { details: 0, needs: false, goal: false, points: 0 }))
const drawn = computed<Form>(() => (props.form === 'work' && !large.value ? 'tile' : props.form))
const faces: Record<Form, Component> = { work: MapWork, project: MapProject, lead: MapProject, sheet: MapMilestone, plan: MapPlan, draft: MapDraft, tile: MapIssue, line: MapIssue, tag: MapRelease, mark: MapRelease, track: MapRelease, merge: MapMerge, agent: MapAgent, pipeline: MapPipeline, month: MapMonth, past: MapPast }
const close = computed(() => !large.value && closeUp({ ...props, form: drawn.value }))
const mark = computed(() => text.value.mark)
// tile: it says its number, its name and a line, and its colour says the state.
// A card with more to read, and a milestone at every size, is paper with an edge.
const tile = computed(() => !close.value && (['tile', 'line', 'past', 'tag', 'project', 'lead'].includes(drawn.value) || (props.form === 'agent' && props.step < 3)))
// sign: a release without a paper.
const sign = computed(() => !close.value && (props.form === 'mark' || props.form === 'track'))
// ringed: a pipeline with its jobs, whose ring is its edge at every size.
const ringed = computed(() => props.form === 'pipeline' && !!props.card.pipelines?.length)
// far: only its seal; a tile has its number, and a release is one anyway.
const far = computed(() => !tile.value && !sign.value && !ringed.value && (props.room.h < 15 || (props.step === 0 && !['agent', 'pipeline'].includes(props.form))))
const round = computed(() => props.form === 'agent' || props.form === 'pipeline')
// bare: a project without room for its name is its seal alone.
const bare = computed(() => tile.value && ['project', 'lead'].includes(props.form) && unnamed(props.room))
// tab: the tile of a project is a folder.
const tab = computed(() => tile.value && !bare.value && ['project', 'lead'].includes(props.form))
// waits: the tile of an issue that has not begun. It is paper with a dashed edge, so
// those at work stand out.
const waits = computed(() => drawn.value === 'tile' && props.card.kind === 'issue' && ['wait', 'pause', 'idle'].includes(mark.value))
// A tile is filled with the colour of its state. What is read is paper
// with a tint of that colour, which is at its edge: every card close up, and at
// every size a milestone, a plan and a merge request. On a tile every text has the tile's own colour, also what
// is grey or coloured on paper.
const look = computed(() => {
  if (sign.value || bare.value) return ''
  if (tile.value && waits.value) return 'bg-(--paper) text-(--ink) [--word:var(--ink)]! border-dashed border-(--map-rest)'
  if (tile.value) return ['bg-(--fill) text-(--ink) [--word:var(--ink)]!', needs.value && '[--text-2:currentColor]', needs.value || mark.value === 'idle' ? 'border-(--edge)' : 'border-transparent']
  // A draft that is created has begun.
  const planned = props.form === 'plan' || (props.form === 'draft' && props.card.state !== 'done')
  return ['bg-(--paper)', planned && 'border-dashed', planned && ['wait', 'idle', 'pause', 'off', 'done'].includes(mark.value) ? 'border-(--map-rest)' : ringed.value ? 'border-transparent' : 'border-(--edge)', props.form === 'sheet' && 'border-[1.5px]!', props.form === 'pipeline' && 'border-2!']
})
const corner = computed(() => (round.value ? 'rounded-full' : far.value || ['line', 'past', 'month'].includes(props.form) ? 'rounded-sm' : props.form === 'sheet' || large.value || close.value ? 'rounded-lg' : 'rounded-md'))
</script>

<template>
  <!-- A card on its own keeps 24 px for a click, however small it is drawn. -->
  <RouterLink v-if="!small" :to="to" class="absolute z-1 cursor-pointer outline-none!" :class="[corner, 'inset-x-[min(0px,(100%-24px)/2)] inset-y-[min(0px,(100%-24px)/2)] translate-x-(--off)']" :aria-label="label" :aria-current-value="current ? 'location' : 'false'" :aria-expanded="card.monthInfo && !card.monthInfo.newest ? card.monthInfo.open : undefined" data-map-link draggable="false" @click="onClick" />
  <article class="pointer-events-none absolute inset-0 z-2 overflow-clip [contain:strict]" :class="[!sign && (!bare || (hot && !small)) && 'border', stateLook[mark], look, corner, tab && 'rounded-tl-none', hot && !small && 'border-(--focus)!']" :data-step="step" :data-state="card.state" :data-form="form">
    <MapMark v-if="far && round" :mark="mark" class="absolute inset-0 m-auto aspect-square h-[80%]! w-auto! text-(--word)" />
    <MapSeal v-else-if="far" :kind="card.kind" :mark="mark" class="absolute! inset-0 m-auto h-[min(1.5rem,80%)] max-w-[90%]" />
    <component :is="faces[drawn]" v-if="!far" :card="card" :text="text" :form="drawn" :said="said" :step="step" :room="room" :now="now" :current="current" :connected="connected" :of="of" :agent="agent" :bar="bar" :head="head" :alone="alone" :busy="busy" :requirements="requirements" />
    <MapMerged v-if="merged" :cards="merged.merged" :area="merged.area" />
  </article>
  <!-- The tab lies on the edge of its tile and goes on in its colour. -->
  <span v-if="tab" class="pointer-events-none absolute bottom-[calc(100%-1px)] left-0 z-2 h-[min(7px,12%)] w-[36%] rounded-t-md border border-b-0" :class="[stateLook[mark], look, hot && !small && 'border-(--focus)!']" data-map-tab aria-hidden="true" />
  <!-- A card that needs an owner lies in this one, which does not say so itself. -->
  <span v-if="marked && !needs" class="pointer-events-none absolute -top-1 -right-1 z-3 size-2.5 rounded-full border-2 border-(--map-ground) bg-(--map-needs)" data-map-marked aria-hidden="true" />
</template>

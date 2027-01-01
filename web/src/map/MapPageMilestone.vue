<script setup lang="ts">
// The page of a milestone, or of the loose issues, on the live map: what is at work,
// what comes next and what is done. The states are the map's own and live; goals,
// versions and costs load with the page.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import ExtLink from '../components/ExtLink.vue'
import { getMilestone } from '../client'
import { costChip, durationShort, safeURL } from '../format'
import type { MapCard, MapLink } from '../generated/views'
import { useResource } from '../live'
import { barOf, barWords, describe, pageOf, waitsFor } from './describe'
import MapPageLayout from './MapPageLayout.vue'
import MapPageRow from './MapPageRow.vue'
import { groupsOf, releaseOf, versionOf } from './pages'

const props = defineProps<{ card: MapCard; cards: MapCard[]; links: MapLink[]; now: number }>()
const { data, error, notFound } = useResource(
  () => (props.card.kind === 'milestone' ? [props.card.namespace, props.card.project, props.card.iid!] : null),
  ([namespace, project, iid]) => getMilestone(namespace as string, project as string, iid as number),
  ['task', 'project'],
)
const issues = computed(() => props.cards.filter((c) => c.parent === props.card.id && c.kind === 'issue'))
const groups = computed(() => groupsOf(issues.value))
const rows = computed(() => new Map(data.value?.issues.map((r) => [r.iid, r])))
const tasks = computed(() => new Map(data.value?.tasks.map((t) => [t.issue?.iid, t])))
const plans = computed(() => new Map(data.value?.spec.status.plan?.map((p) => [p.iid, p.brief])))
const goal = (iid = 0) => tasks.value.get(iid)?.status.run?.brief?.goal ?? plans.value.get(iid)?.goal

const mergedAt = (iid: number) => issues.value.find((c) => c.iid === iid)?.issueInfo?.mergedAt
const version = (c: MapCard) => rows.value.get(c.iid!)?.version ?? versionOf(releaseOf(c.iid!, data.value?.releases ?? [], [...rows.value.keys()], mergedAt))

const shown = ref(10)
const row = (card: MapCard) => ({ card, text: describe(card, props.now) })
const now = computed(() => groups.value.now.map((c) => ({ ...row(c), about: goal(c.iid), note: noteOf(c) })))
const next = computed(() => groups.value.next.map((c) => ({ ...row(c), about: goal(c.iid), note: noteOf(c), planned: true })))
const done = computed(() =>
  groups.value.done.slice(0, shown.value).map((c) => {
    const r = rows.value.get(c.iid!)
    const text = describe(c, props.now)
    // What was not merged changed nothing.
    const what = (c.issueInfo?.state === 'merged' && tasks.value.get(c.iid)?.status.run?.change?.what) || goal(c.iid)
    return { card: c, text, about: what, note: [c.issueInfo?.state !== 'merged' && text.word, text.line, version(c), costChip(r?.figures)].filter(Boolean).join(' · ') }
  }),
)
function noteOf(c: MapCard): string {
  const text = describe(c, props.now)
  return waitsFor(c, text) || [text.word, text.line].filter(Boolean).join(' · ')
}
const lists = computed(() => [
  { title: 'At work now', rows: now.value },
  { title: 'Comes after that', rows: next.value },
  { title: 'Already done', rows: done.value },
].filter((l) => l.rows.length))

const releases = computed(() => props.cards.filter((c) => c.parent === props.card.id && c.kind === 'release').map((c) => ({ card: c, text: describe(c, props.now) })))
const progress = computed(() => barWords(barOf(issues.value, props.now)))
const cost = computed(() => costChip(data.value))
const info = computed(() => props.card.milestoneInfo)
const pausedFor = computed(() => (info.value?.pausedSince ? durationShort(Math.max(0, (props.now - Date.parse(info.value.pausedSince)) / 1000)) : ''))
const gitlab = computed(() => safeURL(props.card.url))
</script>

<template>
  <MapPageLayout>
    <p v-if="!issues.length" class="m-0">{{ card.kind === 'queue' ? 'There are no loose issues.' : card.state === 'waiting' ? 'It waits. Its issues come later, when it is planned.' : 'It has no issues yet. They come when the milestone is planned.' }}</p>
    <section v-for="l in lists" :key="l.title" class="grid gap-2">
      <h2 class="m-0 text-lg font-semibold">{{ l.title }}</h2>
      <ul class="m-0 grid list-none gap-2 p-0">
        <MapPageRow v-for="r in l.rows" :key="r.card.id" v-bind="r" />
      </ul>
      <UButton v-if="l.title === 'Already done' && groups.done.length > shown" class="min-h-11 justify-self-start tablet:min-h-8" color="neutral" variant="outline" :label="`Show older (${groups.done.length - shown})`" @click="shown += 10" />
    </section>
    <template #side>
      <div v-if="info?.pausedReason"><dt>Paused{{ pausedFor && ` for ${pausedFor}` }}</dt><dd>{{ info.pausedReason }}</dd></div>
      <div><dt>Project</dt><dd>{{ card.project }}</dd></div>
      <div v-if="progress"><dt>Progress</dt><dd>{{ progress }}</dd></div>
      <div v-if="cost"><dt>Cost so far</dt><dd data-map-page-cost>{{ cost }}</dd></div>
      <div v-if="releases.length">
        <dt>Releases</dt>
        <dd><ul class="m-0 grid list-none gap-1 p-0"><li v-for="r in releases" :key="r.card.id">{{ [r.card.title, r.text.word, r.text.line].filter(Boolean).join(' · ') }}</li></ul></dd>
      </div>
      <div v-if="error || notFound"><dt>Not loaded</dt><dd>Goals, versions and costs: {{ error ?? 'the milestone was not found' }}</dd></div>
      <div>
        <dt>More</dt>
        <dd class="grid justify-items-start gap-1">
          <RouterLink :to="pageOf(card)!">{{ card.kind === 'queue' ? 'The loose issues of the project' : 'The page of the milestone' }}</RouterLink>
          <ExtLink v-if="gitlab" :href="gitlab">GitLab</ExtLink>
        </dd>
      </div>
    </template>
  </MapPageLayout>
</template>

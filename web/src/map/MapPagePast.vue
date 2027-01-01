<script setup lang="ts">
// The page of a finished milestone on the map of its project: what was merged, what was
// not, what came out of it and what is left. It may be stored or still have its tasks, and
// what nobody recorded is left out. Nothing is changed here: that is on its page in the
// Desk.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import ExtLink from '../components/ExtLink.vue'
import Markdown from '../components/Markdown.vue'
import { getMilestone } from '../client'
import { doneTime, durationShort, safeURL } from '../format'
import type { MapCard, MapLink } from '../generated/views'
import { useResource } from '../live'
import { followUpStateLabel } from '../retrospective'
import { describe, pageOf } from './describe'
import MapPageLayout from './MapPageLayout.vue'
import MapPageRow from './MapPageRow.vue'
import { versionOf } from './pages'
import { issuesOf, knownCost, type AnyCard } from './past'

const props = defineProps<{ card: AnyCard; cards: MapCard[]; links: MapLink[]; now: number }>()
const { data, error, notFound, loading } = useResource(
  () => [props.card.namespace, props.card.project, props.card.iid!],
  ([namespace, project, iid]) => getMilestone(namespace as string, project as string, iid as number),
  ['task', 'project'],
)
const shown = ref(10)
const issues = computed(() => issuesOf(props.card, data.value?.issues ?? []))
const rowOf = ({ card, version, cost }: (typeof issues.value)['merged'][number]) => {
  const text = describe(card, props.now)
  // One that was neither merged, closed nor skipped.
  if (text.word === 'Done') text.word = 'Not merged'
  return { card, text, to: pageOf(card) ?? undefined, note: [text.word !== 'Merged' && text.word, text.line, version, cost].filter(Boolean).join(' · ') }
}
const lists = computed(() => [
  { title: 'Merged issues', rows: issues.value.merged.slice(0, shown.value).map(rowOf), more: issues.value.merged.length - shown.value },
  { title: 'Not merged', rows: issues.value.rest.map(rowOf), more: 0 },
].filter((l) => l.rows.length))
const retro = computed(() => data.value?.retrospective)

const doneAt = computed(() => data.value?.doneAt ?? props.card.pastInfo?.doneAt)
const took = computed(() => {
  const ms = Date.parse(doneAt.value ?? '') - Date.parse(data.value?.startedAt ?? '')
  return ms > 0 ? durationShort(ms / 1000) : ''
})
const cost = computed(() => knownCost(data.value))
const releases = computed(() => (data.value?.releases ?? []).flatMap((r) => (versionOf(r) ? [{ id: r.id, version: versionOf(r), url: safeURL(r.releaseURL) }] : [])))
const gitlab = computed(() => safeURL(props.card.url))
</script>

<template>
  <MapPageLayout>
    <p v-if="loading && !data" class="m-0" role="status">Loading…</p>
    <section v-for="l in lists" :key="l.title" class="grid gap-2">
      <h2 class="m-0 text-lg font-semibold">{{ l.title }}</h2>
      <ul class="m-0 grid list-none gap-2 p-0">
        <MapPageRow v-for="r in l.rows" :key="r.card.id" v-bind="r" />
      </ul>
      <UButton v-if="l.more > 0" class="min-h-11 justify-self-start tablet:min-h-8" color="neutral" variant="outline" :label="`Show older (${l.more})`" @click="shown += 10" />
    </section>
    <section v-if="retro?.text" class="grid gap-2" data-map-page-retro>
      <h2 class="m-0 text-lg font-semibold">Retrospective</h2>
      <Markdown variant="doc" :text="retro.text" :heading-level="3" />
    </section>
    <section v-if="retro?.followUps.length" class="grid gap-2" data-map-page-leftovers>
      <h2 class="m-0 text-lg font-semibold">Leftovers</h2>
      <ul class="m-0 grid list-none gap-2 p-0">
        <li v-for="f in retro.followUps" :key="f.number" class="flex flex-wrap items-baseline gap-x-3 gap-y-1 rounded-lg border border-(--border) bg-(--surface) px-4 py-3">
          <span class="min-w-[min(100%,12rem)] flex-1 font-semibold [overflow-wrap:anywhere]">{{ f.title }}</span>
          <ExtLink v-if="f.targetURL" :href="f.targetURL" class="text-sm">{{ followUpStateLabel(f) }}</ExtLink>
          <span v-else class="text-sm text-(--text-2)">{{ followUpStateLabel(f) }}</span>
        </li>
      </ul>
    </section>
    <template #side>
      <div v-if="doneAt"><dt>Done</dt><dd>{{ doneTime(doneAt, now) }}</dd></div>
      <div v-if="took"><dt>Took</dt><dd>{{ took }}</dd></div>
      <div><dt>Project</dt><dd>{{ card.project }}</dd></div>
      <div v-if="cost"><dt>Cost</dt><dd data-map-page-cost>{{ cost }}</dd></div>
      <div v-if="releases.length">
        <dt>Releases</dt>
        <dd><ul class="m-0 grid list-none gap-1 p-0"><li v-for="r in releases" :key="r.id"><ExtLink v-if="r.url" :href="r.url">{{ r.version }}</ExtLink><template v-else>{{ r.version }}</template></li></ul></dd>
      </div>
      <div v-if="error || notFound"><dt>Not loaded</dt><dd>Issues, releases and cost: {{ error ?? 'the milestone was not found' }}</dd></div>
      <div>
        <dt>More</dt>
        <dd class="grid justify-items-start gap-1">
          <RouterLink :to="pageOf(card)!">The page of the milestone</RouterLink>
          <ExtLink v-if="gitlab" :href="gitlab">GitLab</ExtLink>
        </dd>
      </div>
    </template>
  </MapPageLayout>
</template>

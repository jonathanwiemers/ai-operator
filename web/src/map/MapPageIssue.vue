<script setup lang="ts">
// The page of an issue on the live map: its five steps, one below the other, the one
// it is at open, and what it is for beside them. What is stored may lack any of it,
// and then that row is left out. Who may read the transcript of its run reads it in the
// step it is at.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, defineAsyncComponent, inject, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import ExtLink from '../components/ExtLink.vue'
import Markdown from '../components/Markdown.vue'
import { getMilestone, getTask } from '../client'
import { companionLabel } from '../companion'
import { costChip, relTime, safeURL } from '../format'
import type { MapCard, MapLink } from '../generated/views'
import { useResource } from '../live'
import { useTranscript } from '../useTranscript'
import { insideKey, pageAt } from './address'
import { describe, pageOf } from './describe'
import { jobsTogether, pipelinesOf } from './jobs'
import MapJobs from './MapJobs.vue'
import MapMark from './MapMark.vue'
import MapPageLayout from './MapPageLayout.vue'
import { releaseOf, versionOf } from './pages'
import { findingsOf, ofTask, roundLine, roundsOf, stepsOf, type StepKey } from './steps'
import { opensAfter, useIssueRun } from './useIssueRun'

const LiveTranscript = defineAsyncComponent(() => import('../components/LiveTranscript.vue'))

const props = defineProps<{ card: MapCard; cards: MapCard[]; links: MapLink[]; now: number }>()

const route = useRoute()
const inside = inject(insideKey, undefined)
const milestone = useResource(
  () => (props.card.milestoneIID ? [props.card.namespace, props.card.project, props.card.milestoneIID] : null),
  ([namespace, project, iid]) => getMilestone(namespace as string, project as string, iid as number),
  ['task', 'project'],
)
const agent = computed(() => {
  const id = props.links.find((l) => l.kind === 'on' && l.to === props.card.id)?.from
  return props.cards.find((c) => c.id === id)
})
const row = computed(() => milestone.data.value?.issues.find((r) => r.iid === props.card.iid))
const name = computed(() => agent.value?.agentInfo?.task ?? props.card.issueInfo?.task ?? row.value?.task ?? null)
const task = useResource(
  () => (name.value ? [props.card.namespace, props.card.project, name.value] : null),
  ([namespace, project, task]) => getTask(namespace, project, task),
  ['task'],
)
// The milestone's answer has the task too, without what only its own page needs.
const stored = computed(() => task.data.value?.task ?? milestone.data.value?.tasks.find((t) => t.issue?.iid === props.card.iid && t.type === 'Implement'))
const run = computed(() => stored.value?.status.run)
const mergedAt = (iid: number) => props.cards.find((c) => c.kind === 'issue' && c.iid === iid && c.parent === props.card.parent)?.issueInfo?.mergedAt
const release = computed(() => releaseOf(props.card.iid!, milestone.data.value?.releases ?? [], (milestone.data.value?.issues ?? []).map((i) => i.iid), mergedAt))
const mr = computed(() => {
  const iid = props.card.issueInfo?.mergeRequestIID ?? row.value?.mergeRequestIID ?? run.value?.mergeRequestIID
  return iid ? { iid, url: safeURL(row.value?.mergeRequestURL ?? run.value?.mergeRequestURL) } : null
})
const pipelines = computed(() => pipelinesOf(props.card, stored.value))
const releasePipeline = computed(() => release.value && props.cards.find((c) => c.id === `${props.card.parent}/r${release.value!.id}`)?.pipelines?.[0])
const steps = computed(() => stepsOf({ card: props.card, run: ofTask(stored.value), jobs: jobsTogether(pipelines.value), releaseJobs: releasePipeline.value?.jobs, version: row.value?.version ?? versionOf(release.value), mergeRequestIID: mr.value?.iid, release: release.value, releasesKnown: !!milestone.data.value, now: props.now }))
// Until the facts are here, a step that is behind us does not say "Not known".
const loading = computed(() => milestone.loading.value || (!!name.value && task.loading.value))

const rounds = computed(() => roundsOf(run.value?.reviewRounds).map((r, _, all) => ({ ...r, says: roundLine(r), ...findingsOf(r, all, run.value?.reviewFindings) })).reverse())
const command = computed(() => agent.value?.agentInfo?.activity?.command)
const ci = computed(() => stored.value?.status.ci)
const home = computed(() => pipelines.value.find((p) => !p.project))
const pipeline = computed(() => safeURL(home.value?.url ?? ci.value?.pipelineURL))
// others are the projects it changed too, each with its own pipeline.
const others = computed(() => {
  const known = ci.value?.companions ?? []
  const names = new Set([...known.map((c) => c.project), ...pipelines.value.flatMap((p) => p.project ?? [])])
  return [...names].map((project) => ({ project, state: known.find((c) => c.project === project)?.state, pipeline: pipelines.value.find((p) => p.project === project) }))
})
const companions = computed(() => stored.value?.companions ?? [])
const change = computed(() => run.value?.change)
const facts = computed<Record<StepKey, boolean>>(() => ({
  write: !!(change.value?.what || change.value?.why),
  review: rounds.value.length > 0,
  ci: !!(pipelines.value.length || pipeline.value || ci.value?.failedJobs?.length || others.value.length),
  merge: !!mr.value || companions.value.length > 0,
  release: !!(release.value?.why || release.value?.releaseURL || releasePipeline.value),
}))
// said are the steps one opened or closed oneself; the current one is open, with
// the command its agent runs and its transcript.
const said = ref<Partial<Record<StepKey, boolean>>>({})
const current = computed(() => steps.value.find((s) => s.state === 'now')?.key)
// The page reads the transcript itself, so its lines stay when they move to the next
// step. Once the run has ended they stay in the step they were in.
const { of: transcript, over } = useIssueRun(() => props.card)
useTranscript(() => transcript.value, opensAfter, () => !over.value)
const linesIn = ref<StepKey>('write')
watch([current, over], ([key, ended]) => key && !ended && (linesIn.value = key), { immediate: true })
const hasLines = (key: StepKey) => !!transcript.value && key === linesIn.value
const has = (key: StepKey) => facts.value[key] || hasLines(key) || (key === current.value && !!command.value)
const isOpen = (key: StepKey) => has(key) && (said.value[key] ?? (key === current.value || hasLines(key)))

const brief = computed(() => run.value?.brief ?? milestone.data.value?.spec.status.plan?.find((p) => p.iid === props.card.iid)?.brief)
const merged = computed(() => props.card.issueInfo?.state === 'merged')
const waitsFor = computed(() => (props.card.state === 'done' ? [] : (props.card.issueInfo?.waitsFor ?? [])).map((iid) => ({ iid, card: props.cards.find((c) => c.kind === 'issue' && c.iid === iid && c.parent === props.card.parent) })).filter((w) => w.card?.state !== 'done'))
const parent = computed(() => props.cards.find((c) => c.id === props.card.parent))
const cost = computed(() => costChip(task.data.value?.cost ?? row.value?.figures))
const page = computed(() => pageOf(props.card))
const gitlab = computed(() => safeURL(props.card.url))
const failure = computed(() => task.error.value ?? milestone.error.value ?? (milestone.notFound.value ? 'The milestone was not found' : task.notFound.value ? 'The task was not found' : null))
const ring = { done: 'border-(--map-done) bg-(--surface) text-(--tone-success-fg)', now: 'border-(--edge) bg-(--fill) text-(--ink)', next: 'border-(--border-strong) border-dashed text-(--text-2)', unknown: 'border-(--border-strong) bg-(--surface) text-(--text-2)', none: 'border-(--border-strong) border-dashed text-(--text-2)' }
const mark = computed(() => describe(props.card, props.now).mark)
const label = { done: 'done', now: 'now', next: 'to come', unknown: 'not known', none: 'does not come' }
</script>

<template>
  <MapPageLayout>
    <ol class="m-0 grid list-none p-0" aria-label="Steps" data-map-steps>
      <li v-for="(s, i) in steps" :key="s.key" class="relative grid grid-cols-[2.25rem_minmax(0,1fr)] gap-x-4 pb-6 last:pb-0" :aria-current="s.state === 'now' ? 'step' : undefined" :data-map-step="s.key" :data-step-state="s.state">
        <!-- The line to the next step, green once it is behind us. -->
        <span v-if="i < steps.length - 1" class="absolute top-9 bottom-0 left-[1.0625rem] w-0.5" :class="s.state === 'done' || s.state === 'unknown' ? 'bg-(--map-done)' : 'bg-(--border-strong)'" aria-hidden="true" />
        <span class="grid size-9 place-items-center rounded-full border-2" :class="[ring[s.state], s.state === 'now' && mark === 'run' && 'animate-[map-breathe_2.4s_ease-in-out_infinite]']" aria-hidden="true" data-map-step-ring>
          <MapMark v-if="s.state === 'done' || s.state === 'now'" :mark="s.state === 'done' ? 'done' : mark" class="text-base" />
        </span>
        <div class="grid min-w-0 gap-2 pt-1">
          <div class="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3">
            <div class="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-0.5">
              <h2 class="m-0 text-lg font-semibold">{{ s.title }}<span class="sr-only">, {{ label[s.state] }}</span></h2>
              <span class="min-w-0 text-sm text-(--text-2) [overflow-wrap:anywhere]" data-map-step-line>{{ s.state === 'unknown' && loading ? 'Loading…' : s.line }}</span>
            </div>
            <UButton v-if="has(s.key)" class="min-h-6 max-tablet:-mt-2 max-tablet:min-h-11" size="sm" color="neutral" variant="ghost" :label="isOpen(s.key) ? 'Less' : 'More'" :aria-label="`${isOpen(s.key) ? 'Less' : 'More'} about ${s.title}`" :aria-expanded="isOpen(s.key)" @click="said[s.key] = !isOpen(s.key)" />
          </div>
          <div v-if="isOpen(s.key)" class="grid min-w-0 gap-3 rounded-lg border border-(--border) bg-(--surface) px-4 py-3 text-sm [overflow-wrap:anywhere]" data-map-step-body>
            <p v-if="command && s.key === current" class="m-0">It runs <code class="font-mono text-meta" data-map-page-command>{{ command }}</code></p>
            <template v-if="s.key === 'write'">
              <div v-if="change?.what || change?.why" class="grid gap-2" data-map-change>
                <span v-if="!merged" class="text-meta text-(--text-2)">Written by the agent</span>
                <Markdown v-if="change.what" :text="change.what" />
                <div v-if="change.why"><strong>Why</strong><Markdown :text="change.why" /></div>
              </div>
            </template>
            <ol v-else-if="s.key === 'review'" class="m-0 grid list-none gap-3 p-0">
              <li v-for="r in rounds" :key="`${r.run}-${r.round}`" class="grid gap-1" data-map-round>
                <span><strong>Round {{ r.round }}</strong><template v-if="rounds.some((x) => x.run !== r.run)"> of run {{ r.run }}</template> · {{ r.says }} <span class="text-(--text-2)">{{ relTime(r.at, now) }}</span></span>
                <ul v-if="r.findings.length" class="m-0 grid gap-1.5 ps-5">
                  <li v-for="(f, n) in r.findings" :key="n" data-map-finding>
                    {{ f.title }}
                    <span class="text-meta text-(--text-2)">{{ [f.blocking ? 'to fix' : f.severity, f.file && `${f.file}${f.line ? `:${f.line}` : ''}`, f.reviewer, f.gone && 'not reported again'].filter(Boolean).join(' · ') }}</span>
                  </li>
                </ul>
                <span v-if="r.missing" class="text-meta text-(--text-2)">{{ r.missing }} more, on the merge request</span>
              </li>
            </ol>
            <template v-else-if="s.key === 'ci'">
              <MapJobs v-if="home" :pipeline="home" :now="now" label="Jobs" />
              <p v-else-if="ci?.failedJobs?.length" class="m-0">Failed jobs: <span class="font-mono text-meta">{{ ci.failedJobs.join(', ') }}</span></p>
              <ExtLink v-if="pipeline" :href="pipeline">The pipeline on GitLab</ExtLink>
              <div v-for="o in others" :key="o.project" class="grid gap-1" :data-map-jobs-of="o.project">
                <p class="m-0">In {{ o.project }}<template v-if="o.state">: {{ o.state }}</template></p>
                <MapJobs v-if="o.pipeline" :pipeline="o.pipeline" :now="now" :label="`Jobs in ${o.project}`" />
              </div>
            </template>
            <template v-else-if="s.key === 'merge'">
              <p v-if="mr" class="m-0"><ExtLink :href="mr.url">Merge request !{{ mr.iid }}</ExtLink></p>
              <p v-for="c in companions" :key="`${c.project}-${c.mrIID}`" class="m-0"><ExtLink :href="c.mrURL">{{ c.project }}{{ c.mrIID ? ` !${c.mrIID}` : '' }}</ExtLink> · {{ companionLabel(c) }}</p>
            </template>
            <template v-else>
              <Markdown v-if="release?.why" :text="release.why" />
              <template v-if="releasePipeline">
                <MapJobs :pipeline="releasePipeline" :now="now" label="Jobs of the release" />
                <ExtLink v-if="releasePipeline.url" :href="releasePipeline.url">The pipeline on GitLab</ExtLink>
              </template>
              <ExtLink v-if="release?.releaseURL" :href="release.releaseURL">The release on GitLab</ExtLink>
            </template>
            <section v-if="transcript && hasLines(s.key)" class="@container/transcript -mx-4 -mb-3 min-w-0" aria-label="Live transcript" data-map-transcript><LiveTranscript v-bind="transcript" :delay="opensAfter" :over="over" /></section>
          </div>
        </div>
      </li>
    </ol>
    <template #side>
      <div v-if="brief?.goal"><dt>Goal</dt><dd data-map-page-goal><Markdown :text="brief.goal" /></dd></div>
      <div v-if="brief?.acceptance?.length">
        <dt>Done when</dt>
        <dd>
          <ul class="m-0 grid gap-1 ps-4" data-map-page-acceptance><li v-for="(a, n) in brief.acceptance" :key="n"><Markdown :text="a" mode="inline" /></li></ul>
          <span v-if="brief.acceptanceLeftOut" class="text-(--text-2)">and {{ brief.acceptanceLeftOut }} more in the issue</span>
        </dd>
      </div>
      <div v-if="waitsFor.length">
        <dt>Waits for</dt>
        <dd class="grid justify-items-start gap-1"><template v-for="w in waitsFor" :key="w.iid"><RouterLink v-if="w.card" :to="pageAt(w.card.id, 'page', { inside, list: route.query.view === 'list' })">#{{ w.iid }} {{ w.card.title }}</RouterLink><span v-else>#{{ w.iid }}</span></template></dd>
      </div>
      <div v-if="cost"><dt>{{ merged ? 'Cost' : 'Cost so far' }}</dt><dd data-map-page-cost>{{ cost }}</dd></div>
      <div v-if="parent"><dt>Part of</dt><dd><RouterLink :to="pageAt(parent.id, 'page', { inside, list: route.query.view === 'list' })">{{ parent.title }}</RouterLink></dd></div>
      <div v-if="failure"><dt>Not loaded</dt><dd>{{ failure }}</dd></div>
      <div>
        <dt>More</dt>
        <dd class="grid justify-items-start gap-1">
          <RouterLink v-if="page" :to="page">{{ card.milestoneIID ? 'Runs, logs and costs' : 'The loose issues of the project' }}</RouterLink>
          <ExtLink v-if="gitlab" :href="gitlab">GitLab</ExtLink>
        </dd>
      </div>
    </template>
  </MapPageLayout>
</template>

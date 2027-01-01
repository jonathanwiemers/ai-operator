<script setup lang="ts">
// The page of a plan on the live map: what the planner asks, and the milestones it
// has in mind, with what its last answer changed in them. One answers in the panel, and
// creates the next milestone here, with the dialog of the plan's own page.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, defineAsyncComponent, inject, onMounted, ref, shallowRef } from 'vue'
import { useRoute } from 'vue-router'
import { uploadRewrite, type PlanUploads } from '../attachments'
import { primaryButton } from '../badgeTone'
import ExtLink from '../components/ExtLink.vue'
import Markdown from '../components/Markdown.vue'
import { getPlan } from '../client'
import type { MapCard, MapLink, PlanDraftView } from '../generated/views'
import { useResource } from '../live'
import { draftLabel, draftLocked, nextToCreate, readDraftEdit } from '../planDraft'
import { costChip } from '../format'
import { planTabs, tabQuery } from '../streamTabs'
import { insideKey, pageAt } from './address'
import { changeWords, pageOf } from './describe'
import { milestoneID } from './created'
import { draftID, isKept } from './kept'
import MapChange from './MapChange.vue'
import MapDraftChange from './MapDraftChange.vue'
import MapPageLayout from './MapPageLayout.vue'
import type { Focus } from './panelState'

const PlanCreateDialog = defineAsyncComponent(() => import('../components/PlanCreateDialog.vue'))

const props = defineProps<{ card: MapCard; cards: MapCard[]; links: MapLink[]; now: number }>()
const emit = defineEmits<{ act: [focus: Focus] }>()
const inside = inject(insideKey, undefined)
const { data, error, reload } = useResource(
  () => [props.card.namespace, props.card.project, props.card.planInfo!.name],
  ([namespace, project, plan]) => getPlan(namespace, project, plan),
  ['plan'],
)
const questions = computed(() => data.value?.decisions.filter((d) => d.state === 'open') ?? [])
// Before the plan is here, the titles the card knows.
const drafts = computed(() => data.value?.drafts.map((d) => ({ key: d.key, title: draftLabel(d), text: d.draft, created: d.createdMilestoneIID, url: d.createdMilestoneURL, view: d, id: draftID(props.card.id, d.key) })) ?? props.card.planInfo!.drafts.map((title, key) => ({ key: -key - 1, title, text: '', created: undefined, url: undefined, view: null, id: '' })))
const can = computed(() => !!data.value?.permissions.steer && data.value.phase !== 'Created')

// Create is on the next draft only, as on the plan's own page. A change one has not saved
// there would be lost: a created draft is read-only.
const next = computed(() => (can.value ? nextToCreate(data.value!.drafts) : null))
const unsaved = computed(() => !!next.value && !!readDraftEdit(props.card.namespace, data.value!.name, next.value.key))
const making = shallowRef<PlanDraftView | null>(null)
const creating = ref(false)
const planAt = computed(() => pageOf(props.card) as { name: 'plans'; params: Record<string, string> })
const review = computed(() => ({ ...planAt.value, query: tabQuery({}, 'decisions', planTabs) }))
// made are the milestones created here, by draft: the number, until the plan says so
// itself, and whether Spec was on, which the plan does not keep.
const made = ref(new Map<number, { iid: number; spec: boolean }>())
function onCreated(iid: number, spec: boolean) {
  made.value.set(making.value!.key, { iid, spec })
  void reload()
}
// The map keeps the draft until the milestone has its card. Without Spec the operator
// does not plan it, so it gets none; after a reload nobody knows.
const soon = (key: number) => {
  const spec = made.value.get(key)?.spec
  if (spec === false || !props.cards.some((c) => c.id === draftID(props.card.id, key))) return ''
  return `${spec ? 'Its' : 'With Spec on, its'} card comes once the operator plans it, its issues after that.`
}
const milestoneOf = (d: { key: number; created?: number; url?: string }) => {
  const iid = d.created || made.value.get(d.key)?.iid
  if (!iid) return null
  const id = milestoneID(props.card, iid)
  const to = props.cards.some((c) => c.id === id) ? pageAt(id, 'map', { inside: inside?.value }) : null
  return { iid, url: d.url, to, soon: to ? '' : soon(d.key) }
}
const read = ref(new Set<number>())
const toggle = (key: number) => (read.value.has(key) ? read.value.delete(key) : read.value.add(key))

// How the drafts show their images; as the plan's page does.
const route = useRoute()
const uploads = shallowRef<PlanUploads>()
onMounted(async () => {
  const { loadPlanUploads } = await import('../planUpload')
  uploads.value = await loadPlanUploads(props.card.namespace, props.card.project, route.fullPath)
})
const rewrite = computed(() => (uploads.value ? uploadRewrite(uploads.value) : undefined))
const cost = computed(() => (data.value ? costChip({ costUSD: data.value.spendUSD, costKnown: true, tokens: data.value.tokens }) : ''))
</script>

<template>
  <MapPageLayout>
    <section v-if="questions.length" class="grid gap-2">
      <h2 class="m-0 text-lg font-semibold">{{ questions.length === 1 ? 'A question for you' : `${questions.length} questions for you` }}</h2>
      <ul class="m-0 grid list-none gap-2 p-0">
        <li v-for="d in questions" :key="d.id" class="grid gap-1 rounded-lg border border-(--border) bg-(--surface) px-4 py-3 [overflow-wrap:anywhere]" data-map-page-question>
          <strong>{{ d.title }}</strong>
          <Markdown :text="d.question" class="text-sm" />
          <ul class="m-0 grid gap-0.5 ps-5 text-sm"><li v-for="(o, i) in d.options" :key="i"><Markdown :text="o" mode="inline" /><span v-if="i === d.recommended" class="text-(--text-2)"> (recommended)</span></li></ul>
        </li>
      </ul>
      <UButton class="min-h-11 justify-self-start tablet:min-h-8" color="neutral" variant="solid" icon="i-lucide-hand" label="Answer" data-map-page-answer @click="emit('act', $event.detail ? '' : 'panel')" />
    </section>
    <section class="grid gap-2 outline-none" aria-label="Drafts" tabindex="-1" data-map-drafts>
      <h2 class="m-0 text-lg font-semibold">What the planner has in mind</h2>
      <p v-if="!drafts.length" class="m-0">There is no draft yet.</p>
      <ol class="m-0 grid list-none gap-2 p-0">
        <li v-for="(d, i) in drafts" :key="d.key" class="grid gap-2 rounded-lg border border-(--map-rest) px-4 py-3 [overflow-wrap:anywhere]" :class="!milestoneOf(d) && 'border-dashed'" data-map-page-draft>
          <div class="flex min-w-0 items-baseline gap-3">
            <span class="font-mono text-meta text-(--text-2)">{{ i + 1 }}</span>
            <h3 class="m-0 min-w-0 text-base font-semibold text-(--text)">{{ d.title }}</h3>
            <MapChange v-if="d.view?.change && !isKept(d.id, d.view.revision)" :change="changeWords[d.view.change]" />
            <UButton v-if="d.text" class="ms-auto min-h-6 max-tablet:min-h-11" size="sm" color="neutral" variant="ghost" :label="read.has(d.key) ? 'Less' : 'Read it'" :aria-label="`${read.has(d.key) ? 'Hide' : 'Read'} ${d.title}`" :aria-expanded="read.has(d.key)" @click="toggle(d.key)" />
          </div>
          <p v-for="m in [milestoneOf(d)].filter((x) => !!x)" :key="m.iid" class="m-0 text-sm" data-map-page-created>
            Created as <RouterLink v-if="m.to" :to="m.to">%{{ m.iid }}</RouterLink><ExtLink v-else-if="m.url" :href="m.url">%{{ m.iid }}</ExtLink><template v-else>%{{ m.iid }}</template>.
            <span v-if="m.soon" class="text-(--text-2)">{{ m.soon }}</span>
          </p>
          <p v-if="d.view?.creating" class="m-0 text-sm text-(--text-2)">Its milestone is being created.</p>
          <MapDraftChange v-if="d.view" :namespace="card.namespace" :project="card.project" :plan="card.planInfo!.name" :draft="d.view" :id="d.id" :can="can && !draftLocked(d.view)" all class="text-sm" @view="(v) => (data = v)" />
          <Markdown v-if="read.has(d.key)" :text="d.text" :uploads="rewrite" class="rounded-md border border-(--border) bg-(--surface) px-4 py-3 text-sm" />
          <div v-if="d.view && next?.key === d.key && !milestoneOf(d)" class="flex flex-wrap items-center gap-2">
            <UButton :class="[primaryButton, 'max-tablet:min-h-11']" size="sm" label="Create" icon="i-lucide-milestone" :aria-label="`Create the milestone ${d.title}`" :disabled="unsaved || !d.text.trim()" data-map-page-create @click="[making, creating] = [d.view, true]" />
            <span v-if="unsaved" class="text-sm text-(--text-2)">You changed it on <RouterLink :to="planAt">the page of the plan</RouterLink>. Save it there first.</span>
          </div>
        </li>
      </ol>
    </section>
    <PlanCreateDialog v-if="making && data" :key="making.key" v-model:open="creating" :namespace="card.namespace" :name="card.project" :plan="data.name" :draft-key="making.key" :title="making.title || (data.drafts.length === 1 ? data.title : '')" :draft="making.draft" :drafts="data.drafts" :pending="data.decisionsPending ?? 0" :review="review" @created="onCreated" />
    <template #side>
      <div><dt>Project</dt><dd>{{ card.project }}</dd></div>
      <div v-if="cost"><dt>Cost so far</dt><dd data-map-page-cost>{{ cost }}</dd></div>
      <div v-if="error"><dt>Not loaded</dt><dd>{{ error }}</dd></div>
      <div><dt>More</dt><dd><RouterLink :to="pageOf(card)!">Edit the drafts, or create all at once</RouterLink></dd></div>
    </template>
  </MapPageLayout>
</template>

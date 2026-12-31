<script setup lang="ts">
// The page of a plan on the live map: what the planner asks, and the milestones it
// has in mind. One answers in the panel, and creates them on the plan's own page.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useRoute } from 'vue-router'
import { uploadRewrite, type PlanUploads } from '../attachments'
import Markdown from '../components/Markdown.vue'
import { getPlan } from '../client'
import type { MapCard, MapLink } from '../generated/views'
import { useResource } from '../live'
import { draftLabel } from '../planDraft'
import { costChip } from '../format'
import { pageOf } from './describe'
import MapPageLayout from './MapPageLayout.vue'
import type { Focus } from './panelState'

const props = defineProps<{ card: MapCard; cards: MapCard[]; links: MapLink[]; now: number }>()
const emit = defineEmits<{ act: [focus: Focus] }>()
const { data, error } = useResource(
  () => [props.card.namespace, props.card.project, props.card.planInfo!.name],
  ([namespace, project, plan]) => getPlan(namespace, project, plan),
  ['plan'],
)
const questions = computed(() => data.value?.decisions.filter((d) => d.state === 'open') ?? [])
// Before the plan is here, the titles the card knows.
const drafts = computed(() => data.value?.drafts.map((d) => ({ key: d.key, title: draftLabel(d), text: d.draft, created: d.createdMilestoneIID })) ?? props.card.planInfo!.drafts.map((title, key) => ({ key: -key - 1, title, text: '', created: undefined })))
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
    <section class="grid gap-2">
      <h2 class="m-0 text-lg font-semibold">What the planner has in mind</h2>
      <p v-if="!drafts.length" class="m-0">There is no draft yet.</p>
      <ol class="m-0 grid list-none gap-2 p-0">
        <li v-for="(d, i) in drafts" :key="d.key" class="grid gap-2 rounded-lg border border-dashed border-(--map-rest) px-4 py-3 [overflow-wrap:anywhere]" data-map-page-draft>
          <div class="flex min-w-0 items-baseline gap-3">
            <span class="font-mono text-meta text-(--text-2)">{{ i + 1 }}</span>
            <h3 class="m-0 min-w-0 text-base font-semibold text-(--text)">{{ d.title }}<span v-if="d.created" class="font-normal text-(--text-2)"> · created as %{{ d.created }}</span></h3>
            <UButton v-if="d.text" class="ms-auto min-h-6 max-tablet:min-h-11" size="sm" color="neutral" variant="ghost" :label="read.has(d.key) ? 'Less' : 'Read it'" :aria-label="`${read.has(d.key) ? 'Hide' : 'Read'} ${d.title}`" :aria-expanded="read.has(d.key)" @click="toggle(d.key)" />
          </div>
          <Markdown v-if="read.has(d.key)" :text="d.text" :uploads="rewrite" class="rounded-md border border-(--border) bg-(--surface) px-4 py-3 text-sm" />
        </li>
      </ol>
    </section>
    <template #side>
      <div><dt>Project</dt><dd>{{ card.project }}</dd></div>
      <div v-if="cost"><dt>Cost so far</dt><dd data-map-page-cost>{{ cost }}</dd></div>
      <div v-if="error"><dt>Not loaded</dt><dd>{{ error }}</dd></div>
      <div><dt>More</dt><dd><RouterLink :to="pageOf(card)!">Edit the drafts and create the milestones</RouterLink></dd></div>
    </template>
  </MapPageLayout>
</template>

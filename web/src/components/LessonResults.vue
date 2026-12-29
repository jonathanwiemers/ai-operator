<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, reactive, ref, watch } from 'vue'
import { alertColor } from '../badgeTone'
import { getLessons } from '../client'
import type { LessonRow } from '../generated/views'
import { noProposals } from '../lessonDecide'
import { resultBadge, resultLine, resultShares, resultSummary } from '../lessonResults'
import { loadLessons } from '../lessons'
import { useNow, useResource } from '../live'
import { useLessonLink } from '../useLessonLink'
import LessonItem from './LessonItem.vue'
import LessonResult from './LessonResult.vue'

// LessonResults is Results of the Lessons page: the decided proposals of the
// project (namespace/name, null for all), a row each, by verdict as the server
// sorts them. A row opens to its result (LessonResult). Titles and reasons are
// untrusted: plain text, with hidden characters written out.
// wanted is the lesson a link names, 0 for none: the list goes on to it.
const props = defineProps<{ project: string | null; wanted: number }>()

// least is how many rows a load reads at least: a reload reads again all that
// are shown. Another project starts over.
let least = 0
watch(() => props.project, () => (least = 0))
const { data, error, loading, reload } = useResource(
  () => props.project ?? '',
  (project) => loadLessons((before) => getLessons({ view: 'results', project, before, lesson: props.wanted }), least, props.wanted),
  ['task', 'project'],
)
const rows = computed(() => data.value?.rows ?? [])
const has = (id: number) => rows.value.some((r) => r.id === id)
watch(rows, (r) => (least = Math.max(least, r.length)))

const loadingOlder = ref(false)
async function showOlder() {
  loadingOlder.value = true
  least = rows.value.length + 1
  await reload()
  loadingOlder.value = false
}

// looking: the lesson of a new link is being read, so it is not missing yet.
const looking = ref(false)
watch(() => props.wanted, async (id) => {
  if (!id || !data.value || has(id)) return
  looking.value = true
  await reload()
  looking.value = false
})

// The open rows by lesson: a live reload keeps them. A row that was open once
// has a key here and stays mounted.
const open = reactive<Record<number, boolean>>({})
const linked = useLessonLink(() => props.wanted, () => rows.value, (id) => (open[id] = true))
const missing = computed(() => !!props.wanted && !!data.value && !looking.value && !has(props.wanted))

const now = useNow()
const runs = (r: LessonRow) => data.value?.projects.find((p) => p.namespace === r.namespace && p.name === r.project)
const shown = computed(() => rows.value.map((r) => ({ r, badge: resultBadge(r), line: resultLine(r, runs(r), now.value), shares: resultShares(r) })))
const summary = computed(() => resultSummary(rows.value, !!data.value?.older))

const empty = computed(() => {
  if (data.value?.counts?.decide) return { title: 'No results yet.', description: 'Accepted, dismissed and expired proposals show here.' }
  return { title: 'No proposals yet.', description: noProposals(data.value?.projects ?? []) ?? 'The weekly runs found nothing to propose so far.' }
})
</script>

<template>
  <div class="min-w-0" data-lesson-view="results">
    <UAlert v-if="error" role="alert" :color="alertColor('danger')" variant="subtle" class="mb-3" :description="error" />
    <UAlert v-if="missing" role="status" :color="alertColor('info')" variant="subtle" class="mb-3" description="The linked proposal is not in this list." data-lesson-missing />
    <div v-if="loading && !data" class="empty">Loading…</div>
    <UEmpty v-else-if="data && !rows.length" icon="i-lucide-lightbulb" v-bind="empty" data-lessons-empty />
    <template v-else-if="data">
      <p class="mt-0 mb-3 text-meta text-(--text-2)" data-lessons-summary>{{ summary }}</p>
      <!-- From the tablet width the rows share the list's columns. -->
      <ul class="m-0 list-none divide-y divide-(--border) border-y border-(--border) p-0 tablet:grid tablet:grid-cols-[auto_minmax(0,1fr)_auto] tablet:gap-x-4" aria-label="Results">
        <LessonItem v-for="{ r, badge, line, shares } in shown" :key="r.id" :row="r" :badge="badge" :line="line" :open="open[r.id]" :linked="linked === r.id" @toggle="open[r.id] = !open[r.id]">
          <template v-if="shares" #aside><span data-lesson-shares><span class="sr-only">Before and after: </span>{{ shares }}</span></template>
          <LessonResult :row="r" :can-act="!!runs(r)?.canAct" @undone="reload" />
        </LessonItem>
      </ul>
    </template>
    <div v-if="data?.older" class="flex justify-center">
      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" :loading="loadingOlder" data-list-older @click="showOlder">Show older</UButton>
    </div>
  </div>
</template>

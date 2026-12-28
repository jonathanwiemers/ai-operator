<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, reactive, ref, watch } from 'vue'
import { alertColor } from '../badgeTone'
import { getLessons } from '../client'
import type { LessonRow } from '../generated/views'
import { resultBadge, resultLine, resultShares, resultSummary } from '../lessonResults'
import { lessonAnchor, loadLessons, visible } from '../lessons'
import { useNow, useResource } from '../live'
import { useLessonLink } from '../useLessonLink'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import LessonText from './LessonText.vue'

// LessonResults is Results of the Lessons page: the decided proposals of the
// project (namespace/name, null for all), a row each, by verdict as the server
// sorts them. A row opens to its change, why and evidence (LessonText). Titles
// and reasons are untrusted: plain text, with hidden characters written out.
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
  const projects = data.value?.projects ?? []
  return {
    title: 'No proposals yet.',
    description:
      projects.length && projects.every((p) => !p.enabled)
        ? 'Lessons are off here. Set spec.lessons.enabled to true on the AgentProject to get weekly proposals.'
        : 'The first run comes within a day, then one every week. It proposes a change once at least 3 milestones of the last 90 days show the same problem.',
  }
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
        <li
          v-for="{ r, badge, line, shares } in shown"
          :id="lessonAnchor(r.id)"
          :key="r.id"
          tabindex="-1"
          :aria-labelledby="`${lessonAnchor(r.id)}-title`"
          class="relative grid min-w-0 scroll-mt-4 grid-cols-[auto_minmax(0,1fr)] items-center gap-x-2 gap-y-1 py-3 text-sm transition-colors duration-300 motion-reduce:transition-none tablet:col-span-full tablet:grid-cols-subgrid tablet:items-start tablet:gap-x-4"
          :class="{ 'bg-(--tone-progress-bg)': linked === r.id }"
          :data-lesson="r.id"
          :data-lesson-state="r.state"
          :data-linked="linked === r.id || undefined"
        >
          <Badge :tone="badge.tone" class="w-fit" data-lesson-badge>{{ badge.label }}</Badge>
          <span v-if="shares" class="text-meta text-(--text-2) tabular-nums tablet:col-start-3 tablet:row-start-1 tablet:text-right" data-lesson-shares><span class="sr-only">Before and after: </span>{{ shares }}</span>
          <div class="col-span-full row-start-2 grid min-w-0 gap-0.5 tablet:col-span-1 tablet:col-start-2 tablet:row-start-1">
            <!-- On a phone the chevron stands in the first line, still part of the button. -->
            <UButton
              color="neutral"
              variant="link"
              class="min-h-11 min-w-0 justify-between p-0 text-left font-semibold text-(--text) tablet:min-h-0"
              :ui="{ trailingIcon: 'max-tablet:absolute max-tablet:top-3 max-tablet:right-0' }"
              :trailing-icon="open[r.id] ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
              :aria-expanded="!!open[r.id]"
              data-lesson-toggle
              @click="open[r.id] = !open[r.id]"
            >
              <span :id="`${lessonAnchor(r.id)}-title`" class="min-w-0 wrap-anywhere">{{ visible(r.title) }}</span>
            </UButton>
            <p class="m-0 min-w-0 text-meta text-(--text-2) wrap-anywhere" data-lesson-line>{{ line }}</p>
          </div>
          <div v-if="r.id in open" v-show="open[r.id]" class="col-span-full grid min-w-0 gap-3 pt-2 tablet:col-span-1 tablet:col-start-2" data-lesson-details>
            <LessonText :row="r" />
            <ExtLink v-if="r.issue" :href="r.issue.webURL" class="w-fit max-tablet:min-h-11" data-lesson-issue>Issue #{{ r.issue.iid }}</ExtLink>
          </div>
        </li>
      </ul>
    </template>
    <div v-if="data?.older" class="flex justify-center">
      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" :loading="loadingOlder" data-list-older @click="showOlder">Show older</UButton>
    </div>
  </div>
</template>

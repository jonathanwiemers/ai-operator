<script setup lang="ts">
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, nextTick, reactive, useTemplateRef } from 'vue'
import { useRoute } from 'vue-router'
import { session } from '../api'
import type { LessonProject, LessonRow, LooseIssues } from '../generated/views'
import { daysLeft, decideLine, howYouKnow, mergeLine, nothingToDecide, targetBadge } from '../lessonDecide'
import { lessonAnchor, whoMayAct } from '../lessons'
import { reloadViews, useNow } from '../live'
import { useLessonLink } from '../useLessonLink'
import LessonActions from './LessonActions.vue'
import LessonItem from './LessonItem.vue'
import LessonText from './LessonText.vue'

// LessonDecide is To decide of the Lessons page: a row per open proposal
// (rows). An open row has all an owner needs to decide without another click:
// the exact change, the why, how the effect will be measured, and Accept and
// Dismiss, or who may act. queues are the answers of the loose issues queues by
// project (namespace/name), wanted is the proposal a link names, 0 for none.
// Another project filter mounts it anew.
const props = defineProps<{
  rows: LessonRow[]
  projects: LessonProject[]
  queues: Record<string, Pick<LooseIssues, 'take' | 'ownerSubjects'> | null>
  wanted: number
  reload: () => Promise<void>
}>()
const key = (r: LessonRow) => `${r.namespace}/${r.project}`
const actsOn = computed(() => new Set(props.projects.filter((p) => p.canAct).map((p) => `${p.namespace}/${p.name}`)))
const who = (r: LessonRow) => whoMayAct('accept or dismiss', props.queues[key(r)]?.ownerSubjects ?? [], session.me?.username ?? '')

// acted: the proposals whose dialog is open. A reload during an accept no
// longer lists the proposal: it stays until the request is done and the
// dialog closed.
const acted = reactive(new Map<number, LessonRow>())
const shown = computed(() => [...props.rows, ...[...acted.values()].filter((a) => !props.rows.some((r) => r.id === a.id))].sort((a, b) => b.id - a.id))

// The open rows: a linked one, else the first. After a decision the new first
// one opens unless another is open (D1257-P5). A live reload changes none.
const open = reactive<Record<number, boolean>>({})
const linked = useLessonLink(() => props.wanted, () => props.rows, (id) => (open[id] = true))
function openFirst() {
  const first = shown.value[0]
  if (first && !shown.value.some((r) => open[r.id])) open[first.id] = true
}
openFirst()

// decided: the proposal is in Results now, or was refused. Its buttons are
// gone, so the focus moves on to the proposal that took its place.
const root = useTemplateRef('root')
async function decided(id: number) {
  const at = shown.value.findIndex((r) => r.id === id)
  await props.reload()
  reloadViews('task')
  acted.delete(id)
  openFirst()
  await nextTick()
  if (document.activeElement !== document.body) return
  const next = shown.value[Math.min(at, shown.value.length - 1)]
  const to = next ? document.getElementById(lessonAnchor(next.id)) : root.value
  to?.focus({ preventScroll: true })
}

const now = useNow()
const route = useRoute()
const results = computed(() => [{ label: 'See the results', color: 'neutral' as const, variant: 'outline' as const, to: { query: { ...route.query, view: 'results' } } }])
</script>

<template>
  <div ref="root" tabindex="-1" role="group" aria-label="To decide" class="min-w-0 outline-none" data-lesson-view="decide">
    <UEmpty v-if="!shown.length" icon="i-lucide-lightbulb" title="Nothing to decide." :description="nothingToDecide(projects, now)" :actions="results" data-lessons-empty />
    <template v-else>
      <p class="mt-0 mb-3 text-meta text-(--text-2)">A proposal changes nothing until you accept it.</p>
      <!-- From the tablet width the rows share the list's columns. -->
      <ul class="m-0 list-none divide-y divide-(--border) border-y border-(--border) p-0 tablet:grid tablet:grid-cols-[auto_minmax(0,1fr)_auto] tablet:gap-x-4" aria-label="Proposals">
        <LessonItem
          v-for="r in shown"
          :key="r.id"
          :row="r"
          :badge="{ label: targetBadge(r), tone: 'neutral' }"
          :line="decideLine(r)"
          :open="open[r.id]"
          :linked="linked === r.id"
          @toggle="open[r.id] = !open[r.id]"
        >
          <template #aside><span data-lesson-left>{{ daysLeft(r.createdAt, now) }}</span></template>
          <LessonText :row="r" />
          <div class="grid min-w-0 gap-1">
            <span class="text-xs font-semibold text-(--text-3)">How you will know</span>
            <p class="m-0 min-w-0 wrap-anywhere" data-lesson-know>{{ howYouKnow(r) }}</p>
          </div>
          <div v-if="acted.has(r.id) || actsOn.has(key(r))" class="flex flex-wrap items-center gap-x-3 gap-y-2">
            <LessonActions :row="r" @opened="acted.set(r.id, r)" @closed="acted.delete(r.id)" @decided="decided(r.id)" />
            <p v-if="mergeLine(r, queues[key(r)]?.take)" class="m-0 text-meta text-(--text-2)" data-lesson-merge>{{ mergeLine(r, queues[key(r)]?.take) }}</p>
          </div>
          <p v-else class="m-0 text-meta text-(--text-2)" data-lesson-who>{{ who(r) }}</p>
        </LessonItem>
      </ul>
    </template>
  </div>
</template>

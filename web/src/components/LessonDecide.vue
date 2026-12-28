<script setup lang="ts">
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, nextTick, reactive, useTemplateRef } from 'vue'
import { session } from '../api'
import type { LessonProject, LessonRow } from '../generated/views'
import { lessonAnchor, whoMayAct } from '../lessons'
import { reloadViews } from '../live'
import { useLessonLink } from '../useLessonLink'
import LessonActions from './LessonActions.vue'
import LessonCard from './LessonCard.vue'

// LessonDecide is To decide of the Lessons page: the open proposals (rows),
// with Accept and Dismiss, or who may act. owners are the logins by project
// (namespace/name), wanted is the proposal a link names, 0 for none.
const props = defineProps<{ rows: LessonRow[]; projects: LessonProject[]; owners: Record<string, string[]>; wanted: number; reload: () => Promise<void> }>()
const linked = useLessonLink(() => props.wanted, () => props.rows)
const key = (r: LessonRow) => `${r.namespace}/${r.project}`
const actsOn = computed(() => new Set(props.projects.filter((p) => p.canAct).map((p) => `${p.namespace}/${p.name}`)))
const who = (r: LessonRow) => whoMayAct('accept or dismiss', props.owners[key(r)] ?? [], session.me?.username ?? '')

// acted: the proposals whose dialog is open. A reload during an accept no
// longer lists the proposal: it stays until the request is done and the
// dialog closed.
const acted = reactive(new Map<number, LessonRow>())
const shown = computed(() => [...props.rows, ...[...acted.values()].filter((a) => !props.rows.some((r) => r.id === a.id))].sort((a, b) => b.id - a.id))

// decided: the proposal is in Results now, or was refused. Its buttons are
// gone, so the focus moves on to the proposal that took its place.
const root = useTemplateRef('root')
async function decided(id: number) {
  const at = shown.value.findIndex((r) => r.id === id)
  await props.reload()
  reloadViews('task')
  acted.delete(id)
  await nextTick()
  if (document.activeElement !== document.body) return
  const next = shown.value[Math.min(at, shown.value.length - 1)]
  const to = next ? document.getElementById(lessonAnchor(next.id)) : root.value
  to?.focus({ preventScroll: true })
}
</script>

<template>
  <div ref="root" tabindex="-1" role="group" aria-label="To decide" class="min-w-0 outline-none" data-lesson-view="decide">
    <UEmpty v-if="!shown.length" icon="i-lucide-lightbulb" title="Nothing to decide." description="The weekly runs propose changes. What was decided is in Results." data-lessons-empty />
    <div v-else class="divide-y divide-(--border)">
      <LessonCard v-for="r in shown" :key="r.id" :row="r" :linked="linked === r.id">
        <LessonActions v-if="acted.has(r.id) || actsOn.has(key(r))" :row="r" @opened="acted.set(r.id, r)" @closed="acted.delete(r.id)" @decided="decided(r.id)" />
        <p v-else class="m-0 text-meta text-(--text-2)" data-lesson-who>{{ who(r) }}</p>
      </LessonCard>
    </div>
  </div>
</template>

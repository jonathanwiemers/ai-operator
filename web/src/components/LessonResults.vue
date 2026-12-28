<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, ref, watch } from 'vue'
import { alertColor } from '../badgeTone'
import { getLessons } from '../client'
import { loadLessons } from '../lessons'
import { useResource } from '../live'
import { useLessonLink } from '../useLessonLink'
import LessonCard from './LessonCard.vue'

// LessonResults is Results of the Lessons page: the decided proposals of the
// project (namespace/name, null for all), by verdict as the server sorts them.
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
const linked = useLessonLink(() => props.wanted, () => rows.value)
const missing = computed(() => !!props.wanted && !!data.value && !looking.value && !has(props.wanted))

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
    <div v-else class="divide-y divide-(--border)">
      <LessonCard v-for="r in rows" :key="r.id" :row="r" :linked="linked === r.id" />
    </div>
    <div v-if="data?.older" class="flex justify-center">
      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" :loading="loadingOlder" data-list-older @click="showOlder">Show older</UButton>
    </div>
  </div>
</template>

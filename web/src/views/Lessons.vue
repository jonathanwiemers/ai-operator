<script setup lang="ts">
// /lessons (R5 of the milestone "Lessons"): the proposals of the weekly
// lessons runs across projects, open ones first, then the decided ones, with
// a project filter (?project=namespace/name). The server filters and pages.
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UDashboardToolbar from '@nuxt/ui/components/DashboardToolbar.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import USelectMenu from '@nuxt/ui/components/SelectMenu.vue'
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { session } from '../api'
import { alertColor } from '../badgeTone'
import { getLessons, getLooseIssues, getProjects } from '../client'
import LessonActions from '../components/LessonActions.vue'
import LessonCard from '../components/LessonCard.vue'
import LessonRunNow from '../components/LessonRunNow.vue'
import LessonRuns from '../components/LessonRuns.vue'
import { further, lessonAnchor, lessonFromHash, loadLessons, projectFromQuery, whoMayAct } from '../lessons'
import { reloadViews, useResource } from '../live'
import { pageHeaderUi, toolbarUi } from '../pageHeader'

const route = useRoute()
const router = useRouter()
const picked = computed(() => projectFromQuery(route.query.project))
const wanted = computed(() => lessonFromHash(route.hash))

// pages is how many pages the list shows; another project starts over.
const pages = ref(1)
watch(picked, () => (pages.value = 1))
const { data, error, notFound, loading, reload } = useResource(
  () => picked.value ?? '',
  (project) => loadLessons((before) => getLessons(project, before), pages.value, wanted.value),
  ['task', 'project'],
)
const loadingOlder = ref(false)
async function showOlder() {
  loadingOlder.value = true
  pages.value = (data.value?.pages ?? 1) + 1
  await reload()
  loadingOlder.value = false
}

// The menu lists every project: a filtered answer names only its own.
const { data: all } = useResource(() => 'projects', () => getProjects(), ['project'])
const projectItems = computed(() => {
  const items = (all.value ?? []).map((p) => ({ label: p.name, value: `${p.namespace}/${p.name}` }))
  if (picked.value && !items.some((i) => i.value === picked.value)) items.push({ label: picked.value, value: picked.value })
  return [{ label: 'All projects', value: 'all' }, ...items]
})
function setProject(v: string) {
  void router.replace({ query: { ...route.query, project: v === 'all' ? undefined : v } })
}

const rows = computed(() => data.value?.rows ?? [])
const projects = computed(() => data.value?.projects ?? [])
const meta = computed(() => `${rows.value.filter((r) => r.state === 'open').length} open`)
const off = computed(() => projects.value.length > 0 && projects.value.every((p) => !p.enabled))

// owners are the logins who may act, by project: read once for each project
// whose proposals or Run now the caller sees but may not use. The Desk knows
// them from the loose issues queue only; without it the line names no one.
const owners = reactive<Record<string, string[]>>({})
const actsOn = computed(() => new Set(projects.value.filter((p) => p.canAct).map((p) => `${p.namespace}/${p.name}`)))
watch(data, () => {
  const seen = rows.value.filter((r) => r.state === 'open').map((r) => `${r.namespace}/${r.project}`)
  for (const key of new Set(picked.value ? [...seen, picked.value] : seen)) {
    if (actsOn.value.has(key) || owners[key]) continue
    owners[key] = []
    const [namespace, name] = key.split('/') as [string, string]
    getLooseIssues(namespace, name).then((l) => (owners[key] = l.ownerSubjects), () => undefined)
  }
})
const who = (key: string) => whoMayAct('accept or dismiss', owners[key] ?? [], session.me?.username ?? '')

// acted: the proposals whose dialog was opened. Their actions stay mounted
// once decided, without buttons, to finish the request and close the dialog.
const acted = reactive(new Set<number>())

// decided: the proposal moved to the decided ones or was refused. The focus
// follows it, as its buttons are gone.
async function decided(id: number) {
  await reload()
  reloadViews('task')
  await nextTick()
  if (document.activeElement === document.body) document.getElementById(lessonAnchor(id))?.focus({ preventScroll: true })
}

// A #lesson-<id> link scrolls to its proposal once it is there, moves the
// focus to it and highlights it briefly. followed keeps a live reload from
// scrolling again. missing says why a link found nothing.
const linked = ref(0)
let followed = 0
let flash: ReturnType<typeof setTimeout> | undefined
const missing = computed(() => {
  const id = wanted.value
  if (!data.value || !id || rows.value.some((r) => r.id === id)) return ''
  return further(data.value, id) ? 'The linked proposal is further down. Use Show older to get to it.' : 'The linked proposal is not in this list.'
})
function follow() {
  const id = wanted.value
  if (!id || id === followed || !rows.value.some((r) => r.id === id)) return
  followed = id
  void nextTick(() => {
    const card = document.getElementById(lessonAnchor(id))
    card?.scrollIntoView({ block: 'start' })
    card?.focus({ preventScroll: true })
    linked.value = id
    clearTimeout(flash)
    flash = setTimeout(() => (linked.value = 0), 2000)
  })
}
watch(data, (d) => {
  if (d) pages.value = Math.max(pages.value, d.pages)
  follow()
})
watch(wanted, (id) => {
  followed = 0
  if (id && data.value && !rows.value.some((r) => r.id === id)) void reload()
  else follow()
})
onBeforeUnmount(() => clearTimeout(flash))
</script>

<template>
  <div class="page">
    <UPageHeader title="Lessons" :description="data ? meta : undefined" :ui="pageHeaderUi" />
    <UDashboardToolbar :ui="toolbarUi" data-tab-toolbar>
      <template #left>
        <USelectMenu
          :model-value="picked ?? 'all'"
          :items="projectItems"
          value-key="value"
          :search-input="false"
          trailing-icon="i-lucide-chevron-down"
          selected-icon="i-lucide-check"
          class="min-h-11 w-full tablet:min-h-0 tablet:w-auto tablet:min-w-40"
          :ui="{ base: 'text-base/5 tablet:text-sm/5', item: 'min-h-11 tablet:min-h-0' }"
          aria-label="Project"
          data-lessons-project
          @update:model-value="setProject($event as string)"
        />
      </template>
      <template #right>
        <LessonRunNow :projects="projects" :picked="picked" :owners="owners[picked ?? ''] ?? []" @requested="reload" />
      </template>
    </UDashboardToolbar>
    <UAlert v-if="error" role="alert" :color="alertColor('danger')" variant="subtle" class="mb-3" :description="error" />
    <UEmpty v-if="notFound" icon="i-lucide-lightbulb" title="No such project." description="Pick another one above." />
    <div v-else-if="loading && !data" class="empty">Loading…</div>
    <template v-else-if="data">
      <LessonRuns v-if="projects.length" :key="picked ?? ''" :projects="projects" />
      <UAlert v-if="missing" role="status" :color="alertColor('info')" variant="subtle" class="mb-3" :description="missing" data-lesson-missing />
      <UEmpty
        v-if="!rows.length"
        icon="i-lucide-lightbulb"
        title="No proposals yet."
        :description="
          off
            ? 'Lessons are off here. Set spec.lessons.enabled to true on the AgentProject to get weekly proposals.'
            : 'The first run comes within a day, then one every week. It proposes a change once at least 3 milestones of the last 90 days show the same problem.'
        "
        data-lessons-empty
      />
      <div v-else class="divide-y divide-(--border)" data-lessons>
        <LessonCard v-for="r in rows" :key="r.id" :row="r" :linked="linked === r.id">
          <LessonActions
            v-if="acted.has(r.id) || (r.state === 'open' && actsOn.has(`${r.namespace}/${r.project}`))"
            :row="r"
            @opened="acted.add(r.id)"
            @decided="decided(r.id)"
          />
          <p v-else-if="r.state === 'open'" class="m-0 text-meta text-(--text-2)" data-lesson-who>{{ who(`${r.namespace}/${r.project}`) }}</p>
        </LessonCard>
      </div>
      <div v-if="data.older" class="flex justify-center">
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" :loading="loadingOlder" data-list-older @click="showOlder">Show older</UButton>
      </div>
    </template>
  </div>
</template>

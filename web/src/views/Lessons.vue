<script setup lang="ts">
// /lessons: the frame of the Lessons page: the switch of its views
// (lessonViews), the project filter (?project=namespace/name) and the open
// view: the open proposals (LessonDecide), the decided ones (LessonResults) or
// the weekly runs (LessonRuns). It loads the open proposals, which come with
// the numbers of both views and the projects.
import UAlert from '@nuxt/ui/components/Alert.vue'
import UDashboardToolbar from '@nuxt/ui/components/DashboardToolbar.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import USelectMenu from '@nuxt/ui/components/SelectMenu.vue'
import UTabs from '@nuxt/ui/components/Tabs.vue'
import { computed, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { alertColor } from '../badgeTone'
import { getLessons, getLooseIssues, getProjects } from '../client'
import LessonDecide from '../components/LessonDecide.vue'
import LessonResults from '../components/LessonResults.vue'
import LessonRunNow from '../components/LessonRunNow.vue'
import LessonRuns from '../components/LessonRuns.vue'
import { lessonFromHash, projectFromQuery } from '../lessons'
import { lessonView, lessonViews, type LessonView } from '../lessonViews'
import { useResource } from '../live'
import { pageHeaderUi, pillTabsUi, toolbarUi } from '../pageHeader'

const route = useRoute()
const router = useRouter()
const picked = computed(() => projectFromQuery(route.query.project))
const { data, error, notFound, loading, reload } = useResource(
  () => picked.value ?? '',
  (project) => getLessons({ view: 'decide', project }),
  ['task', 'project'],
)
const rows = computed(() => data.value?.rows ?? [])
const projects = computed(() => data.value?.projects ?? [])

// anyOpen decides the default view: once per visit, with the first data.
const anyOpen = ref<boolean | null>(null)
watch(data, (d) => void (d && (anyOpen.value ??= d.rows.length > 0)))

// A #lesson-<id> link beats ?view= (D1255-P2). linked is its view, null until
// it is decided: once per link, so the page stays when the lesson is decided.
const wanted = computed(() => lessonFromHash(route.hash))
const linked = ref<LessonView | null>(null)
const isOpen = () => rows.value.some((r) => r.id === wanted.value)
function link() {
  if (wanted.value && data.value) linked.value ??= isOpen() ? 'decide' : 'results'
}
watch(data, link)
watch(wanted, async () => {
  linked.value = null
  // The proposal may be newer than what is shown.
  if (wanted.value && data.value && !isOpen()) await reload()
  link()
})

const view = computed(() => (wanted.value ? linked.value : lessonView(route.query.view, anyOpen.value)))
const views = computed(() => lessonViews(data.value?.counts))
// Nuxt UI's label of the selected pill is 3.2:1 on the red in dark; white is
// 5.4:1, as on primaryButton. The other switches still have this gap (#641).
const switchUi = { ...pillTabsUi, trigger: `${pillTabsUi.trigger} data-[state=active]:text-white` }
function setView(v: string | number) {
  void router.replace({ query: { ...route.query, view: String(v) } })
}
// A view is mounted when it is first opened and hidden from then on.
const visited = reactive(new Set<LessonView>())
watch(view, (v) => void (v && visited.add(v)), { immediate: true })

// The menu lists every project: a filtered answer names only its own.
const { data: all } = useResource(() => 'projects', () => getProjects(), ['project'])
const projectItems = computed(() => {
  const items = (all.value ?? []).map((p) => ({ label: p.name, value: `${p.namespace}/${p.name}` }))
  if (picked.value && !items.some((i) => i.value === picked.value)) items.push({ label: picked.value, value: picked.value })
  return [{ label: 'All projects', value: 'all' }, ...items]
})
// Another filter drops a link, whose view then goes into the URL to stay.
function setProject(v: string) {
  const query = { ...route.query, project: v === 'all' ? undefined : v }
  void router.replace({ query: linked.value ? { ...query, view: linked.value } : query })
}

// owners are the logins who may act, by project: read once for each project
// whose proposals or Run now the caller sees but may not use. The Desk knows
// them from the loose issues queue only; without it the line names no one.
const owners = reactive<Record<string, string[]>>({})
watch(data, () => {
  const seen = rows.value.map((r) => `${r.namespace}/${r.project}`)
  for (const key of new Set(picked.value ? [...seen, picked.value] : seen)) {
    if (owners[key] || projects.value.some((p) => p.canAct && `${p.namespace}/${p.name}` === key)) continue
    owners[key] = []
    const [namespace, name] = key.split('/') as [string, string]
    getLooseIssues(namespace, name).then((l) => (owners[key] = l.ownerSubjects), () => undefined)
  }
})
</script>

<template>
  <div class="page">
    <UPageHeader title="Lessons" :ui="pageHeaderUi" />
    <UDashboardToolbar :ui="toolbarUi" data-tab-toolbar>
      <template #left>
        <UTabs
          :model-value="view ?? ''"
          :items="views"
          variant="pill"
          size="sm"
          :content="false"
          :ui="switchUi"
          aria-label="View"
          data-lesson-view-switch
          @update:model-value="setView"
        />
      </template>
      <template #right>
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
        <LessonRunNow v-if="view === 'runs'" :projects="projects" :picked="picked" :owners="owners[picked ?? ''] ?? []" @requested="reload" />
      </template>
    </UDashboardToolbar>
    <UAlert v-if="error" role="alert" :color="alertColor('danger')" variant="subtle" class="mb-3" :description="error" />
    <UEmpty v-if="notFound" icon="i-lucide-lightbulb" title="No such project." description="Pick another one above." />
    <template v-else>
      <div v-if="loading && !data && view !== 'results'" class="empty">Loading…</div>
      <LessonDecide v-if="data && visited.has('decide')" v-show="view === 'decide'" :rows="rows" :projects="projects" :owners="owners" :wanted="linked === 'decide' ? wanted : 0" :reload="reload" />
      <LessonResults v-if="visited.has('results')" v-show="view === 'results'" :project="picked" :wanted="linked === 'results' ? wanted : 0" />
      <LessonRuns v-if="data && visited.has('runs')" v-show="view === 'runs'" :key="picked ?? ''" :projects="projects" />
    </template>
  </div>
</template>

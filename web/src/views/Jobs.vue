<script setup lang="ts">
// /jobs: the agent jobs that other apps started: a card per app and one list,
// newest first, with a filter by state (?state=) and by app (?client=). The open
// row is ?job=<uid>, so it can be linked; one that the list does not show
// stands above it.
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UDashboardToolbar from '@nuxt/ui/components/DashboardToolbar.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import USelectMenu from '@nuxt/ui/components/SelectMenu.vue'
import { computed, nextTick, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { alertColor } from '../badgeTone'
import { getJob, getJobs } from '../client'
import ExtLink from '../components/ExtLink.vue'
import JobApps from '../components/JobApps.vue'
import JobDetails from '../components/JobDetails.vue'
import JobItem from '../components/JobItem.vue'
import type { JobApp } from '../generated/views'
import { appName, historyNotes, jobsGuide, loadJobs, stateFromQuery, stateItems } from '../jobs'
import { useResource } from '../live'
import { pageHeaderUi, toolbarUi } from '../pageHeader'

const route = useRoute()
const router = useRouter()
const text = (q: unknown) => (typeof q === 'string' ? q : '')
const state = computed(() => stateFromQuery(route.query.state))
const app = computed(() => text(route.query.client))
const wanted = computed(() => text(route.query.job))
const setQuery = (q: Record<string, string | undefined>) => router.replace({ query: { ...route.query, ...q } })

// least is how many jobs a load reads at least: a reload reads again all that
// are shown. Another filter starts over.
let least = 0
watch([state, app], () => (least = 0), { flush: 'sync' })
const { data, error, loading, reload } = useResource(
  () => [state.value, app.value],
  ([s, client]) => loadJobs((before) => getJobs({ state: s, client, before }), least),
  ['job', 'project'],
)
const jobs = computed(() => data.value?.jobs ?? [])
watch(jobs, (j) => (least = Math.max(least, j.length)))
const loadingOlder = ref(false)
async function showOlder() {
  const shown = jobs.value.length
  loadingOlder.value = true
  least = shown + 1
  await reload()
  loadingOlder.value = false
  await keepFocus(jobs.value[shown]?.uid)
}

// keepFocus moves focus to the row uid when the focused button is gone.
const page = useTemplateRef('page')
async function keepFocus(uid = '') {
  await nextTick()
  if (document.activeElement && document.activeElement !== document.body) return
  page.value?.querySelector<HTMLElement>(`[data-job="${CSS.escape(uid)}"] [data-job-toggle]`)?.focus({ preventScroll: true })
}

const { data: detail, error: detailError, loading: detailLoading, notFound } = useResource(() => wanted.value || null, (uid) => getJob(uid), ['job'])
const outside = computed(() => (data.value && detail.value && !jobs.value.some((j) => j.uid === detail.value?.uid) ? detail.value : null))
// What an open row says without details, and what the page says when no row is
// there to say it. While another job loads, both would be about the last one.
const detailNote = computed(() => (detailLoading.value ? 'Loading…' : (detailError.value ?? (notFound.value ? 'This job is no longer kept.' : 'Loading…'))))
const linkedNote = computed(() => {
  if (!wanted.value || detailLoading.value || loading.value || outside.value || jobs.value.some((j) => j.uid === wanted.value)) return ''
  return detailError.value ?? (notFound.value ? 'The linked job does not exist, or is no longer kept.' : '')
})
const lists = computed(() => [
  { label: 'Linked job', jobs: outside.value ? [outside.value] : [] },
  { label: 'Jobs', jobs: jobs.value },
])

// While the next filter loads there is no data: the cards and the menu stay. An
// app of the URL that is not registered is in the menu too, to pick another.
const apps = shallowRef<JobApp[]>([])
watch(data, (d) => void (d && (apps.value = d.apps)))
const appItems = computed(() => {
  const names = apps.value.map((a) => a.name)
  if (app.value && !names.includes(app.value)) names.push(app.value)
  return [{ label: 'All apps', value: 'all' }, ...names.map((n) => ({ label: appName(n), value: n }))]
})
const filtered = computed(() => !!state.value || !!app.value)
const menu = {
  valueKey: 'value',
  searchInput: false,
  trailingIcon: 'i-lucide-chevron-down',
  selectedIcon: 'i-lucide-check',
  class: 'min-h-11 w-full tablet:min-h-0 tablet:w-auto tablet:min-w-40',
  ui: { base: 'text-base/5 tablet:text-sm/5', item: 'min-h-11 tablet:min-h-0' },
} as const
// Another filter closes the open row.
const pick = (key: 'state' | 'client', v: string) => setQuery({ [key]: v === 'all' ? undefined : v, job: undefined })
async function toggle(uid: string) {
  await setQuery({ job: wanted.value === uid ? undefined : uid })
  // A closed linked job is gone with its button. Every other row stays, also
  // where a click does not focus a button (Safari).
  if (!jobs.value.some((j) => j.uid === uid)) await keepFocus(jobs.value[0]?.uid)
}
</script>

<template>
  <div ref="page" class="page">
    <UPageHeader title="Jobs" description="What other apps let agents do." :ui="pageHeaderUi" />
    <UAlert v-if="error" role="alert" :color="alertColor('danger')" variant="subtle" class="mb-3" :description="error" />
    <UAlert v-if="data && data.history !== 'on'" role="status" :color="alertColor(data.history === 'down' ? 'warning' : 'info')" variant="subtle" class="mb-3" :description="historyNotes[data.history]" data-jobs-history />
    <UAlert v-if="linkedNote" role="status" :color="alertColor(detailError ? 'danger' : 'info')" variant="subtle" class="mb-3" :description="linkedNote" data-job-missing />
    <JobApps v-if="apps.length" :apps="apps" />
    <UDashboardToolbar :ui="toolbarUi" data-tab-toolbar>
      <template #left>
        <USelectMenu :model-value="state || 'all'" :items="stateItems" v-bind="menu" aria-label="State" data-jobs-state @update:model-value="pick('state', $event as string)" />
        <USelectMenu v-if="apps.length > 1 || app" :model-value="app || 'all'" :items="appItems" v-bind="menu" aria-label="App" data-jobs-app @update:model-value="pick('client', $event as string)" />
      </template>
    </UDashboardToolbar>
    <div v-if="loading && !data" class="empty">Loading…</div>
    <template v-else-if="data">
      <template v-for="l in lists" :key="l.label">
        <!-- From the tablet width the rows share the list's columns. -->
        <ul v-if="l.jobs.length" class="m-0 mb-3 list-none divide-y divide-(--border) border-y border-(--border) p-0 tablet:grid tablet:grid-cols-[auto_minmax(0,1fr)_auto] tablet:gap-x-4" :aria-label="l.label">
          <JobItem v-for="j in l.jobs" :key="j.uid" :job="j" :open="wanted === j.uid" @toggle="toggle(j.uid)">
            <JobDetails v-if="detail?.uid === j.uid" :job="detail" />
            <p v-else class="m-0 text-(--text-3)">{{ detailNote }}</p>
          </JobItem>
        </ul>
      </template>
      <UEmpty v-if="!jobs.length && filtered" icon="i-lucide-bot" title="No jobs match the filter." data-jobs-empty />
      <UEmpty v-else-if="!jobs.length" icon="i-lucide-bot" title="No jobs yet" data-jobs-empty>
        <template #description>Jobs that your apps start show here. <ExtLink :href="jobsGuide">Run jobs from your app</ExtLink></template>
      </UEmpty>
      <div v-if="data.next" class="flex justify-center">
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" :loading="loadingOlder" data-list-older @click="showOlder">Show older</UButton>
      </div>
    </template>
  </div>
</template>

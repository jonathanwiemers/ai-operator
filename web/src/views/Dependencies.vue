<script setup lang="ts">
// /dependencies (R8 of "Renovate merge requests get an assessment"): the
// open Renovate merge requests of every enabled project, with a project
// filter (?project=namespace/name), a verdict filter and Check now.
import UDashboardToolbar from '@nuxt/ui/components/DashboardToolbar.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import USelectMenu from '@nuxt/ui/components/SelectMenu.vue'
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getDependencies } from '../client'
import DependenciesCheckNow from '../components/DependenciesCheckNow.vue'
import DependenciesTable from '../components/DependenciesTable.vue'
import { dependenciesMeta, filterRows, projectKey, verdictItems, type VerdictGroup } from '../dependencies'
import { useNow, useResource } from '../live'
import { pageHeaderUi, toolbarUi } from '../pageHeader'

const route = useRoute()
const router = useRouter()
const now = useNow()
const { data, error, loading, reload } = useResource(() => 'dependencies', () => getDependencies(), ['task'])

const projects = computed(() => data.value?.projects ?? [])
const picked = computed(() => {
  const q = route.query.project
  return typeof q === 'string' && projects.value.some((p) => projectKey(p) === q) ? q : null
})
const verdict = ref('all')
const rows = computed(() => filterRows(data.value?.rows ?? [], picked.value, verdict.value === 'all' ? null : (verdict.value as VerdictGroup)))
const meta = computed(() =>
  dependenciesMeta(
    rows.value,
    projects.value.filter((p) => !picked.value || projectKey(p) === picked.value),
    now.value,
  ),
)

const projectItems = computed(() => [
  { label: 'All projects', value: 'all' },
  ...projects.value.map((p) => ({ label: p.name, value: projectKey(p) })),
])
function setProject(v: string) {
  void router.replace({ query: { ...route.query, project: v === 'all' ? undefined : v } })
}
const menu = {
  valueKey: 'value',
  trailingIcon: 'i-lucide-chevron-down',
  selectedIcon: 'i-lucide-check',
  class: 'min-h-11 w-full tablet:min-h-0 tablet:w-auto tablet:min-w-40',
  ui: { base: 'text-base/5 tablet:text-sm/5', item: 'min-h-11 tablet:min-h-0' },
} as const
</script>

<template>
  <div class="page">
    <UPageHeader title="Dependencies" :description="data ? meta : undefined" :ui="pageHeaderUi" />
    <UDashboardToolbar :ui="toolbarUi" data-tab-toolbar>
      <template #left>
        <USelectMenu
          :model-value="picked ?? 'all'"
          :items="projectItems"
          :search-input="false"
          v-bind="menu"
          aria-label="Project"
          data-dependencies-project
          @update:model-value="setProject($event as string)"
        />
        <USelectMenu v-model="verdict" :items="verdictItems" :search-input="false" v-bind="menu" aria-label="Verdict" data-dependencies-verdict />
      </template>
      <template #right>
        <DependenciesCheckNow :projects="projects" :picked="picked" @checked="reload" />
      </template>
    </UDashboardToolbar>
    <div v-if="error" class="text-(--text-3)" role="alert">{{ error }}</div>
    <div v-else-if="loading && !data" class="empty">Loading…</div>
    <DependenciesTable v-else :rows="rows" :projects="projects" :picked="picked" @changed="reload" />
  </div>
</template>

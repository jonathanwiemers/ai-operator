<script setup lang="ts">
import { computed } from 'vue'
import { getDependencies } from '../client'
import { projectKey } from '../dependencies'
import { useResource } from '../live'
import DependenciesCheckNow from './DependenciesCheckNow.vue'
import DependenciesTable from './DependenciesTable.vue'

// A project's Dependencies tab: the table of the Dependencies page with the
// project fixed, and Check now (R9 of "Renovate merge requests get an
// assessment"); a row's title opens its page. The page body scrolls, not the table.
const props = defineProps<{ namespace: string; name: string }>()
const key = computed(() => projectKey({ namespace: props.namespace, name: props.name }))
const { data, error, loading, reload } = useResource(() => key.value, (k) => getDependencies(k), ['task'])
const projects = computed(() => data.value?.projects ?? [])
</script>

<template>
  <div class="flex flex-col gap-3">
    <div class="flex justify-end">
      <DependenciesCheckNow :projects="projects" :picked="key" @checked="reload" />
    </div>
    <div v-if="error" class="text-(--text-3)" role="alert">{{ error }}</div>
    <div v-else-if="loading && !data" class="empty">Loading…</div>
    <DependenciesTable v-else :rows="data?.rows ?? []" :projects="projects" :picked="key" project @changed="reload" />
  </div>
</template>

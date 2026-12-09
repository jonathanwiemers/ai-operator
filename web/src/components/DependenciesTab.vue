<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { computed } from 'vue'
import { alertColor } from '../badgeTone'
import { getDependencies } from '../client'
import { chatOffNotice, projectKey } from '../dependencies'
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
// The project has agents.chat: false, so Check now and the row actions are off.
const chatOff = computed(() => projects.value.some((p) => projectKey(p) === key.value && p.chatOff))
</script>

<template>
  <div class="flex flex-col gap-3">
    <UAlert v-if="chatOff" :color="alertColor('warning')" variant="subtle" :description="chatOffNotice" :ui="{ description: 'opacity-100' }" data-chat-off />
    <div class="flex justify-end">
      <DependenciesCheckNow :projects="projects" :picked="key" @checked="reload" />
    </div>
    <div v-if="error" class="text-(--text-3)" role="alert">{{ error }}</div>
    <div v-else-if="loading && !data" class="empty">Loading…</div>
    <DependenciesTable v-else :rows="data?.rows ?? []" :projects="projects" :picked="key" project @changed="reload" />
  </div>
</template>

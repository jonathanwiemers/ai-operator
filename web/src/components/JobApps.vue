<script setup lang="ts">
import type { JobApp } from '../generated/views'
import { appName, figuresText, slotsText } from '../jobs'
import Badge from './Badge.vue'
import StatTile from './StatTile.vue'

// JobApps are the cards of the apps on the Jobs page: what runs, what waits and
// what the last day and week came to. A card links to the app's project.
defineProps<{ apps: JobApp[] }>()
</script>

<template>
  <section class="mb-4 grid gap-3 tablet:grid-cols-2 desktop:grid-cols-3" aria-label="Apps">
    <StatTile v-for="a in apps" :key="a.name" :label="appName(a.name)" :value="slotsText(a)" :to="{ name: 'stream-project', params: { namespace: a.namespace, name: a.project } }" :data-job-app="a.name">
      <template #sub>
        <span class="block tabular-nums">24 hours: {{ figuresText(a.day) }}</span>
        <span v-if="a.week" class="block tabular-nums">7 days: {{ figuresText(a.week) }}</span>
        <Badge v-if="a.failing" tone="danger" class="mt-1" data-job-app-failing>Last 3 jobs failed</Badge>
      </template>
    </StatTile>
  </section>
</template>

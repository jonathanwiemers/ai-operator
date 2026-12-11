<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import MilestoneList from './MilestoneList.vue'
import { getMilestones } from '../client'
import { useResource } from '../live'
import { sortInProgress } from '../milestoneRows'

// The milestone lists of the dashboard (across projects) and of a project
// page (namespace and name given): In progress, then Recently done, the
// newest 10 until Show all loads up to 200 (the API's cap). Done
// milestones need the research database: without it the section says so.
// Both reload on project and task changes. doneOnly leaves out In progress
// and its fetch (the Overview's Projects tab, whose cards say what is in work).
// limit fetches that many done milestones and drops Show all, title replaces
// the heading Recently done (a project's History tab: Done, up to 200).
// With limit and moreTo (the Queue view: the newest 5) it fetches one row
// more, shows limit rows, and links All in History to moreTo when it got
// the extra one; there is no Show all.
const props = defineProps<{ namespace?: string; name?: string; doneOnly?: boolean; limit?: number; title?: string; moreTo?: RouteLocationRaw }>()

const RECENT = 10
const ALL = 200

const perProject = computed(() => !!props.namespace && !!props.name)
const project = computed(() => (perProject.value ? `${props.namespace}/${props.name}` : undefined))
const showAll = ref(false)

// The done list is keyed on the project and the number of rows it fetches
// only: moreTo is an object the Queue view rebuilds on every live project
// reload, so only whether it is set counts.
const open = useResource(
  () => (props.doneOnly ? null : ['open', project.value]),
  ([, project]) => getMilestones({ state: 'open', project }),
  ['project', 'task'],
)
const done = useResource(
  () => ['done', project.value, props.limit != null ? props.limit + (props.moreTo ? 1 : 0) : showAll.value ? ALL : RECENT],
  ([, project, limit]) => getMilestones({ state: 'done', limit, project }),
  ['project', 'task'],
)

const inProgress = computed(() => sortInProgress(open.data.value?.milestones ?? []))
const allDone = computed(() => done.data.value?.milestones ?? [])
const capped = computed(() => props.limit != null && !!props.moreTo)
const doneRows = computed(() => (capped.value ? allDone.value.slice(0, props.limit) : allDone.value))
const moreInHistory = computed(() => capped.value && allDone.value.length > (props.limit ?? 0))
const history = computed(() => !!done.data.value?.history)
const more = computed(() => props.limit == null && !showAll.value && doneRows.value.length >= RECENT)
const doneTitle = computed(() => props.title ?? 'Recently done')
</script>

<template>
  <section v-if="!doneOnly" class="section">
    <h2 class="text-[15px]">In progress</h2>
    <UAlert v-if="open.error.value" :color="alertColor('danger')" variant="subtle" class="mt-3" :description="open.error.value" />
    <p v-if="open.loading.value && !open.data.value" class="muted">Loading…</p>
    <UEmpty v-else-if="open.data.value && !inProgress.length" icon="i-lucide-flag" title="No milestone is in work." size="sm" />
    <MilestoneList v-else-if="inProgress.length" :rows="inProgress" :show-project="!perProject" label="In progress" />
  </section>
  <section class="section">
    <h2 class="text-[15px]">{{ doneTitle }}</h2>
    <UAlert v-if="done.error.value" :color="alertColor('danger')" variant="subtle" class="mt-3" :description="done.error.value" />
    <p v-if="done.loading.value && !done.data.value" class="muted">Loading…</p>
    <p v-else-if="done.data.value && !history" class="muted">Done milestones need the research database.</p>
    <UEmpty v-else-if="done.data.value && !doneRows.length" icon="i-lucide-flag" title="No milestone is done yet." size="sm" />
    <template v-else-if="doneRows.length">
      <MilestoneList :rows="doneRows" :show-project="!perProject" :label="doneTitle" done />
      <div v-if="moreInHistory && moreTo" class="mt-2.5 text-center">
        <UButton color="neutral" variant="outline" label="All in History" :to="moreTo" />
      </div>
      <div v-else-if="more" class="mt-2.5 text-center">
        <UButton color="neutral" variant="outline" label="Show all" @click="showAll = true" />
      </div>
    </template>
  </section>
</template>

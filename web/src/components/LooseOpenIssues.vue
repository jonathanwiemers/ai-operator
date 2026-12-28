<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UCheckbox from '@nuxt/ui/components/Checkbox.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { alertColor } from '../badgeTone'
import type { ChatCommand } from '../chatState'
import { getLooseOpenIssues } from '../client'
import { connectGitLab } from '../connectGitLab'
import type { LooseItem } from '../generated/views'
import { PAGE_SIZE, windowed } from '../listWindow'
import { useResource } from '../live'
import { addRows, tickNumber } from '../looseAdd'
import { markQueued, selectionOrder, takeCommand, unfinishedIIDs } from '../looseIssues'
import DataList, { type DataListColumn } from '../ui/DataList.vue'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import RelTime from './RelTime.vue'

// LooseOpenIssues is the Add issues view of the Loose issues tab: the open
// issues without a milestone, which an owner hands to autopilot in the order
// they are ticked; one in the queue shows only for a search. They are read
// from GitLab with the user's account, apart from the queue, so a failure
// shows here only. Titles and labels are text.
// send posts a command and says whether it was sent; sending is the key of
// the one on its way.
const props = defineProps<{
  namespace: string
  name: string
  items: LooseItem[]
  take: boolean
  sending: string
  send: (cmd: ChatCommand | null, key: string) => Promise<boolean>
}>()

// Each load reads up to 5 pages from GitLab, so task events do not reload it
// (D1232-P1): only a change of the queue's issues, a command's answer
// (LooseIssues.vue) and a reconnect of the event stream do.
const failure = ref<unknown>(null)
const { data, error, loading, reload } = useResource(
  () => [props.namespace, props.name],
  ([namespace, name]) =>
    getLooseOpenIssues(namespace, name).catch((e: unknown) => {
      failure.value = e
      throw e
    }),
  [],
)
watch(() => unfinishedIIDs(props.items).join(), () => void reload())
defineExpose({ reload })
// The way back is this view, also when a reload fails while another one is open.
const route = useRoute()
const router = useRouter()
const connect = computed(() => connectGitLab(failure.value, router.resolve({ query: { ...route.query, view: 'add' } }).fullPath))

const issues = computed(() => markQueued(data.value?.issues ?? [], props.items))
const search = ref('')
const matches = computed(() => addRows(issues.value, search.value))
const shown = ref(PAGE_SIZE)
watch(search, () => (shown.value = PAGE_SIZE))
const page = computed(() => windowed(matches.value, shown.value))

// order: the ticked IIDs in the order they were ticked (the take's order). It
// keeps issues the search hides, and drops those the queue has by now.
const order = ref<number[]>([])
function tick(iids: number[], on: boolean) {
  const selected = Object.fromEntries([...order.value.map((iid) => [iid, true]), ...iids.map((iid) => [iid, on])])
  order.value = selectionOrder(order.value, selected, issues.value)
}
watch(issues, () => tick([], true))
const tickable = computed(() => page.value.items.filter((i) => !i.inQueue).map((i) => i.iid))
const all = computed(() => {
  const n = tickable.value.filter((iid) => order.value.includes(iid)).length
  return n > 0 && n < tickable.value.length ? 'indeterminate' : n > 0
})

function tickName(iid: number) {
  const n = tickNumber(order.value, iid)
  return n ? `Select #${iid}, number ${n}` : `Select #${iid}`
}

async function hand() {
  if (await props.send(takeCommand(order.value), 'take')) order.value = []
}

const columns = computed((): DataListColumn[] => [
  ...(props.take ? [{ key: 'select', label: 'Select' }] : []),
  { key: 'iid', label: 'Issue' },
  { key: 'title', label: 'Title' },
  { key: 'labels', label: 'Labels' },
  { key: 'author', label: 'Author' },
  { key: 'updatedAt', label: 'Updated' },
])

// tap: a link in a row, at least 44 px high on phones.
const tap = 'min-h-11 min-w-11 tablet:min-h-0 tablet:min-w-0'
</script>

<template>
  <section class="grid min-w-0 gap-2" aria-labelledby="loose-open" data-loose-view="add" data-loose-open>
    <h2 id="loose-open" class="sr-only">Issues without a milestone</h2>
    <UAlert v-if="error" role="alert" :color="alertColor('warning')" variant="subtle" icon="i-lucide-triangle-alert" :title="error" :actions="connect" data-loose-open-error />
    <div v-if="loading && !data" class="empty">Loading…</div>
    <template v-if="data">
      <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
        <template v-if="take">
          <UCheckbox :model-value="all" :disabled="!tickable.length" label="Select all" :ui="{ root: 'items-center', label: 'flex min-h-11 items-center tablet:min-h-0' }" data-loose-select-all @update:model-value="(v: boolean | 'indeterminate') => tick(tickable, !!v)" />
          <UButton
            :label="`Hand to autopilot (${order.length})`"
            :disabled="!order.length || !!sending"
            :loading="sending === 'take'"
            data-loose-take
            @click="hand"
          />
          <p class="m-0 text-(--text-2)" data-loose-order>They start in the order you tick them.</p>
        </template>
        <UInput v-model="search" class="w-full tablet:ml-auto tablet:max-w-64" icon="i-lucide-search" placeholder="Search issues" aria-label="Search issues" data-loose-search />
      </div>
      <DataList v-if="page.items.length" :columns="columns" :rows="page.items" :row-key="(r) => String(r.iid)" data-loose-issues>
        <template #cell-select="{ row }">
          <span v-if="row.inQueue" class="faint">—</span>
          <label v-else class="flex min-h-11 w-fit min-w-11 cursor-pointer items-center gap-2 tablet:min-h-0">
            <UCheckbox
              :model-value="order.includes(row.iid)"
              :aria-label="tickName(row.iid)"
              :data-loose-select="row.iid"
              @update:model-value="(v: boolean | 'indeterminate') => tick([row.iid], !!v)"
            />
            <span v-if="order.includes(row.iid)" aria-hidden="true" class="text-(--text-2) tabular-nums" :data-loose-tick="row.iid">{{ tickNumber(order, row.iid) }}</span>
          </label>
        </template>
        <template #cell-iid="{ row }">
          <ExtLink :href="row.webURL" class="font-mono text-xs" :class="tap">#{{ row.iid }}</ExtLink>
        </template>
        <template #cell-title="{ row }">
          <span class="wrap-anywhere">{{ row.title }}</span>
          <Badge v-if="row.inQueue" tone="info" class="ms-2" :data-loose-in-queue="row.iid">in queue</Badge>
        </template>
        <template #cell-labels="{ row }">
          <span class="flex flex-wrap gap-1">
            <Badge v-for="l in row.labels" :key="l">{{ l }}</Badge>
          </span>
        </template>
        <template #cell-updatedAt="{ row }"><RelTime :time="row.updatedAt" /></template>
      </DataList>
      <p v-else class="empty m-0" data-loose-open-empty>{{ search.trim() ? 'No issue matches the search.' : 'No open issue without a milestone.' }}</p>
      <div v-if="page.hidden" class="flex justify-center">
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" data-list-older @click="shown += PAGE_SIZE">Show older</UButton>
      </div>
    </template>
  </section>
</template>

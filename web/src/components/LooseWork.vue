<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import { computed, ref } from 'vue'
import type { ChatCommand } from '../chatState'
import { ciLabel, ciTone } from '../format'
import type { LooseItem } from '../generated/views'
import { PAGE_SIZE, windowed } from '../listWindow'
import { useNow } from '../live'
import { doingText, finishedRows, looseAnchor } from '../looseIssues'
import DataList, { type DataListColumn } from '../ui/DataList.vue'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import LooseItemMenu from './LooseItemMenu.vue'
import RelTime from './RelTime.vue'

// LooseWork is the queue on the Loose issues tab: "Working now" with each
// issue's step or wait, "Up next" in queue order, and "Finished", closed at
// first, newest first. The server names each item's section; those with a
// problem or a question are in LooseNeeds. take: the user may act on the queue,
// so unfinished issues have their ⋯ menu; sending is the key of the command on
// its way. Titles and reasons are untrusted and shown as text.
const props = defineProps<{ namespace: string; name: string; items: LooseItem[]; take: boolean; sending: string }>()
const emit = defineEmits<{ command: [cmd: ChatCommand, key: string] }>()

const now = useNow()
const working = computed(() => props.items.filter((it) => it.section === 'working'))
const next = computed(() => props.items.filter((it) => it.section === 'next'))
const finished = computed(() => finishedRows(props.items))

const open = ref(false)
const shown = ref(PAGE_SIZE)
const page = computed(() => windowed(finished.value, shown.value))

const rowKey = (it: LooseItem) => String(it.iid)
// anchor is the element id a link to the issue leads to, in the row's Issue cell.
const anchor = (it: LooseItem) => looseAnchor({ issue: it.iid })

// reveal renders the finished row a link leads to; the other rows always show.
function reveal(id: string) {
  const i = finished.value.findIndex((it) => anchor(it) === id)
  if (i < 0) return
  open.value = true
  shown.value = Math.max(shown.value, i + 1)
}
defineExpose({ reveal })

const issue: DataListColumn[] = [
  { key: 'iid', label: 'Issue' },
  { key: 'title', label: 'Title' },
]
const actions = computed((): DataListColumn[] => (props.take ? [{ key: 'actions', label: 'Actions' }] : []))
const workingColumns = computed((): DataListColumn[] => [
  ...issue,
  { key: 'doing', label: 'Now' },
  { key: 'since', label: 'Since' },
  { key: 'mr', label: 'MR' },
  { key: 'pipeline', label: 'Pipeline' },
  ...actions.value,
])
const nextColumns = computed((): DataListColumn[] => [
  { key: 'place', label: 'Place' },
  ...issue,
  { key: 'takenBy', label: 'Taken by' },
  { key: 'takenAt', label: 'Taken' },
  ...actions.value,
])
const finishedColumns: DataListColumn[] = [...issue, { key: 'mr', label: 'MR' }, { key: 'result', label: 'Result' }]

// Links in a card are at least 24 px high and wide (target-size).
const link = 'font-mono text-xs max-desktop:min-h-6 max-desktop:min-w-6'
</script>

<template>
  <div class="grid min-w-0 gap-6" data-loose-work>
    <section class="grid min-w-0 gap-2" aria-labelledby="loose-working" data-loose-section="working">
      <h2 id="loose-working" class="m-0 text-sm font-semibold">Working now</h2>
      <DataList v-if="working.length" wide :columns="workingColumns" :rows="working" :row-key="rowKey">
        <template #cell-iid="{ row }"><span :id="anchor(row)" class="scroll-my-20"><ExtLink :href="row.webURL" :class="link">#{{ row.iid }}</ExtLink></span></template>
        <template #cell-title="{ row }"><span class="wrap-anywhere">{{ row.title }}</span></template>
        <template #cell-doing="{ row }">
          <span class="flex flex-wrap items-baseline gap-x-2">
            <span class="wrap-anywhere" data-loose-doing>{{ doingText(row.doing, now) }}</span>
            <RouterLink
              v-if="row.doing?.liveTask"
              :to="{ name: 'task', params: { namespace, name, task: row.doing.liveTask }, query: { tab: 'live' } }"
              class="inline-flex items-center max-desktop:min-h-6"
              :aria-label="`Live run of #${row.iid}`"
            >Live run</RouterLink>
          </span>
        </template>
        <template #cell-since="{ row }"><RelTime :time="row.doing?.since" /></template>
        <template #cell-mr="{ row }">
          <ExtLink v-if="row.mergeRequestURL" :href="row.mergeRequestURL" :class="link">!{{ row.mergeRequestIID }}</ExtLink>
          <span v-else class="faint">—</span>
        </template>
        <template #cell-pipeline="{ row }">
          <ExtLink v-if="row.doing?.ci" :href="row.doing.pipelineURL" class="max-desktop:min-h-6" data-loose-pipeline>
            <span class="sr-only">{{ `Pipeline of #${row.iid}: ` }}</span>
            <Badge :tone="ciTone(row.doing.ci)">{{ ciLabel[row.doing.ci] }}</Badge>
          </ExtLink>
          <span v-else class="faint">—</span>
        </template>
        <template #cell-actions="{ row }"><LooseItemMenu :item="row" :sending="sending" @command="(cmd, key) => emit('command', cmd, key)" /></template>
      </DataList>
      <p v-else class="m-0 text-(--text-2)">No issue is being worked on.</p>
    </section>

    <section class="grid min-w-0 gap-2" aria-labelledby="loose-next" data-loose-section="next">
      <h2 id="loose-next" class="m-0 text-sm font-semibold">Up next</h2>
      <DataList v-if="next.length" :columns="nextColumns" :rows="next" :row-key="rowKey">
        <template #cell-place="{ row }"><span class="tabular-nums" data-loose-place>{{ next.indexOf(row) + 1 }}</span></template>
        <template #cell-iid="{ row }"><span :id="anchor(row)" class="scroll-my-20"><ExtLink :href="row.webURL" :class="link">#{{ row.iid }}</ExtLink></span></template>
        <template #cell-title="{ row }"><span class="wrap-anywhere">{{ row.title }}</span></template>
        <template #cell-takenBy="{ row }"><span class="wrap-anywhere">{{ row.takenBy || '—' }}</span></template>
        <template #cell-takenAt="{ row }"><RelTime :time="row.takenAt" /></template>
        <template #cell-actions="{ row }"><LooseItemMenu :item="row" :sending="sending" @command="(cmd, key) => emit('command', cmd, key)" /></template>
      </DataList>
      <p v-else class="m-0 text-(--text-2)">No issue waits to start.</p>
    </section>

    <section v-if="finished.length" class="grid min-w-0 gap-2" aria-labelledby="loose-finished" data-loose-section="finished">
      <h2 class="m-0">
        <UButton
          id="loose-finished"
          color="neutral"
          variant="ghost"
          size="sm"
          class="-ml-2 min-h-11 w-fit font-semibold tablet:min-h-0"
          :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
          :label="`Finished (${finished.length})`"
          :aria-expanded="open"
          @click="open = !open"
        />
      </h2>
      <UCollapsible :open="open" class="min-w-0">
        <template #content>
          <DataList :columns="finishedColumns" :rows="page.items" :row-key="rowKey">
            <template #cell-iid="{ row }"><span :id="anchor(row)" class="scroll-my-20"><ExtLink :href="row.webURL" :class="link">#{{ row.iid }}</ExtLink></span></template>
            <template #cell-title="{ row }"><span class="wrap-anywhere">{{ row.title }}</span></template>
            <template #cell-mr="{ row }">
              <ExtLink v-if="row.mergeRequestURL" :href="row.mergeRequestURL" :class="link">!{{ row.mergeRequestIID }}</ExtLink>
              <span v-else class="faint">—</span>
            </template>
            <template #cell-result="{ row }">
              <span class="wrap-anywhere" data-loose-result>
                {{ row.state === 'Merged' ? 'Merged' : 'Left' }}
                <RelTime v-if="row.mergedAt || row.leftAt" short :time="row.mergedAt || row.leftAt" /><template v-if="row.leftReason">: {{ row.leftReason }}</template>
              </span>
            </template>
          </DataList>
          <div v-if="page.hidden" class="flex justify-center">
            <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" data-list-older @click="shown += PAGE_SIZE">Show older</UButton>
          </div>
        </template>
      </UCollapsible>
    </section>
  </div>
</template>

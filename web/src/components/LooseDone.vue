<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, ref } from 'vue'
import type { LooseItem } from '../generated/views'
import { PAGE_SIZE, windowed } from '../listWindow'
import { finishedRows, looseAnchor } from '../looseIssues'
import DataList, { type DataListColumn } from '../ui/DataList.vue'
import ExtLink from './ExtLink.vue'
import RelTime from './RelTime.vue'

// LooseDone is the Done view of the Loose issues tab: the finished issues,
// newest first. Titles and reasons are untrusted and shown as text.
const props = defineProps<{ items: LooseItem[] }>()

const finished = computed(() => finishedRows(props.items))
const shown = ref(PAGE_SIZE)
const page = computed(() => windowed(finished.value, shown.value))
const anchor = (it: LooseItem) => looseAnchor({ issue: it.iid })

// reveal renders the row a link leads to (useLooseLink).
function reveal(id: string) {
  shown.value = Math.max(shown.value, finished.value.findIndex((it) => anchor(it) === id) + 1)
}
defineExpose({ reveal })

const columns: DataListColumn[] = [
  { key: 'iid', label: 'Issue' },
  { key: 'title', label: 'Title' },
  { key: 'mr', label: 'MR' },
  { key: 'result', label: 'Result' },
]

// Links in a card are at least 24 px high and wide (target-size).
const link = 'font-mono text-xs max-desktop:min-h-6 max-desktop:min-w-6'
</script>

<template>
  <section class="grid min-w-0 gap-2" aria-label="Finished issues" data-loose-view="done" data-loose-section="finished">
    <DataList v-if="finished.length" :columns="columns" :rows="page.items" :row-key="(it) => String(it.iid)">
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
    <UEmpty v-else variant="naked" size="sm" title="No issue is finished yet." data-loose-done-empty />
    <div v-if="page.hidden" class="flex justify-center">
      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" data-list-older @click="shown += PAGE_SIZE">Show older</UButton>
    </div>
  </section>
</template>

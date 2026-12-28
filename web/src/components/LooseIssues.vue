<script setup lang="ts">
import type { TableColumn } from '@nuxt/ui'
import UButton from '@nuxt/ui/components/Button.vue'
import UDropdownMenu, { type DropdownMenuItem } from '@nuxt/ui/components/DropdownMenu.vue'
import UTable from '@nuxt/ui/components/Table.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, useTemplateRef, watch } from 'vue'
import type { ChatCommand } from '../chatState'
import { getLooseIssues } from '../client'
import type { LooseItem } from '../generated/views'
import { useResource } from '../live'
import { answerToast, itemActions, itemReason, itemState, ownersNote } from '../looseIssues'
import { useCommandSend } from '../useCommandSend'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import LooseNeeds from './LooseNeeds.vue'
import LooseOpenIssues from './LooseOpenIssues.vue'
import RelTime from './RelTime.vue'

// LooseIssues: a project's Loose issues tab (R8 of "Loose issues"): the
// queue with a ⋯ menu per unfinished row, and below it the open issues
// without a milestone, which load by themselves (LooseOpenIssues.vue).
// Commands go to the Queue task's chat; their answer shows as a toast, then
// both reload. A failed reload keeps the last data. Titles and reasons are
// text.
const props = defineProps<{ namespace: string; name: string }>()

const { data, error, loading, reload } = useResource(
  () => [props.namespace, props.name],
  ([namespace, name]) => getLooseIssues(namespace, name),
  ['task'],
)

const items = computed(() => data.value?.items ?? [])
const take = computed(() => !!data.value?.take && !!data.value.queueTask)

const cmds = useCommandSend(() => ({ namespace: props.namespace, name: props.name }))
const toast = useToast()

// send says whether the command was sent.
async function send(cmd: ChatCommand | null, key: string): Promise<boolean> {
  const ok = !!cmd && (await cmds.send(data.value?.queueTask, cmd, key))
  if (!ok && cmds.error.value) toast.add({ title: 'The command was not sent', description: cmds.error.value, color: 'error' })
  return ok
}
const open = useTemplateRef('open')
watch(cmds.answer, (a) => {
  const t = answerToast(a)
  if (!t) return
  toast.add(t)
  void reload()
  void open.value?.reload()
})

function menu(it: LooseItem): DropdownMenuItem[] {
  return itemActions(it).map((a) => ({ label: a.label, disabled: !!cmds.sending.value, onSelect: () => void send(a.cmd, `${a.id}:${it.iid}`) }))
}

const itemColumns = computed((): TableColumn<LooseItem>[] => [
  { accessorKey: 'iid', header: 'Issue' },
  { accessorKey: 'title', header: 'Title' },
  { id: 'state', header: 'State' },
  { id: 'reason', header: 'Reason' },
  { id: 'mr', header: 'MR' },
  { accessorKey: 'mergedAt', header: 'Merged' },
  ...(take.value ? [{ id: 'actions', header: 'Actions' }] : []),
])
</script>

<template>
  <div class="grid min-w-0 gap-6 text-meta">
    <div v-if="error" class="text-(--text-3)" role="alert">{{ error }}</div>
    <div v-if="loading && !data" class="empty">Loading…</div>
    <template v-if="data">
      <p v-if="!take" class="m-0 text-(--text-2)" data-loose-owners>{{ ownersNote(data.ownerSubjects) }}</p>
      <LooseNeeds :namespace="namespace" :name="name" :view="data" :take="take" :sending="cmds.sending.value" @sent="reload" @command="send" />

      <section class="grid min-w-0 gap-2" aria-labelledby="loose-queue">
        <h2 id="loose-queue" class="m-0 text-sm font-semibold">Queue</h2>
        <p class="m-0 text-(--text-2) [overflow-wrap:anywhere]" data-loose-queue-state>
          <template v-if="!data.queue">The queue starts once the operator has created its task.</template>
          <template v-else>
            <template v-if="data.queue.frozenAt">
              Frozen since <RelTime :time="data.queue.frozenAt" />: the default branch is red, nothing starts or merges.
            </template>
            <template v-else-if="data.queue.phase === 'Paused'">Paused{{ data.queue.pausedReason ? `: ${data.queue.pausedReason}` : '.' }}</template>
            <template v-else>Running.</template>
            Up to {{ data.queue.maxParallel }} at a time.
          </template>
        </p>
        <UTable :data="items" :columns="itemColumns" :get-row-id="(r: LooseItem) => String(r.iid)" empty="No issues in the queue yet." data-loose-queue>
          <template #iid-cell="{ row }">
            <ExtLink :href="row.original.webURL" class="font-mono text-xs">#{{ row.original.iid }}</ExtLink>
          </template>
          <template #title-cell="{ row }">
            <span class="[overflow-wrap:anywhere] whitespace-normal">{{ row.original.title }}</span>
          </template>
          <template #state-cell="{ row }">
            <Badge :tone="itemState(row.original, items).tone" :data-loose-state="row.original.iid">{{ itemState(row.original, items).label }}</Badge>
          </template>
          <template #reason-cell="{ row }">
            <span class="[overflow-wrap:anywhere] whitespace-normal text-(--text-2)">{{ itemReason(row.original) }}</span>
            <Badge v-if="row.original.ciGreenSinceHold && itemReason(row.original)" tone="success" class="ms-2" :data-ci-green-since-hold="row.original.iid">
              CI green since the hold
            </Badge>
          </template>
          <template #mr-cell="{ row }">
            <ExtLink v-if="row.original.mergeRequestURL" :href="row.original.mergeRequestURL" class="font-mono text-xs">!{{ row.original.mergeRequestIID }}</ExtLink>
          </template>
          <template #mergedAt-cell="{ row }">
            <RelTime v-if="row.original.mergedAt" short :time="row.original.mergedAt" />
          </template>
          <template #actions-header><span class="sr-only">Actions</span></template>
          <template #actions-cell="{ row }">
            <UDropdownMenu v-if="itemActions(row.original).length" :items="menu(row.original)" :content="{ align: 'end' }" :ui="{ content: 'z-40', item: 'min-h-11 tablet:min-h-0' }">
              <UButton
                color="neutral"
                variant="outline"
                size="xs"
                icon="i-lucide-ellipsis"
                :loading="cmds.sending.value.endsWith(`:${row.original.iid}`)"
                :aria-label="`Actions for #${row.original.iid}`"
                :data-loose-menu="row.original.iid"
              />
            </UDropdownMenu>
          </template>
        </UTable>
      </section>

      <LooseOpenIssues ref="open" :namespace="namespace" :name="name" :items="items" :take="take" :sending="cmds.sending.value" :send="send" />
    </template>
  </div>
</template>

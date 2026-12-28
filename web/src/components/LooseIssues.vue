<script setup lang="ts">
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, useTemplateRef, watch } from 'vue'
import type { ChatCommand } from '../chatState'
import { getLooseIssues } from '../client'
import { useResource } from '../live'
import { answerToast, ownersNote } from '../looseIssues'
import { useCommandSend } from '../useCommandSend'
import { useLooseLink } from '../useLooseLink'
import LooseNeeds from './LooseNeeds.vue'
import LooseOpenIssues from './LooseOpenIssues.vue'
import LooseWork from './LooseWork.vue'
import RelTime from './RelTime.vue'

// LooseIssues: a project's Loose issues tab (R8 of "Loose issues"): the queue's
// state, the problems and questions with the pilot's conversation (LooseNeeds),
// the queue by section (LooseWork), and below it the open issues without a
// milestone, which load by themselves (LooseOpenIssues).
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

// A link's hash names a card or a row of the tab.
const root = useTemplateRef('root')
const needs = useTemplateRef('needs')
const work = useTemplateRef('work')
useLooseLink(root, () => data.value, () => !!needs.value?.settled, (id) => {
  needs.value?.reveal(id)
  work.value?.reveal(id)
})
</script>

<template>
  <div ref="root" class="grid min-w-0 gap-6 text-meta">
    <div v-if="error" class="text-(--text-3)" role="alert">{{ error }}</div>
    <div v-if="loading && !data" class="empty">Loading…</div>
    <template v-if="data">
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
      <p v-if="!take" class="m-0 text-(--text-2)" data-loose-owners>{{ ownersNote(data.ownerSubjects) }}</p>
      <LooseNeeds ref="needs" :namespace="namespace" :name="name" :view="data" :take="take" :sending="cmds.sending.value" @sent="reload" @command="send" />

      <LooseWork ref="work" :namespace="namespace" :name="name" :items="items" :take="take" :sending="cmds.sending.value" @command="send" />

      <LooseOpenIssues ref="open" :namespace="namespace" :name="name" :items="items" :take="take" :sending="cmds.sending.value" :send="send" />
    </template>
  </div>
</template>

<script setup lang="ts">
import UDashboardToolbar from '@nuxt/ui/components/DashboardToolbar.vue'
import UTabs from '@nuxt/ui/components/Tabs.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, onBeforeUnmount, reactive, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { ChatCommand } from '../chatState'
import { getLooseIssues } from '../client'
import { useNow, useResource } from '../live'
import { tookAny } from '../looseAdd'
import { answerToast, headLine, ownersNote, unfinishedIIDs } from '../looseIssues'
import { hashView, looseView, looseViews, type LooseView } from '../looseViews'
import { pillTabsUi, toolbarUi } from '../pageHeader'
import { useCommandSend } from '../useCommandSend'
import { useLooseLink } from '../useLooseLink'
import LooseDone from './LooseDone.vue'
import LooseOpenIssues from './LooseOpenIssues.vue'
import LoosePilotChat from './LoosePilotChat.vue'
import LooseQueue from './LooseQueue.vue'

// LooseIssues is the frame of a project's Loose issues tab: the switch of its
// views (looseViews), the queue's status line, and the open view: the queue
// (LooseQueue), the issues without a milestone (LooseOpenIssues), the finished
// ones (LooseDone) or the queue's pilot (LoosePilotChat). It loads the queue, for
// what a run does at most every 30 seconds.
// Commands go to the Queue task's chat; their answer shows as a toast, then
// the queue and the open issues reload. A failed reload keeps the last data.
const props = defineProps<{ namespace: string; name: string }>()

const { data, error, loading, reload } = useResource(
  () => [props.namespace, props.name],
  ([namespace, name]) => getLooseIssues(namespace, name),
  ['task'],
  'lists',
)

const now = useNow()
const items = computed(() => data.value?.items ?? [])
const take = computed(() => !!data.value?.take && !!data.value.queueTask)
const pilot = computed(() => data.value?.pilotTask ?? '')

const route = useRoute()
const router = useRouter()
// linked is the view of a link that names none, null until it is decided: once
// per navigation, with the data, so a live update never changes the view.
const linked = ref<LooseView | null>(null)
onBeforeUnmount(router.afterEach(() => void (linked.value = null)))
watch([linked, data], () => {
  if (linked.value || !data.value) return
  linked.value = route.query.view ? 'queue' : hashView(route.hash, items.value)
  if (linked.value === 'done') void router.replace({ query: { ...route.query, view: 'done' }, hash: route.hash })
})
const view = computed(() => looseView(route.query.view || linked.value, !!pilot.value))
const views = computed(() => looseViews(unfinishedIIDs(items.value).length, !!pilot.value))
function setView(v: string | number) {
  const { view: _, ...rest } = route.query
  void router.replace({ query: v === 'queue' ? rest : { ...rest, view: String(v) } })
}
// A view is mounted when it is first opened and hidden from then on, so it
// loads only what is looked at and keeps its state.
const visited = reactive(new Set<LooseView>())
watch(() => data.value && view.value, (v) => void (v && visited.add(v)))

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
  // A hand-over stays on Add issues; its toast leads to what it took. The
  // reader may have left the page by the time they use it.
  const path = route.path
  const showQueue = () => void router[route.path === path ? 'replace' : 'push']({ path, query: { tab: 'loose' } })
  const took = cmds.sent.value?.kind === 'take' && tookAny(a)
  toast.add(took ? { ...t, duration: 15_000, actions: [{ label: 'Show queue', color: 'neutral', variant: 'outline', onClick: showQueue }] } : t)
  void reload()
  void open.value?.reload()
})

// A link's hash names a card or a row of the open view.
const root = useTemplateRef('root')
const queue = useTemplateRef('queue')
const done = useTemplateRef('done')
useLooseLink(root, () => data.value, (id) => {
  queue.value?.reveal(id)
  done.value?.reveal(id)
})
</script>

<template>
  <div ref="root" class="grid min-w-0 gap-6 text-meta">
    <div v-if="error" class="text-(--text-3)" role="alert">{{ error }}</div>
    <div v-if="loading && !data" class="empty">Loading…</div>
    <template v-if="data">
      <UDashboardToolbar class="mb-0" :ui="toolbarUi" data-tab-toolbar>
        <template #left>
          <UTabs
            :model-value="view"
            :items="views"
            variant="pill"
            size="sm"
            :content="false"
            :ui="pillTabsUi"
            aria-label="View"
            data-loose-view-switch
            @update:model-value="setView"
          />
        </template>
        <template #right>
          <p class="m-0 text-(--text-2) tabular-nums wrap-anywhere" data-loose-head>{{ headLine(data.queue, now) }}</p>
        </template>
      </UDashboardToolbar>
      <p v-if="!take && (view === 'queue' || view === 'add')" class="m-0 text-(--text-2)" data-loose-owners>{{ ownersNote(data.ownerSubjects) }}</p>
      <LooseQueue v-if="visited.has('queue')" v-show="view === 'queue'" ref="queue" :namespace="namespace" :name="name" :view="data" :take="take" :sending="cmds.sending.value" @sent="reload" @command="send" />
      <LooseOpenIssues v-if="visited.has('add')" v-show="view === 'add'" ref="open" :namespace="namespace" :name="name" :items="items" :take="take" :sending="cmds.sending.value" :send="send" />
      <LooseDone v-if="visited.has('done')" v-show="view === 'done'" ref="done" :items="items" />
      <LoosePilotChat v-if="pilot && visited.has('pilot')" v-show="view === 'pilot'" :namespace="namespace" :name="name" :pilot="pilot" :round="data.round" :take="take" :prompts="data.prompts" @sent="reload" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { errorMessage } from '../format'
import UButton from '@nuxt/ui/components/Button.vue'
import UDashboardToolbar from '@nuxt/ui/components/DashboardToolbar.vue'
import UTabs from '@nuxt/ui/components/Tabs.vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ApiError, followTaskLogs, getTaskLogs, LoginRequiredError } from '../client'
import { growAbove } from '../keepInView'
import { appendLog, lineWindow, windowStep } from '../logTail'
import { pillTabsUi, toolbarUi } from '../pageHeader'

// TaskLogs is the task page's Logs tab (run watchdog R8): the last 500
// lines of the task pod's runner or agent container log (the last 200 show,
// Show earlier lines adds 200; the page scrolls, nothing in it does), with Reload, Follow and Download. Only the task's owners see the tab.
const props = defineProps<{ namespace: string; name: string; task: string }>()
const containers = ['runner', 'agent'] as const
const container = ref<(typeof containers)[number]>('runner')
const text = ref('')
const note = ref('')
const pre = ref<HTMLPreElement>()
// shown is how many of the last lines show; Show earlier lines raises it.
const shown = ref(windowStep)
// The final newline ends the last line; it does not start another one.
const lines = computed(() => (text.value.endsWith('\n') ? text.value.slice(0, -1) : text.value).split('\n'))
const win = computed(() => lineWindow(lines.value.length, shown.value))
const visible = computed(() => (win.value.earlier ? lines.value.slice(win.value.from).join('\n') + (text.value.endsWith('\n') ? '\n' : '') : text.value))

// showEarlier adds a step of lines above and keeps the lines in view where
// they are: the page scrolls by the height the new lines took.
const showEarlier = () => growAbove(pre.value, () => (shown.value += windowStep))
const follow = ref(false)
let seq = 0
// reading aborts the followed request; set while one runs.
let reading: AbortController | undefined
// The container switch is a pill switch whose list scrolls at every width.
const containerTabsUi = { ...pillTabsUi, list: `${pillTabsUi.list} w-auto max-w-full overflow-x-auto` }

function errorText(e: unknown): string {
  return e instanceof ApiError && e.status === 403 ? 'Only the task’s owners may read its logs.' : errorMessage(e)
}

function stop() {
  reading?.abort()
  reading = undefined
}

async function load() {
  const mine = ++seq
  note.value = 'Loading…'
  try {
    const t = await getTaskLogs(props.namespace, props.name, props.task, container.value)
    if (mine !== seq) return
    ;[text.value, note.value] = [t, t ? '' : 'The log is empty.']
  } catch (e) {
    if (mine !== seq || e instanceof LoginRequiredError) return
    text.value = ''
    note.value = errorText(e)
  }
}

// startFollow reads the last 500 lines and what comes after, keeps the last
// 2000; new lines are appended and the page does not move. When the stream
// ends (the container stopped or the session is due for renewal; the
// client cannot tell which) or fails, follow turns off with a note. The
// shown snapshot stays until the first chunk replaces it.
async function startFollow() {
  ++seq
  stop()
  const ctrl = (reading = new AbortController())
  note.value = 'Following…'
  try {
    const reader = (await followTaskLogs(props.namespace, props.name, props.task, container.value, ctrl.signal)).getReader()
    const dec = new TextDecoder()
    for (let fresh = true; ; fresh = false) {
      const r = await reader.read()
      // A chunk read before an abort belongs to a superseded stream.
      if (reading !== ctrl) return
      if (r.done) break
      // Appended lines raise shown, so the first shown line stays and the
      // reader is not moved.
      const from = fresh ? 0 : win.value.from
      ;[text.value, note.value] = [appendLog(fresh ? '' : text.value, dec.decode(r.value, { stream: true })), '']
      if (!fresh) shown.value = Math.max(shown.value, lines.value.length - from)
    }
    note.value = 'Follow ended: the container stopped or the session was renewed. Press Follow to go on.'
  } catch (e) {
    if (ctrl.signal.aborted || e instanceof LoginRequiredError) return
    note.value = errorText(e)
  }
  if (reading === ctrl) [reading, follow.value] = [undefined, false]
}

// A switch clears the other container's log at once.
watch(container, () => ((text.value = ''), (shown.value = windowStep)))
watch(() => [props.namespace, props.name, props.task, container.value], () => (follow.value ? startFollow() : load()), { immediate: true })
// Turning follow off keeps the shown text, or loads the snapshot when no
// line came yet. A stream that ended turned it off itself (reading unset).
// Leaving the tab unmounts.
watch(follow, (on) => {
  if (on) return void startFollow()
  if (!reading) return
  stop()
  if (text.value) note.value = ''
  else void load()
})
onBeforeUnmount(stop)

// download saves the shown text through a Blob URL; no request is made.
// The anchor is in the document while clicked: Safari ignores a click on a
// detached one (as downloadCsv in costs.ts).
function download() {
  const a = Object.assign(document.createElement('a'), {
    href: URL.createObjectURL(new Blob([text.value], { type: 'text/plain;charset=utf-8' })),
    download: `${props.task}-${container.value}.log`,
  })
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(a.href), 0)
}
</script>

<template>
  <section class="section">
    <!-- The tab's toolbar (decision 3): the container pills left, the log
         actions right. -->
    <UDashboardToolbar class="text-meta" :ui="toolbarUi" data-tab-toolbar>
      <template #left>
        <UTabs
          v-model="container"
          :items="containers.map((c) => ({ label: c, value: c }))"
          variant="pill"
          size="sm"
          :content="false"
          class="min-w-0 max-w-full"
          :ui="containerTabsUi"
          aria-label="Container"
        />
      </template>
      <template #right>
        <UButton color="neutral" variant="outline" label="Reload" :disabled="follow" @click="load" />
        <UButton color="neutral" :variant="follow ? 'solid' : 'outline'" label="Follow" :aria-pressed="follow" @click="follow = !follow" />
        <UButton color="neutral" variant="outline" label="Download" :disabled="!text" @click="download" />
      </template>
    </UDashboardToolbar>
    <div v-if="note" class="card empty">{{ note }}</div>
    <UButton
      v-if="win.earlier"
      color="neutral"
      variant="outline"
      size="sm"
      class="self-start"
      data-show-earlier
      :label="`Show earlier lines (${win.earlier})`"
      @click="showEarlier"
    />
    <pre v-if="text" ref="pre" data-task-logs class="m-0 border-t border-(--border) px-3 py-2 font-mono text-xs break-words whitespace-pre-wrap">{{ visible }}</pre>
  </section>
</template>

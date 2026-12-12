<script setup lang="ts">
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, onUnmounted, ref, watch } from 'vue'
import { transcriptURL } from '../client'
import Badge from './Badge.vue'
import TranscriptLine from './TranscriptLine.vue'
import { plural, tokenCount } from '../format'
import { foldName, foldTranscript } from '../transcriptFold'
import { isRenewalEnd } from '../reconnect'
import { growAbove } from '../keepInView'
import { lineWindow, windowStep } from '../logTail'
import type { TranscriptEntry } from '../types'

// LiveTranscript follows the task's pod: the runner's steps and the agent's
// session as they happen. A new pod (the next run after a pause) opens a new
// stream. Pods are named like their task, so run marks a new run in the
// same-named pod.
const props = defineProps<{ namespace: string; name: string; task: string; pod?: string; run?: string }>()

// maxEntries keeps a long run from growing the page without bound.
const maxEntries = 3000

const entries = ref<TranscriptEntry[]>([])
const state = ref<'idle' | 'live' | 'ended' | 'error'>('idle')
const endReason = ref('')
// shown is how many of the last rows show; Show earlier lines raises it. The
// page scrolls, nothing in the transcript does: new entries are appended
// and the reader is not moved.
const shown = ref(windowStep)
const list = ref<HTMLElement | null>(null)
let source: EventSource | null = null

function close() {
  source?.close()
  source = null
}

function open() {
  close()
  entries.value = []
  shown.value = windowStep
  endReason.value = ''
  if (!props.pod) {
    state.value = 'idle'
    return
  }
  const es = new EventSource(transcriptURL(props.namespace, props.name, props.task))
  source = es
  state.value = 'live'
  es.addEventListener('entry', (ev) => {
    const e = JSON.parse((ev as MessageEvent).data) as TranscriptEntry
    // A new row raises shown, so the first shown row stays put.
    const from = win.value.from
    entries.value.push(e)
    shown.value = Math.max(shown.value, rows.value.length - from)
    if (entries.value.length > maxEntries) entries.value.splice(0, entries.value.length - maxEntries)
  })
  es.addEventListener('end', (ev) => {
    const d = JSON.parse((ev as MessageEvent).data) as { reason?: string }
    // The stream ends at the session's expiry; the reopened one renews it
    // and replays the log from its start.
    if (isRenewalEnd(d.reason)) return open()
    endReason.value = d.reason ?? ''
    state.value = 'ended'
    close()
  })
  es.addEventListener('error', () => {
    // The server ends the stream with an end event; anything else is an
    // error (no access, the UI restarting). No automatic reconnect.
    if (source === es) {
      state.value = 'error'
      close()
    }
  })
}

watch(() => `${props.pod ?? ''}#${props.run ?? ''}`, open, { immediate: true })
onUnmounted(close)


const time = (t?: string) => (t ? new Date(t).toLocaleTimeString() : '')
// rows fold each subagent's lines under the tool line that started it.
const rows = computed(() => foldTranscript(entries.value))
const win = computed(() => lineWindow(rows.value.length, shown.value))
const visibleRows = computed(() => rows.value.slice(win.value.from).map((row, k) => ({ row, at: win.value.from + k })))

// showEarlier adds a step of rows above and keeps the rows in view where
// they are: the page scrolls by the height the new rows took.
const showEarlier = () => growAbove(list.value, () => (shown.value += windowStep))
const runs = computed(() => new Set(entries.value.map((e) => e.run).filter(Boolean)).size)
const endText = computed(() => {
  switch (endReason.value) {
    case 'no pod':
      return 'No pod is running for this task. The run log of the last run is on the merge request.'
    case 'pod stopped':
      return 'The pod has stopped.'
    default:
      return 'The pod is not available (it is starting or has just stopped).'
  }
})
</script>

<template>
  <div class="live border-t border-(--border)">
    <div class="row bar">
      <Badge :tone="state === 'live' ? 'progress' : state === 'error' ? 'danger' : 'muted'">
        {{ state === 'live' ? 'Live' : state === 'error' ? 'Not available' : 'Stopped' }}
      </Badge>
      <span v-if="pod" class="mono faint">{{ pod }}</span>
      <span v-if="runs > 1" class="faint">{{ runs }} runs</span>
      <span class="spacer" />
      <UButton v-if="state !== 'live' && pod" color="neutral" variant="outline" size="xs" label="Reconnect" @click="open" />
    </div>
    <div ref="list" class="entries divide-y divide-(--border) text-meta">
      <div v-if="!entries.length" class="empty">
        {{ state === 'live' ? 'Waiting for the run…' : state === 'error' ? 'The transcript could not be loaded.' : endText }}
      </div>
      <div v-if="win.earlier" class="more">
        <UButton color="neutral" variant="outline" size="xs" data-show-earlier :label="`Show earlier lines (${win.earlier})`" @click="showEarlier" />
      </div>
      <template v-for="{ row: r, at } in visibleRows" :key="r.kind === 'fold' ? `fold-${r.tool.toolUseID}` : at">
        <TranscriptLine v-if="r.kind === 'entry'" :e="r.entry" />
        <details v-else class="fold">
          <summary class="entry">
            <span class="t faint mono text-xs">{{ time(r.tool.time) }}</span>
            <span class="who sub faint">subagent</span>
            <span>
              <strong>{{ foldName(r) }}</strong>
              <template v-if="r.model"> · <span class="mono">{{ r.model }}</span></template>
              · {{ tokenCount(r.tokens) }} tok
            </span>
            <span class="faint">{{ r.count }} {{ plural(r.count, 'entry', 'entries') }}</span>
            <span v-if="r.tool.subagent && r.tool.input" class="faint input">{{ r.tool.input }}</span>
          </summary>
          <div class="children">
            <TranscriptLine v-for="(c, j) in r.children" :key="j" :e="c" />
            <UEmpty v-if="!r.children.length" icon="i-lucide-history" title="No events yet." variant="naked" size="xs" />
          </div>
        </details>
      </template>
    </div>
    <div v-if="state === 'ended' && entries.length" class="foot faint text-meta">{{ endText }}</div>
  </div>
</template>

<style scoped>
.live {
  overflow: hidden;
}

.bar {
  gap: 10px;
  padding: 10px 14px;
  border-bottom: 1px solid var(--border);
}

.entries {
  padding: 8px 0;
}

.more {
  padding: 0 14px 6px;
}

.entry {
  display: flex;
  gap: 8px;
  align-items: baseline;
  padding: 3px 14px;
}

.t {
  flex: none;
  width: 72px;
}

.who {
  flex: none;
  width: 56px;
}

.who.sub {
  width: auto;
  min-width: 56px;
  color: var(--text-2);
}

.input {
  overflow-wrap: anywhere;
}

/* A subagent's fold: one row, its lines indented inside. */
.fold summary {
  cursor: pointer;
  list-style: none;
}

.fold summary::-webkit-details-marker {
  display: none;
}

.fold summary .who::before {
  content: '▸ ';
}

.fold[open] summary .who::before {
  content: '▾ ';
}

.fold .children {
  margin: 2px 14px 4px 94px;
  border-left: 2px solid var(--border);
}

.fold .children :deep(.entry) {
  padding-left: 10px;
}

.foot {
  padding: 8px 14px;
  border-top: 1px solid var(--border);
}
</style>

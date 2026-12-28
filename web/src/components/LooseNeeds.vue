<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import { chatPostError } from '../api'
import { alertColor } from '../badgeTone'
import { postTaskChat } from '../client'
import type { ChatCommand } from '../chatState'
import type { LooseIssues } from '../generated/views'
import { useNow } from '../live'
import { looseAnchor, queueBadge, rowLine, type QueueRow } from '../looseIssues'
import Badge from './Badge.vue'
import LooseProblemDetails from './LooseProblemDetails.vue'
import Markdown from './Markdown.vue'
import RelTime from './RelTime.vue'

// LooseNeeds is what belongs to the queue itself, above the Queue view's list:
// its problem and questions, its pause (own, from ownRows), and the pilot's
// open proposals with Accept and Reject for the queue's owners (take). Each
// card has an id (looseAnchor) the Inbox links to. Nothing shows without one.
// command: a command for the Queue task; sending: the key of the one on its way.
const props = defineProps<{ namespace: string; name: string; view: LooseIssues; own: QueueRow[]; take: boolean; sending: string }>()
const emit = defineEmits<{ sent: []; command: [cmd: ChatCommand, key: string] }>()

const now = useNow()
const cards = computed(() => props.own.map((p) => ({ p, line: rowLine(p, now.value) })))
const pilot = computed(() => props.view.pilotTask ?? '')
const canWrite = computed(() => props.take && !!pilot.value)

// Accept and Reject send the pilot the chat command the Cockpit's do.
const deciding = ref<number | null>(null)
const decideError = ref('')
async function decide(cmd: 'accept' | 'reject', proposal: number) {
  if (!pilot.value || deciding.value != null) return
  deciding.value = proposal
  decideError.value = ''
  try {
    await postTaskChat(props.namespace, props.name, pilot.value, { body: JSON.stringify({ cmd, proposal }), clientKey: crypto.randomUUID(), kind: 'command' })
    emit('sent')
  } catch (e) {
    decideError.value = chatPostError(e)
  } finally {
    deciding.value = null
  }
}

const chip = { color: 'neutral', variant: 'outline', size: 'sm', class: 'min-h-11 tablet:min-h-0' } as const
</script>

<template>
  <section v-if="own.length || view.proposals?.length" class="grid min-w-0 gap-2" aria-labelledby="loose-own" data-loose-needs>
    <h2 id="loose-own" class="m-0 text-sm font-semibold">About the queue</h2>
    <article v-for="{ p, line } in cards" :id="p.anchor" :key="p.key" class="card grid min-w-0 gap-2 px-3.5 py-3 text-sm" :aria-label="p.title" :data-loose-own="p.key">
      <div class="flex min-w-0 flex-wrap items-baseline gap-x-2">
        <Badge :tone="queueBadge[p.state].tone">{{ queueBadge[p.state].label }}</Badge>
        <b class="min-w-0 wrap-anywhere">{{ p.title }}</b>
        <RelTime v-if="p.since" class="faint ml-auto text-xs" :time="p.since" />
      </div>
      <p v-if="line.what || line.then" class="m-0 min-w-0 wrap-anywhere" data-loose-cause><Markdown v-if="line.what" mode="inline" :text="line.what" /> {{ line.then }}</p>
      <LooseProblemDetails :namespace="namespace" :name="name" :problem="p" :take="take" :sending="sending" @command="(cmd, key) => emit('command', cmd, key)" />
    </article>
    <article
      v-for="p in view.proposals"
      :id="looseAnchor({ proposal: p.id })"
      :key="`P${p.id}`"
      class="card grid min-w-0 gap-2 px-3.5 py-3 text-sm"
      :aria-label="`Proposal P${p.id}`"
      :data-proposal="p.id"
    >
      <div class="flex flex-wrap items-baseline gap-x-2">
        <Badge :tone="queueBadge.needsYou.tone">{{ queueBadge.needsYou.label }}</Badge>
        <b>🧭 P{{ p.id }}</b>
        <RelTime v-if="p.postedAt" class="faint ml-auto text-xs" :time="p.postedAt" />
      </div>
      <!-- The summary is the pilot's untrusted text: markdown without HTML. -->
      <Markdown class="min-w-0 wrap-anywhere" :text="p.summary" />
      <div v-if="canWrite" class="flex flex-wrap gap-1.5">
        <UButton v-bind="chip" label="Accept" :disabled="deciding != null" @click="decide('accept', p.id)" />
        <UButton v-bind="chip" label="Reject" :disabled="deciding != null" @click="decide('reject', p.id)" />
      </div>
    </article>
    <UAlert v-if="decideError" :color="alertColor('danger')" variant="subtle" :description="decideError" />
  </section>
</template>

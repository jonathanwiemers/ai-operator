<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { chatPostError } from '../api'
import { alertColor } from '../badgeTone'
import { postTaskChat } from '../client'
import type { ChatCommand } from '../chatState'
import type { LooseIssues } from '../generated/views'
import { useNow } from '../live'
import { looseAnchor, queueFixes, queueNeeds, roundLine } from '../looseIssues'
import ExtLink from './ExtLink.vue'
import LooseHandling from './LooseHandling.vue'
import LoosePilotChat from './LoosePilotChat.vue'
import LooseProblemHistory from './LooseProblemHistory.vue'
import Markdown from './Markdown.vue'
import ProblemFacts from './ProblemFacts.vue'
import ProblemSummary from './ProblemSummary.vue'
import PromptCard from './PromptCard.vue'
import RelTime from './RelTime.vue'

// LooseNeeds is the top of the Loose issues tab (R6 of "a pilot for the
// queue"): the pilot's round line; "Needs you" with the queue's
// problem cards (the Cockpit's card pieces: the summary with its fixes, facts
// and prompts answered in place, and the History, LooseProblemHistory) and the
// pilot's open proposals with Accept and Reject; "The operator is on it"
// (LooseHandling); and the composer to the queue's pilot for its owners (take)
// with the conversation (LoosePilotChat). Each card and row has an id
// (looseAnchor) the Inbox links to; the route's hash scrolls it into view once
// it is shown. command: a fix for the Queue task; sending: the key of the one
// on its way.
const props = defineProps<{ namespace: string; name: string; view: LooseIssues; take: boolean; sending?: string | null }>()
const emit = defineEmits<{ sent: []; command: [cmd: ChatCommand, key: string] }>()

const now = useNow()
const round = computed(() => roundLine(props.view.round, now.value))
const needs = computed(() => queueNeeds(props.view))
// The queue's own entry is loose-0; without one the top of the tab is.
const own = computed(() => [...needs.value.problems, ...needs.value.handling].some((p) => p.anchor === looseAnchor({ issue: 0 })))
const pilot = computed(() => props.view.pilotTask ?? '')
const canWrite = computed(() => props.take && !!pilot.value)

// Each navigation scrolls to the hash's card once, a repeated link to the
// same card too: vue-router does not change the route then, but runs the
// afterEach hooks (navs) and the router's scroll, which this one follows
// a frame later.
const route = useRoute()
const navs = ref(0)
onBeforeUnmount(useRouter().afterEach(() => void navs.value++))
const handling = ref<InstanceType<typeof LooseHandling> | null>(null)
const root = ref<HTMLElement | null>(null)
let scrolled = ''
watch(
  () => [route.hash, navs.value, needs.value, root.value] as const,
  async ([hash, nav]) => {
    const key = `${nav}${hash}`
    if (!hash || key === scrolled) return
    await nextTick()
    handling.value?.reveal(hash.slice(1))
    await new Promise(requestAnimationFrame)
    const id = hash.slice(1)
    const el = root.value?.id === id ? root.value : root.value?.querySelector(`[id="${CSS.escape(id)}"]`)
    if (!el || key === scrolled) return
    scrolled = key
    el.scrollIntoView({ block: 'nearest' })
  },
  { immediate: true },
)

const chat = ref<InstanceType<typeof LoosePilotChat> | null>(null)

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
    void chat.value?.reload()
  } catch (e) {
    decideError.value = chatPostError(e)
  } finally {
    deciding.value = null
  }
}

const chip = { color: 'neutral', variant: 'outline', size: 'sm' } as const
</script>

<template>
  <div ref="root" :id="own ? undefined : looseAnchor({ issue: 0 })" class="grid min-w-0 gap-4" data-loose-needs>
    <p v-if="round" class="m-0 text-(--text-2) tabular-nums" data-loose-round>{{ round }}</p>

    <section v-if="needs.count" class="grid min-w-0 gap-2" aria-labelledby="loose-problems">
      <h2 id="loose-problems" class="m-0 text-sm font-semibold">Needs you ({{ needs.count }})</h2>
      <article
        v-for="p in needs.problems"
        :id="p.anchor"
        :key="p.key"
        class="card grid min-w-0 gap-2 px-3.5 py-3 text-sm"
        :aria-label="p.iid ? `#${p.iid} ${p.title}` : p.title"
        :data-loose-problem="p.iid"
      >
        <div class="flex min-w-0 flex-wrap items-baseline gap-x-2">
          <ExtLink v-if="p.iid && p.url" :href="p.url" class="font-mono text-xs max-tablet:min-h-6 max-tablet:min-w-6">#{{ p.iid }}</ExtLink>
          <b class="min-w-0 wrap-anywhere">{{ p.title }}</b>
        </div>
        <p v-if="p.what" class="m-0 min-w-0 font-medium wrap-anywhere" data-loose-cause><Markdown mode="inline" :text="p.what" /></p>
        <ProblemSummary
          v-if="p.report"
          :report="p.report"
          :fixes="queueFixes(p)"
          :can-send="take"
          :sending="sending"
          @fix="(f) => f.cmd && emit('command', f.cmd, f.key)"
        />
        <ProblemFacts v-if="p.facts" :namespace="namespace" :name="name" :facts="p.facts" />
        <PromptCard v-for="q in p.prompts" :key="q.id" :namespace="namespace" :name="name" :prompt="q" :facts="p.facts" />
        <LooseProblemHistory v-if="p.iid && p.report" :namespace="namespace" :name="name" :iid="p.iid" />
      </article>
      <article
        v-for="p in needs.proposals"
        :id="looseAnchor({ proposal: p.id })"
        :key="`P${p.id}`"
        class="card grid min-w-0 gap-2 px-3.5 py-3 text-sm"
        :aria-label="`Proposal P${p.id}`"
        :data-proposal="p.id"
      >
        <div class="flex flex-wrap items-baseline gap-x-2">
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

    <LooseHandling v-if="needs.handling.length" ref="handling" :namespace="namespace" :name="name" :rows="needs.handling" />

    <LoosePilotChat v-if="pilot" ref="chat" :namespace="namespace" :name="name" :pilot="pilot" :take="take" :prompts="view.prompts" @sent="emit('sent')" />
  </div>
</template>

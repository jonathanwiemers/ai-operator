<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import { chatPostError } from '../api'
import { alertColor } from '../badgeTone'
import { postTaskChat } from '../client'
import { absTime } from '../format'
import { useNow } from '../live'
import { restLine, waitsLine } from '../needText'
import { promptKey } from '../promptCard'
import type { InboxItem, MilestoneView } from '../types'
import type { Need } from '../whereItStands'
import Markdown from './Markdown.vue'
import PauseCard from './PauseCard.vue'
import PromptCard from './PromptCard.vue'

// WhereItStandsNeed is one need of the Where it stands card with its
// remedies: what it blocks and how long it waits (needText.ts), the open
// questions through PromptCard, the pause or hold through PauseCard, a
// proposal with Accept and Reject (D945-P3). The cards are unanchored: the
// problem thread keeps the #prompt- anchors. A new pause
// (since, where it is known) or hold gets a new card. item is the Inbox item it is
// shown for, else the milestone's own.
const props = defineProps<{ namespace: string; name: string; milestone: MilestoneView; need: Need; since?: string; item?: InboxItem }>()

const now = useNow()
const rest = computed(() => {
  const item = props.item ?? (props.need.kind === 'problem' ? props.need.problem.item : undefined)
  return item ? restLine(item, now.value) : ''
})

// Accept and Reject send the pilot task the chat command the chat's buttons
// did; only owners with the chat grant get them.
const canAnswer = computed(() => !!props.milestone.permissions?.chat && !!props.milestone.pilot)
const sending = ref(false)
const sendError = ref('')
async function decide(cmd: 'accept' | 'reject', proposal: number) {
  const task = props.milestone.pilot?.task
  if (!task || sending.value) return
  sending.value = true
  sendError.value = ''
  try {
    await postTaskChat(props.namespace, props.name, task, {
      body: JSON.stringify({ cmd, proposal }),
      clientKey: crypto.randomUUID(),
      kind: 'command',
    })
  } catch (e) {
    sendError.value = chatPostError(e)
  } finally {
    sending.value = false
  }
}

const chip = { color: 'neutral', variant: 'outline', size: 'sm' } as const
</script>

<template>
  <div v-if="need.kind === 'problem'" class="grid min-w-0 gap-2.5" :data-need="need.key">
    <p v-if="rest" class="m-0 text-meta text-(--text-2)" data-need-rest>{{ rest }}</p>
    <PromptCard v-for="q in need.problem.prompts" :key="promptKey(q)" :namespace="namespace" :name="name" :prompt="q" unanchored />
    <PauseCard v-if="need.problem.paused" :key="`pause-${since}`" :since="since" :namespace="namespace" :name="name" :milestone="milestone" unanchored />
    <PauseCard v-else-if="need.problem.hold" :key="`hold-${need.problem.hold.since}`" :namespace="namespace" :name="name" :milestone="milestone" :hold="need.problem.hold" unanchored />
    <!-- Its page has the way out. Untrusted: markdown without HTML. -->
    <Markdown v-if="!need.problem.paused && !need.problem.hold && !need.problem.prompts.length && need.problem.item" class="min-w-0 wrap-anywhere" :text="need.problem.item.question || need.problem.item.reason" />
  </div>
  <div v-else class="grid min-w-0 gap-2 text-meta" :data-need="need.key" :data-proposal="need.proposal.id">
    <div class="flex flex-wrap items-baseline gap-x-2">
      <b>🧭 P{{ need.proposal.id }}</b>
      <time v-if="need.proposal.postedAt" class="muted ml-auto text-xs" :datetime="need.proposal.postedAt" :title="absTime(need.proposal.postedAt)">{{ waitsLine({ kind: 'proposal', at: need.proposal.postedAt }, now) }}</time>
    </div>
    <!-- The summary is the pilot's untrusted text: markdown without HTML. -->
    <Markdown class="min-w-0 wrap-anywhere" :text="need.proposal.summary" />
    <div v-if="canAnswer" class="flex flex-wrap gap-1.5">
      <UButton v-bind="chip" label="Accept" :disabled="sending" @click="decide('accept', need.proposal.id)" />
      <UButton v-bind="chip" label="Reject" :disabled="sending" @click="decide('reject', need.proposal.id)" />
    </div>
    <UAlert v-if="sendError" :color="alertColor('danger')" variant="subtle" :description="sendError" />
  </div>
</template>

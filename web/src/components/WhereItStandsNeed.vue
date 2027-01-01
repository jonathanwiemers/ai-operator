<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import { chatPostError } from '../api'
import { alertColor } from '../badgeTone'
import { postTaskChat } from '../client'
import { promptKey } from '../promptCard'
import type { MilestoneView } from '../types'
import type { Need } from '../whereItStands'
import Markdown from './Markdown.vue'
import PauseCard from './PauseCard.vue'
import PromptCard from './PromptCard.vue'
import RelTime from './RelTime.vue'

// WhereItStandsNeed is one need of the Where it stands card with its
// remedies: the pause or hold through PauseCard, the open questions through
// PromptCard, a proposal with Accept and Reject (D945-P3). The cards are
// unanchored: the problem thread keeps the #prompt- anchors. A new pause
// (since, where it is known) or hold gets a new card.
const props = defineProps<{ namespace: string; name: string; milestone: MilestoneView; need: Need; since?: string }>()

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
    <PauseCard v-if="need.problem.paused" :key="`pause-${since}`" :since="since" :namespace="namespace" :name="name" :milestone="milestone" unanchored />
    <PauseCard v-else-if="need.problem.hold" :key="`hold-${need.problem.hold.since}`" :namespace="namespace" :name="name" :milestone="milestone" :hold="need.problem.hold" unanchored />
    <PromptCard v-for="q in need.problem.prompts" :key="promptKey(q)" :namespace="namespace" :name="name" :prompt="q" unanchored />
  </div>
  <div v-else class="grid min-w-0 gap-2 text-meta" :data-need="need.key" :data-proposal="need.proposal.id">
    <div class="flex flex-wrap items-baseline gap-x-2">
      <b>🧭 P{{ need.proposal.id }}</b>
      <RelTime v-if="need.proposal.postedAt" class="faint ml-auto text-xs" :time="need.proposal.postedAt" />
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

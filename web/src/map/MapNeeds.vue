<script setup lang="ts">
// What a card of the live map needs from an owner, answered in the panel with
// the components of the other pages, the oldest first (needs.ts). A sent
// answer stays until the operator took it; when nothing is left, the panel
// says so and offers the next card.
import type { ButtonProps } from '@nuxt/ui'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UNavigationMenu from '@nuxt/ui/components/NavigationMenu.vue'
import { computed, defineAsyncComponent, inject, onUnmounted, ref, watch } from 'vue'
import { answerHost } from '../answerHost'
import type { ChatCommand } from '../chatState'
import DependencyDismiss from '../components/DependencyDismiss.vue'
import LooseProblemDetails from '../components/LooseProblemDetails.vue'
import LooseProposal from '../components/LooseProposal.vue'
import Markdown from '../components/Markdown.vue'
import PlanWizardButton from '../components/PlanWizardButton.vue'
import PromptCard from '../components/PromptCard.vue'
import WhereItStandsNeed from '../components/WhereItStandsNeed.vue'
import type { InboxItem, LooseIssues, MapCard, MilestoneView, PlanView } from '../generated/views'
import { inboxRoute } from '../inboxRoute'
import { ownersNote, rowLine } from '../looseIssues'
import { useCommandSend } from '../useCommandSend'
import MapQuestion from './MapQuestion.vue'
import { loads, needBlocks, type Block } from './needs'
import { chatOffText } from './readers'

const PlanDecisionWizard = defineAsyncComponent(() => import('../components/PlanDecisionWizard.vue'))
const props = defineProps<{
  card: MapCard
  needs: InboxItem[]
  milestone: MilestoneView | null
  loose: LooseIssues | null
  plan: PlanView | null
  // failed: a page did not load, so its items are links.
  failed: boolean
  chatOff: boolean
  now: number
  others: number
}>()
const emit = defineEmits<{ next: []; reload: []; plan: [] }>()

const at = computed(() => ({ namespace: props.card.namespace, name: props.card.project }))
const take = computed(() => !!props.loose?.take && !!props.loose.queueTask)
const seen = new Set<string>()
const link = (item: InboxItem): Block => ({ key: item.key, items: [item.key], kind: 'link', item })
const blocks = computed<Block[]>(() =>
  props.failed ? props.needs.map(link) : needBlocks(props.needs, { milestone: props.milestone, loose: props.loose, now: props.now }, (key) => seen.has(key)),
)
const waiting = computed(() => {
  const from = loads(props.needs)
  return !props.failed && ((!!from.milestone && !props.milestone) || (from.queue && !props.loose))
})
const host = inject(answerHost, null)
const self = Symbol('needs')
watch(waiting, (loads) => host?.asks(self, loads && null), { immediate: true })
onUnmounted(() => host?.asks(self, false))
// had: something needed an owner here since the panel shows this card.
const had = ref(false)
watch(
  blocks,
  (list) => {
    for (const b of list) if (b.kind !== 'link') for (const k of b.items) seen.add(k)
    had.value ||= list.length > 0
  },
  { immediate: true },
)

// The queue's commands go to its own task; the answer shows under the row (of).
const cmds = useCommandSend(() => at.value, `queue:${props.card.namespace}/${props.card.project}`)
const pending = computed(() => cmds.sending.value || (cmds.sent.value && !cmds.error.value && cmds.answer.value.state === 'pending' ? cmds.sent.value.key : ''))
const row = cmds.label
function command(cmd: ChatCommand, key: string, of: string) {
  if (pending.value) return
  row.value = of
  void cmds.send(props.loose?.queueTask, cmd, key)
}
const failure = computed(() => cmds.error.value || (cmds.answer.value.state === 'failed' ? cmds.answer.value.reason : ''))
const reply = computed(() => (pending.value ? 'Waiting for the operator…' : cmds.answer.value.state === 'answered' ? cmds.answer.value.text || 'The operator answered.' : ''))
watch(cmds.answer, (a) => {
  if (a.state === 'answered') emit('reload')
})

// Nothing is left here: on to the next card that needs the owner.
const next = computed<ButtonProps[]>(() => (props.others ? [{ label: `Next: ${props.others} ${props.others === 1 ? 'needs' : 'need'} you`, color: 'neutral', variant: 'outline', onClick: () => emit('next') }] : []))

const wizard = ref(false)
const owner = computed(() => !!props.plan?.permissions.steer)
const questions = computed(() => props.plan?.decisions.filter((d) => d.state === 'open').length ?? 0)
const cannot = (whose: string) => (props.chatOff ? `${chatOffText} Answer in GitLab.` : `Only the ${whose}'s owners can accept or reject.`)
</script>

<template>
  <section v-if="blocks.length || waiting || questions || had" class="grid min-w-0 gap-3" aria-label="Needs you" data-map-panel-needs>
    <h3 v-if="blocks.length || questions" class="m-0 text-xs font-medium text-(--text-2)">Needs you</h3>
    <div v-for="b in blocks" :key="b.key" class="grid min-w-0 gap-2" :data-map-need="b.key">
      <WhereItStandsNeed v-if="b.kind === 'milestone' && milestone" v-bind="at" :milestone="milestone" :need="b.need" />
      <PromptCard v-else-if="b.kind === 'prompt'" v-bind="at" :prompt="b.prompt" unanchored />
      <MapQuestion v-else-if="b.kind === 'question'" v-bind="at" :task="b.task" :prompt-i-d="b.promptID" :skip="b.skip" />
      <template v-else-if="b.kind === 'proposal'">
        <p class="m-0"><span class="font-mono">P{{ b.proposal.id }}</span> The pilot proposes:</p>
        <Markdown class="min-w-0 wrap-anywhere" :text="b.proposal.summary" />
        <LooseProposal v-bind="at" :pilot="b.queue ? loose?.pilotTask : milestone?.pilot?.task" :proposal="b.proposal.id" :take="b.queue ? take : !!milestone?.permissions?.chat" @sent="emit('reload')" />
        <p v-if="b.queue ? !take : !milestone?.permissions?.chat" class="m-0 text-(--text-2)">{{ cannot(b.queue ? 'queue' : 'milestone') }}</p>
      </template>
      <template v-else-if="b.kind === 'queue'">
        <p class="m-0 font-medium wrap-anywhere"><span v-if="b.row.iid" class="font-mono">#{{ b.row.iid }}</span> {{ b.row.title }}</p>
        <Markdown v-if="rowLine(b.row, now).what" class="min-w-0 wrap-anywhere" :text="rowLine(b.row, now).what" />
        <LooseProblemDetails v-bind="at" :problem="b.row" :take="take" :sending="pending" @command="(cmd, key) => command(cmd, key, b.key)" />
        <template v-if="row === b.key">
          <p v-if="failure && !pending" class="m-0 wrap-anywhere text-(--tone-danger-fg)" role="alert">{{ failure }}</p>
          <p v-else-if="reply" class="m-0 wrap-anywhere text-(--text-2)" role="status">{{ reply }}</p>
        </template>
        <p v-if="!take && loose" class="m-0 text-(--text-2)">{{ chatOff ? chatOffText : ownersNote(loose.ownerSubjects) }}</p>
      </template>
      <template v-else-if="b.kind === 'dependency' || b.kind === 'plan' || b.kind === 'link'">
        <p v-if="b.item.reason && b.kind !== 'plan'" class="m-0 line-clamp-4 text-(--text-2) wrap-anywhere">{{ b.item.reason }}</p>
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <UNavigationMenu orientation="vertical" color="neutral" class="min-w-0 flex-1" :aria-label="b.item.title || 'Its page'" :items="[{ label: b.item.title || 'Open its page', to: inboxRoute(b.item), icon: 'i-lucide-arrow-right' }]" />
          <DependencyDismiss v-if="b.kind === 'dependency' && b.item.mr" v-bind="{ namespace: card.namespace, project: card.project }" :mr="b.item.mr" :task="b.item.task" />
        </div>
      </template>
    </div>
    <div v-if="questions && plan" data-map-need="decisions">
      <PlanWizardButton v-if="owner" :decisions="plan.decisions" :phase="plan.phase" @open="wizard = true" />
      <p v-else class="m-0 text-(--text-2)">{{ questions }} open: only who may steer the project can answer.</p>
      <PlanDecisionWizard v-if="owner" v-model:open="wizard" v-bind="at" :plan="plan.name" :view="plan" @sent="emit('plan')" @view="emit('plan')" />
    </div>
    <p v-if="waiting" class="m-0 text-(--text-2)">Loading…</p>
    <UEmpty v-else-if="had && !blocks.length && !questions" title="Nothing needs you here any more" variant="naked" size="sm" role="status" data-map-settled :actions="next" />
  </section>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import UIcon from '@nuxt/ui/components/Icon.vue'
import { computed, onUnmounted, ref, watch } from 'vue'
import { eventMessage, stateLine } from '../../chatView'
import { actorLook, stepActorLabel, stepBadges, stepSummary } from '../../cockpitStep'
import { clockTime, fullTime } from '../../format'
import { useNow } from '../../live'
import type { CockpitScope, CockpitStep } from '../../stream'
import type { ProjectDetail, PromptView } from '../../types'
import Badge from '../Badge.vue'
import EventCard from '../stream/EventCard.vue'
import CockpitPart from './CockpitPart.vue'

// CockpitStep is one step of the Cockpit feed (R7 of "Desk: one scroll,
// newest first", Decisions 6 and 7): one line, closed by default, with the
// actor, the summary, the issue chip (filter), its state badges and the time.
// Opened it shows today's cards: the event's, a group's events', a note
// thread's, an owner message's. An owner message keeps its state line and
// the pilot's answers visible under the line. A story step opens to its part
// lines (CockpitPart), oldest first. Expand all opens every step, not its
// parts; reveal opens it for an #event-<id> link, and revealEvent the part
// with that event. filterable: the chip filters the
// feed (not on the Overview, where issue numbers repeat across projects).
const props = defineProps<{
  step: CockpitStep
  expandAll: boolean
  reveal?: boolean
  revealEvent?: number
  filterable?: boolean
  project?: ProjectDetail | null
  prompts?: PromptView[]
  canSteer?: boolean
  scopeKind?: CockpitScope
}>()
const emit = defineEmits<{ filter: [issue: number]; posted: [] }>()

const open = ref(props.expandAll || !!props.reveal)
watch(
  () => props.expandAll,
  // Off keeps the step an #event- link opened (reveal).
  (all) => (open.value = all || !!props.reveal),
)
watch(
  () => props.reveal,
  (r) => {
    if (r) open.value = true
  },
)

// Where the step happened (R9, D946-P1): chips that navigate. A project
// Cockpit says the milestone; the Overview the project and the milestone.
const projectTo = computed(() => ({
  name: 'stream-project' as const,
  params: { namespace: props.step.namespace, name: props.step.project },
  query: { tab: 'cockpit' },
}))
const milestone = computed(() => {
  const iid = props.step.milestoneIID
  if (!iid || !props.scopeKind || props.scopeKind === 'milestone') return undefined
  const title = props.scopeKind === 'project' ? props.project?.milestones.find((m) => m.iid === iid)?.title : undefined
  return {
    label: `%${iid}`,
    aria: title ? `Milestone %${iid}: ${title}` : `Milestone %${iid}`,
    to: { name: 'stream-milestone' as const, params: { namespace: props.step.namespace, name: props.step.project, iid: String(iid) }, query: { tab: 'cockpit' } },
  }
})

const look = computed(() => actorLook[props.step.actor])
const summary = computed(() => stepSummary(props.step))
const badges = computed(() => stepBadges(props.step, { prompts: props.prompts }))
const clock = useNow()

// The message's state line; its time since sending ticks each second while
// it waits for its answer.
const message = computed(() => (props.step.type === 'message' ? eventMessage(props.step.message) : undefined))
const answered = computed(() => props.step.type === 'message' && props.step.answers.length > 0)
const now = ref(Date.now())
let timer: number | undefined
watch(
  () => !!message.value && !answered.value && message.value.metadata.state !== 'answered',
  (waiting) => {
    window.clearInterval(timer)
    now.value = Date.now()
    if (waiting) timer = window.setInterval(() => (now.value = Date.now()), 1000)
  },
  { immediate: true },
)
onUnmounted(() => window.clearInterval(timer))
const state = computed(() => (message.value ? stateLine(message.value, answered.value, now.value) : ''))
</script>

<template>
  <li class="step" data-cockpit-step :data-actor="step.actor" :data-step-type="step.type" :data-story="step.type === 'story' ? step.story : undefined">
    <div class="line">
      <UButton
        color="neutral"
        variant="ghost"
        size="sm"
        class="trigger"
        :ui="{ trailingIcon: 'ms-auto' }"
        :aria-expanded="open"
        :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
        data-cockpit-step-toggle
        @click="open = !open"
      >
        <UIcon :name="look.icon" class="size-4 shrink-0" />
        <span class="actor">{{ stepActorLabel(step) }}</span>
        <span class="summary">{{ summary }}</span>
      </UButton>
      <UButton
        v-if="step.issueIID != null && filterable"
        color="neutral"
        variant="soft"
        size="xs"
        :label="`#${step.issueIID}`"
        :aria-label="`Show only #${step.issueIID}`"
        data-cockpit-chip
        @click="emit('filter', step.issueIID)"
      />
      <span v-else-if="step.issueIID != null" class="faint ref">#{{ step.issueIID }}</span>
      <UButton
        v-if="scopeKind === 'all'"
        :to="projectTo"
        color="neutral"
        variant="soft"
        size="xs"
        class="place"
        :label="step.project"
        :aria-label="`Project ${step.project}`"
        data-cockpit-project-chip
      />
      <UButton
        v-if="milestone"
        :to="milestone.to"
        color="neutral"
        variant="soft"
        size="xs"
        :label="milestone.label"
        :aria-label="milestone.aria"
        data-cockpit-milestone-chip
      />
      <Badge v-for="(b, i) in badges" :key="i" :tone="b.tone" data-cockpit-step-state>{{ b.label }}</Badge>
      <time class="faint time" :datetime="step.at" :title="fullTime(step.at)">{{ clockTime(step.at, clock) }}</time>
    </div>
    <p v-if="state" class="state faint" data-cockpit-message-state>{{ state }}</p>
    <ol v-if="step.type === 'message' && step.answers.length" class="cards answers" data-cockpit-answers>
      <li v-for="a in step.answers" :key="`${a.kind}:${a.id}`"><EventCard :event="a" /></li>
    </ol>
    <UCollapsible v-model:open="open">
      <template #content>
        <ol v-if="step.type === 'story'" class="parts body" data-cockpit-step-body>
          <CockpitPart
            v-for="e in step.parts"
            :key="`${e.kind}:${e.id}`"
            :event="e"
            :reveal="reveal && revealEvent === e.id"
            :project="project"
            :prompts="prompts"
            :can-steer="canSteer"
            @posted="emit('posted')"
          />
        </ol>
        <ol v-else class="cards body" data-cockpit-step-body>
          <template v-if="step.type === 'group'">
            <li v-for="e in step.events" :key="`${e.kind}:${e.id}`">
              <EventCard :event="e" :project="project" :prompts="prompts" :can-steer="canSteer" @posted="emit('posted')" />
            </li>
          </template>
          <li v-else-if="step.type === 'notes'">
            <EventCard :notes="step.notes" :project="project" :can-steer="canSteer" @posted="emit('posted')" />
          </li>
          <li v-else>
            <EventCard
              :event="step.type === 'message' ? step.message : step.event"
              :project="project"
              :prompts="prompts"
              :can-steer="canSteer"
              @posted="emit('posted')"
            />
          </li>
        </ol>
      </template>
    </UCollapsible>
  </li>
</template>

<style scoped>
.step {
  display: grid;
  gap: 4px;
  min-width: 0;
  border-bottom: 1px solid var(--border);
  padding: 2px 0 4px;
}
.line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.trigger {
  flex: 1 1 auto;
  min-width: 0;
  justify-content: flex-start;
  text-align: left;
}
.place {
  max-width: 14rem;
}
@media (max-width: 759.98px) {
  /* Chips wrap under the summary on a phone. */
  .trigger {
    flex-basis: 100%;
  }
}
.actor {
  flex-shrink: 0;
  font-weight: 600;
}
.summary {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ref,
.time {
  flex-shrink: 0;
  font-size: 12px;
}
.state {
  margin: 0 0 0 34px;
  font-size: 12px;
}
.cards {
  display: grid;
  gap: 10px;
  margin: 0;
  padding: 0 0 4px 16px;
  list-style: none;
}
.parts {
  display: grid;
  gap: 2px;
  margin: 0;
  padding: 0 0 4px 16px;
  list-style: none;
}
.body {
  padding-top: 6px;
}
</style>

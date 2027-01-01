<script setup lang="ts">
import { milestoneIssueURL } from '../format'
import { gitlabBadge } from '../gitlabLimit'
import { useNow } from '../live'
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref, useId, watch } from 'vue'
import { useRouter } from 'vue-router'
import { hasFeature } from '../api'
import { companionOf } from '../companion'
import {
  canRevisit,
  decisionHref,
  laneGroups,
  parallelCommand,
  parallelMax,
  parallelMin,
  queueRows,
  queueTone,
  resumeCommand,
  revisitCommand,
  waitingRow,
  waveChip,
  wavesLabel,
} from '../milestoneQueue'
import type { MilestoneView } from '../types'
import Truncated from '../ui/Truncated.vue'
import { useCommandSend } from '../useCommandSend'
import { resumeAriaLabel, resumeLabel, resumeRefusal } from '../resumeLabel'
import Badge from './Badge.vue'
import CommandStatus from './CommandStatus.vue'
import CompanionChip from './CompanionChip.vue'
import ExtLink from './ExtLink.vue'
import LocalText from './LocalText.vue'
import WorkBadge from './WorkBadge.vue'
import WorkLine from './WorkLine.vue'

// QueueList is a milestone's autopilot queue: per issue its state, merge
// request, implement task and the decisions recorded for it, what a waiting
// issue waits for and why a held one is held. Titles, decision titles and
// hold reasons are untrusted text: rendered as text only.
//
// Utilities only (docs/contributing/web-ui.md, "Milestone Pilot"): an item's position and
// number (never wrapped), its title (two lines, the rest on tap) and its
// state wrap onto lines of their own where the column is narrow; a planned
// item shows its wave chip (W1, W2, …) after its number. Links, Revisit,
// Resume and the stepper's buttons are 44 px high on phones. The order is queueRows'
// order; grouped (the Issues tab), the items are in lanes (laneGroups) and
// keep their queue position.
const props = defineProps<{ namespace: string; name: string; milestone: MilestoneView; grouped?: boolean }>()
const now = useNow()

const rows = computed(() =>
  queueRows(props.milestone.autopilot?.items ?? [], props.milestone.spec.status.autopilot?.items).map((q, n) => ({
    ...q,
    position: n + 1,
  })),
)
const groups = computed(() => {
  const a = props.milestone.autopilot
  return props.grouped && a ? laneGroups(rows.value, a.running, a.maxParallel) : [{ lane: '', label: '', items: rows.value }]
})

// Revisit: owners send {cmd:'revisit', decision} to the pilot task (the
// target of milestone prompts); the operator's reply names the new prompt.
// Resume: viewers who may chat send {cmd:'resume', issue} to the spec task,
// as the pause card's Resume does. One command at a time; the status line
// follows the last one sent.
const pilotTask = computed(() => props.milestone.pilot?.task)
const canResume = computed(() => !!props.milestone.permissions?.chat)
const { sending, error, sent, answer, promptID, send } = useCommandSend(() => props)

const revisit = (decision: string) => send(pilotTask.value, revisitCommand(decision), decision)
const resume = (iid: number) => send(props.milestone.spec.name, resumeCommand(iid), `#${iid}`)
// uid prefixes the ids of the refusal texts a disabled Resume names.
const uid = useId()

// The limit stepper (grouped, owners: the parallel grant): − and + send
// {cmd:'parallel', parallel} to the spec task, as `/agent parallel N`.
// The new limit shows as pending until the view's maxParallel reports it,
// or until the post or the operator's answer fails.
const maxParallel = computed(() => props.milestone.autopilot?.maxParallel ?? 0)
const canParallel = computed(() => !!props.grouped && !!props.milestone.permissions?.parallel && maxParallel.value > 0)
const pendingLimit = ref<number | null>(null)
const limit = computed(() => pendingLimit.value ?? maxParallel.value)
// Also when a step goes back to the limit the view has (+ then −).
watch([maxParallel, pendingLimit], ([n, p]) => {
  if (n === p) pendingLimit.value = null
})
watch(answer, (a) => {
  if (a.state === 'failed' && sent.value?.kind === 'parallel') pendingLimit.value = null
})
async function step(by: 1 | -1) {
  const cmd = parallelCommand(limit.value, by)
  if (!cmd || cmd.cmd !== 'parallel') return
  const before = pendingLimit.value
  pendingLimit.value = cmd.parallel
  if (!(await send(props.milestone.spec.name, cmd, String(cmd.parallel)))) pendingLimit.value = before
}
// waves: "N waves" for a plan of several layers (display only).
const waves = computed(() => wavesLabel(props.milestone.autopilot?.items ?? []))

// companion: the issue's companion merge request, if it has one.
const companion = (iid: number) => companionOf(props.milestone.companions, iid)

// A decision ID opens the milestone's Decisions tab at its card with the
// history feature (R14, D548-P2), else the GitLab comment.
const router = useRouter()
const milestonePath = computed(() => {
  const { namespace, name } = props
  return router.resolve({ name: 'stream-milestone', params: { namespace, name, iid: String(props.milestone.iid) } }).path
})
const decisionLink = (d: { id: string; url?: string }) => decisionHref(d, milestonePath.value, hasFeature('history'))
// decisionsShown: a row lists its decisions and revisit.
const decisionsShown = (q: { decisions: unknown[]; revisitOf?: string }) => q.decisions.length > 0 || !!q.revisitOf

const issueURL = (iid: number) => milestoneIssueURL(props.milestone.webURL, iid)

// tap: a link in a row, at least 44 px high on phones.
const tap = 'inline-flex min-h-11 items-center tablet:min-h-0'
const note = 'text-meta text-(--text-3)'
// laneHead: a lane's heading (h3, below the section's h2), spaced from the lane above it.
const laneHead = 'm-0 mb-1 px-3 text-xs font-semibold tracking-normal text-(--text-2) normal-case'
</script>

<template>
  <p v-if="grouped && waves" :class="[laneHead, 'mt-0 mb-2 font-normal text-(--text-3)']" data-waves>{{ waves }}</p>
  <template v-for="(g, n) in groups" :key="g.lane">
    <h3
      v-if="g.lane === 'running' && canParallel"
      :class="[laneHead, n ? 'mt-3' : 'mt-0', 'flex flex-wrap items-center gap-x-1']"
      data-lane-head
    >
      <span>Running {{ milestone.autopilot?.running ?? 0 }} of</span>
      <span class="inline-flex items-center gap-0.5" role="group" aria-label="Parallel limit" data-stepper>
        <UButton
          icon="i-lucide-minus"
          color="neutral"
          variant="outline"
          size="xs"
          class="min-h-11 min-w-11 justify-center tablet:min-h-0 tablet:min-w-0"
          :disabled="!!sending || limit <= parallelMin"
          aria-label="Fewer at a time"
          @click="step(-1)"
        />
        <span
          class="min-w-6 text-center tabular-nums"
          :class="pendingLimit !== null && 'text-(--text-3) italic'"
          :title="pendingLimit !== null ? `Pending: ${pendingLimit} at a time` : `${limit} at a time`"
          data-limit
        >{{ limit }}</span>
        <UButton
          icon="i-lucide-plus"
          color="neutral"
          variant="outline"
          size="xs"
          class="min-h-11 min-w-11 justify-center tablet:min-h-0 tablet:min-w-0"
          :disabled="!!sending || limit >= parallelMax"
          aria-label="More at a time"
          @click="step(1)"
        />
      </span>
    </h3>
    <h3 v-else-if="g.label" :class="[laneHead, n ? 'mt-3' : 'mt-0']" data-lane-head>{{ g.label }}</h3>
    <ol
      v-if="g.items.length || !g.label"
      class="m-0 list-none divide-y divide-(--border) p-0 text-meta"
      :aria-label="g.label || 'Queue'"
      :data-lane="g.lane || undefined"
    >
      <li v-for="q in g.items" :key="q.iid" class="px-3 py-1.5 hover:bg-(--surface-2)" data-queue-item>
        <div class="flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
          <span class="w-5 shrink-0 text-right tabular-nums text-(--text-3)" data-position>{{ q.position }}</span>
          <ExtLink :href="issueURL(q.iid)" class="font-mono text-xs whitespace-nowrap" :class="tap" data-iid>#{{ q.iid }}</ExtLink>
          <span
            v-if="waveChip(q.wave)"
            class="rounded-full bg-(--surface-3) px-1.5 text-xs leading-[18px] font-semibold whitespace-nowrap tabular-nums text-(--text-2)"
            :title="`Wave ${q.wave} of the plan`"
            data-wave
          >{{ waveChip(q.wave) }}</span>
          <Truncated class="min-w-0 flex-[1_1_12rem] [overflow-wrap:anywhere]" :lines="2" :text="q.title" />
          <Badge v-if="gitlabBadge(q, now)" class="ml-auto tabular-nums" tone="neutral" data-gitlab-limit>{{ gitlabBadge(q, now) }}</Badge>
          <WorkBadge v-if="q.work" :class="{ 'ml-auto': !gitlabBadge(q, now) }" :work="q.work" />
          <Badge v-else :class="{ 'ml-auto': !gitlabBadge(q, now) }" :tone="queueTone(q.state)">{{ q.state.toLowerCase() }}</Badge>
        </div>
        <div v-if="q.work && (q.lane !== 'waiting' || waitingRow(q).line)" class="ml-[26px] flex min-w-0">
          <WorkLine :work="q.work" :at="{ namespace, name, milestone: milestone.iid, issue: q.iid, task: q.task }" />
        </div>
        <div
          v-if="q.mergeRequestIID || q.task || decisionsShown(q) || companion(q.iid) || (q.lane === 'waiting' && waitingRow(q).label)"
          class="ml-[26px] flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-(--text-3)"
        >
          <span v-if="q.lane === 'waiting' && waitingRow(q).label" data-waiting>{{ waitingRow(q).label }}</span>
          <ExtLink v-if="q.mergeRequestURL" :href="q.mergeRequestURL" :class="tap">!{{ q.mergeRequestIID }}</ExtLink>
          <span v-else-if="q.mergeRequestIID">!{{ q.mergeRequestIID }}</span>
          <CompanionChip v-if="companion(q.iid)" :companion="companion(q.iid)!" :class="companion(q.iid)!.mrURL && tap" />
          <RouterLink v-if="q.task" :to="{ name: 'task', params: { namespace, name, task: q.task } }" :class="tap">
            task
          </RouterLink>
          <span v-if="q.revisitOf">revisits {{ q.revisitOf }}</span>
          <span
            v-for="d in q.decisions"
            :key="d.id"
            class="inline-flex items-center gap-1"
            :class="{ 'line-through opacity-55': d.superseded }"
            :title="d.title"
          >
            <RouterLink v-if="decisionLink(d).startsWith('/')" :to="decisionLink(d)" :class="tap" data-decision-link>
              <code>{{ d.id }}</code>
            </RouterLink>
            <ExtLink v-else-if="decisionLink(d)" :href="decisionLink(d)" :class="tap"><code>{{ d.id }}</code></ExtLink>
            <code v-else>{{ d.id }}</code>
            <UButton
              v-if="pilotTask && canRevisit(d, milestone.permissions)"
              color="neutral"
              variant="outline"
              size="xs"
              :disabled="!!sending"
              :label="sending === d.id ? '…' : 'Revisit'"
              @click="revisit(d.id)"
            />
          </span>
        </div>
        <div v-if="q.lane === 'held' && q.hold" class="ml-[26px] flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs" data-hold>
          <!-- Its line says what it was held for once that is fixed. -->
          <span v-if="(q.hold.reason || !q.work) && !q.work?.held" class="min-w-0 flex-[1_1_12rem] [overflow-wrap:anywhere] text-(--text-2)"><LocalText :text="q.hold.reason || 'Held.'" /></span>
          <Badge v-if="q.ciGreenSinceHold" tone="success" data-ci-green-since-hold>CI green since the hold</Badge>
          <UButton
            v-if="canResume"
            color="neutral"
            variant="outline"
            size="xs"
            class="min-h-11 justify-center tablet:min-h-0"
            :disabled="!!sending || !!resumeRefusal(q.hold)"
            :aria-describedby="resumeRefusal(q.hold) ? `${uid}-refused-${q.iid}` : undefined"
            :label="sending === `#${q.iid}` ? '…' : resumeLabel(q.hold.resumeRemedy)"
            :aria-label="resumeAriaLabel(q.hold.resumeRemedy, q.iid)"
            @click="resume(q.iid)"
          />
          <span v-if="canResume && resumeRefusal(q.hold)" :id="`${uid}-refused-${q.iid}`" class="basis-full [overflow-wrap:anywhere] text-(--text-2)" data-resume-refused>Resume is refused: <LocalText :text="resumeRefusal(q.hold)" /></span>
        </div>
      </li>
    </ol>
  </template>
  <CommandStatus :sent="sent" :answer="answer" :error="error" :prompt="promptID" />
  <div v-if="!rows.length" :class="note">The queue is empty.</div>
</template>

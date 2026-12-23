<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import { session } from '../../api'
import { postMilestoneNote } from '../../client'
import { ciLabel, ciTone, clockTime, cost, duration, errorMessage, fullTime, plural, shortSHA } from '../../format'
import { runResultTone } from '../../cockpitStep'
import { useNow } from '../../live'
import type { CIState, ProjectDetail, PromptView, StreamEvent } from '../../types'
import { promptForEvent } from '../../stream'
import {
  isReleaseEvent,
  releaseEventBadge,
  releaseEventIssues,
  releaseEventText,
  releaseEventTitle,
} from '../../releaseEvents'
import { lessonEventBadge } from '../../lessonEvents'
import Badge from '../Badge.vue'
import CockpitDecision from '../cockpit/CockpitDecision.vue'
import ExtLink from '../ExtLink.vue'
import LocalText from '../LocalText.vue'
import Markdown from '../Markdown.vue'
import { askedQuestion, promptAnsweredSummary, promptOfAnswer, promptStatus, shortStatus } from '../../promptCard'
import NoteThread from '../NoteThread.vue'
import { fromStreamEvents } from '../../noteThread'

const props = defineProps<{
  event?: StreamEvent
  notes?: StreamEvent[]
  project?: ProjectDetail | null
  canSteer?: boolean
  prompts?: PromptView[]
}>()
const emit = defineEmits<{ posted: [] }>()
const now = useNow()
const posting = ref(false)
const sendError = ref('')

const e = computed(() => props.event)
const threadNotes = computed(() => fromStreamEvents(props.notes ?? [], session.me?.username))
const prompt = computed(() => (props.event ? promptForEvent(props.event, props.prompts) : undefined))
const question = computed(() =>
  e.value ? askedQuestion(e.value.summary ?? '', e.value.data.promptID ?? '', prompt.value) : '',
)
const anchor = computed(() => (e.value && e.value.kind !== 'chat.user' && e.value.kind !== 'chat.agent' ? `event-${e.value.id}` : undefined))
const isPrompt = computed(() => !!e.value?.kind.startsWith('prompt.'))
const isRelease = computed(() => !!e.value && isReleaseEvent(e.value))
const releaseBadge = computed(() => (e.value ? releaseEventBadge(e.value) : undefined))
const lessonBadge = computed(() => (e.value ? lessonEventBadge(e.value) : undefined))

// promptTo: the Cockpit of the prompt's milestone (or project), at its card.
function promptTo(ev: StreamEvent) {
  const hash = '#prompt-' + (ev.data.promptID ?? '')
  const params = { namespace: ev.namespace, name: ev.project }
  return ev.milestoneIID
    ? { name: 'stream-milestone' as const, params: { ...params, iid: ev.milestoneIID }, query: { tab: 'cockpit' }, hash }
    : { name: 'stream-project' as const, params, query: { tab: 'cockpit' }, hash }
}
// retroTo: the Retrospective tab of the event's milestone.
function retroTo(ev: StreamEvent) {
  return {
    name: 'stream-milestone' as const,
    params: { namespace: ev.namespace, name: ev.project, iid: ev.milestoneIID },
    query: { tab: 'retrospective' },
  }
}
const taskRunning = computed(() => {
  const ev = e.value
  if (!ev || ev.kind !== 'run.started' || !ev.task || !props.project) return false
  const t = [...(props.project.milestones ?? []).flatMap((m) => m.tasks), ...(props.project.unplanned ?? [])].find(
    (x) => x.name === ev.task,
  )
  return t?.runPending || t?.status.phase === 'Running'
})

async function decide(yes: boolean) {
  const ev = e.value
  if (!ev?.milestoneIID || ev.data.proposalID == null || posting.value) return
  const body = `${yes ? 'yes' : 'no'} P${ev.data.proposalID}`
  posting.value = true
  sendError.value = ''
  try {
    await postMilestoneNote(ev.namespace, ev.project, ev.milestoneIID, body)
    emit('posted')
  } catch (err) {
    sendError.value = errorMessage(err)
  } finally {
    posting.value = false
  }
}

function taskLink(ev: StreamEvent) {
  if (!ev.task) return undefined
  return {
    name: 'task' as const,
    params: { namespace: ev.namespace, name: ev.project, task: ev.task },
  }
}
</script>

<template>
  <NoteThread v-if="notes" compact :notes="threadNotes" />
  <!-- Chat ids are their own id space: only history events are #event-<id> targets. -->
  <div v-else-if="e" :id="anchor" tabindex="-1" class="ev rounded-(--radius)" :class="{ warn: e.kind === 'needs' }">
    <div class="av sys rounded-full text-sm">
      <template v-if="e.kind === 'run.started' || e.kind === 'run.finished'">▶</template>
      <template v-else-if="e.kind === 'ci'">✕</template>
      <template v-else-if="e.kind === 'ci.started'">◌</template>
      <template v-else-if="e.kind === 'review'">◎</template>
      <template v-else-if="e.kind === 'merged'">⇡</template>
      <template v-else-if="e.kind === 'needs'">!</template>
      <template v-else-if="e.kind === 'proposal'">P</template>
      <template v-else-if="e.kind === 'autopilot'">◇</template>
      <template v-else-if="e.kind === 'retrospective'">R</template>
      <template v-else-if="e.kind === 'checkpoint'">💾</template>
      <template v-else-if="isRelease">⚑</template>
      <template v-else-if="isPrompt">?</template>
      <template v-else-if="e.kind === 'chat.user' || e.kind === 'chat.agent'">C</template>
      <template v-else-if="e.kind === 'decision.recorded'">D</template>
      <template v-else-if="lessonBadge">L</template>
      <template v-else>·</template>
    </div>
    <!-- Long URLs, branches and SHAs break anywhere (overflow-wrap is
         inherited), so a row never widens the stream on a phone. -->
    <div class="min-w-0 wrap-anywhere">
      <div class="meta text-meta">
        <b v-if="isRelease && releaseEventTitle(e)" class="text-sm">{{ releaseEventTitle(e) }}</b>
        <b v-else-if="e.kind === 'decision.recorded'" class="text-sm">Decision</b>
        <b v-else class="text-sm"><LocalText :text="e.summary || e.kind" /></b>
        <span v-if="e.issueIID" class="ctx">#{{ e.issueIID }}</span>
        <span v-else-if="e.mergeRequestIID" class="ctx">!{{ e.mergeRequestIID }}</span>
        <time :datetime="e.at" :title="fullTime(e.at)">{{ clockTime(e.at, now) }}</time>
        <Badge v-if="e.kind === 'run.started' && taskRunning" tone="progress" dot pulse>live</Badge>
      </div>

      <!-- run.finished -->
      <div v-if="e.kind === 'run.finished'" class="compact rounded-(--radius) text-sm">
        <Badge :tone="runResultTone(e.data.result)">{{ e.data.result || 'done' }}</Badge>
        <span v-if="e.data.runSummary"><Markdown mode="inline" :text="e.data.runSummary" /></span>
        <span class="muted">
          <template v-if="e.data.costUSD">{{ cost(e.data.costUSD) }}</template>
          <template v-if="e.data.durationSec != null">
            · {{ duration(e.data.durationSec * 1000) }}
          </template>
        </span>
        <RouterLink v-if="taskLink(e)" class="t text-xs" :to="taskLink(e)!">task</RouterLink>
      </div>

      <!-- run.started -->
      <div v-else-if="e.kind === 'run.started'" class="compact rounded-(--radius) text-sm">
        <Badge tone="progress">started</Badge>
        <span v-if="e.data.request != null">request {{ e.data.request }}</span>
        <RouterLink v-if="taskLink(e)" class="t text-xs" :to="taskLink(e)!">Open live</RouterLink>
      </div>

      <!-- push -->
      <div v-else-if="e.kind === 'push'" class="compact rounded-(--radius) text-sm">
        <Badge tone="info">push</Badge>
        <code class="mono">{{ shortSHA(e.data.sha) }}</code>
        <span v-if="e.data.branch" class="muted">{{ e.data.branch }}</span>
      </div>

      <!-- checkpoint: one no call carries (budget stop, lost pod) -->
      <div v-else-if="e.kind === 'checkpoint'" class="compact rounded-(--radius) text-sm">
        <Badge tone="warning">{{ e.data.reason || 'checkpoint' }}</Badge>
        <code class="mono">{{ shortSHA(e.data.sha) }}</code>
        <span class="muted">
          <template v-if="e.data.run">run {{ e.data.run }}</template>
          <template v-if="e.data.step"> step {{ e.data.step }}</template>
          · +{{ e.data.added ?? 0 }}/−{{ e.data.deleted ?? 0 }}
        </span>
        <RouterLink v-if="taskLink(e)" class="t text-xs" :to="taskLink(e)!">task</RouterLink>
      </div>

      <!-- ci -->
      <div v-else-if="e.kind === 'ci'" class="compact rounded-(--radius) text-sm">
        <Badge :tone="ciTone(e.data.state as CIState | undefined)">
          {{ e.data.state ? (ciLabel[e.data.state as CIState] ?? e.data.state) : 'CI' }}
        </Badge>
        <span v-if="e.data.failedJobs?.length" class="jobs">
          <Badge v-for="j in e.data.failedJobs" :key="j" tone="danger">{{ j }}</Badge>
        </span>
        <Badge v-if="e.data.round" tone="progress">fix round {{ e.data.round }}</Badge>
        <ExtLink v-if="e.data.pipelineURL" :href="e.data.pipelineURL" class="t text-xs">
          pipeline{{ e.data.pipelineID ? ` #${e.data.pipelineID}` : '' }}
        </ExtLink>
      </div>

      <!-- ci.started: a new pipeline, also one a rebase started -->
      <div v-else-if="e.kind === 'ci.started'" class="compact rounded-(--radius) text-sm">
        <Badge tone="progress">CI started</Badge>
        <code v-if="e.data.sha" class="mono">{{ shortSHA(e.data.sha) }}</code>
        <span v-if="e.data.pipelineID" class="muted">pipeline #{{ e.data.pipelineID }}</span>
      </div>

      <!-- review -->
      <div v-else-if="e.kind === 'review'" class="card">
        <div class="line">
          <Badge :tone="(e.data.blocking ?? 0) > 0 ? 'danger' : 'success'">
            {{ e.data.blocking ?? 0 }} {{ plural(e.data.blocking ?? 0, 'blocker') }}
          </Badge>
          <Badge v-if="e.data.reviewErrors" tone="warning">{{ e.data.reviewErrors }} errors</Badge>
        </div>
      </div>

      <!-- needs -->
      <div v-else-if="e.kind === 'needs'" class="card warn">
        <p><Markdown mode="inline" :text="e.data.message || e.data.reason || e.summary" /></p>
        <UButton
          v-if="taskLink(e)"
          color="neutral"
          variant="outline"
          size="sm"
          class="min-h-11 tablet:min-h-0"
          :to="taskLink(e)!"
          label="Open task"
        />
      </div>

      <!-- merged / closed / item.skipped -->
      <div v-else-if="e.kind === 'merged' || e.kind === 'closed' || e.kind === 'item.skipped'" class="compact rounded-(--radius) text-sm">
        <Badge :tone="e.kind === 'merged' ? 'success' : 'muted'">{{ e.kind === 'item.skipped' ? 'skipped' : e.kind }}</Badge>
        <ExtLink v-if="e.data.mergeRequestURL" :href="e.data.mergeRequestURL" class="t text-xs">MR</ExtLink>
      </div>

      <!-- autopilot -->
      <div v-else-if="e.kind === 'autopilot'" class="compact rounded-(--radius) text-sm">
        <Badge tone="progress">{{ e.data.phase || 'autopilot' }}</Badge>
        <span v-if="e.data.reason" class="muted"><Markdown mode="inline" :text="e.data.reason" /></span>
      </div>

      <!-- proposal -->
      <div v-else-if="e.kind === 'proposal'" class="card pilot">
        <Markdown v-if="e.data.body" :text="e.data.body" />
        <p v-else><LocalText :text="e.summary" /></p>
        <div v-if="e.data.proposalState === 'open' || !e.data.proposalState" class="mt-2.5 flex flex-wrap gap-1.5">
          <UButton
            color="neutral"
            variant="solid"
            size="sm"
            :disabled="!canSteer || posting"
            :label="`yes P${e.data.proposalID}`"
            @click="decide(true)"
          />
          <UButton
            color="neutral"
            variant="outline"
            size="sm"
            :disabled="!canSteer || posting"
            :label="`no P${e.data.proposalID}`"
            @click="decide(false)"
          />
        </div>
        <p v-if="sendError" class="mt-1.5 text-meta text-(--tone-danger-fg)">{{ sendError }}</p>
      </div>

      <!-- retrospective: links to the milestone's Retrospective tab -->
      <div v-else-if="e.kind === 'retrospective'" class="compact rounded-(--radius) text-sm">
        <Badge tone="info">retrospective</Badge>
        <RouterLink v-if="e.milestoneIID" :to="retroTo(e)">Open the retrospective</RouterLink>
        <span v-if="e.data.followUps" class="muted">
          {{ e.data.followUps }} {{ plural(e.data.followUps, 'follow-up') }}
        </span>
      </div>

      <!-- release.decided / started / ended: why and reason are untrusted, as text -->
      <div v-else-if="isRelease" class="compact rounded-(--radius) text-sm">
        <Badge v-if="e.kind === 'release.decided'" tone="neutral">decided</Badge>
        <Badge v-else-if="e.kind === 'release.started'" tone="progress">
          started{{ (e.data.attempt ?? 0) > 1 ? ` · attempt ${e.data.attempt}` : '' }}
        </Badge>
        <Badge v-else-if="releaseBadge" :tone="releaseBadge.tone">{{ releaseBadge.label }}</Badge>
        <span v-if="releaseEventText(e)" class="why"><Markdown mode="inline" :text="releaseEventText(e)" /></span>
        <code v-if="e.kind === 'release.started' && e.data.releasedSHA" class="mono">
          {{ shortSHA(e.data.releasedSHA) }}
        </code>
        <span v-if="e.kind === 'release.started' && releaseEventIssues(e)" class="muted">
          contains {{ releaseEventIssues(e) }}
        </span>
        <ExtLink v-if="e.kind === 'release.started' && e.data.pipelineURL" :href="e.data.pipelineURL" class="t text-xs">
          pipeline{{ e.data.pipelineID ? ` #${e.data.pipelineID}` : '' }}
        </ExtLink>
        <ExtLink v-if="e.kind === 'release.ended' && e.data.releaseURL" :href="e.data.releaseURL" class="t text-xs">
          release{{ e.data.version ? ` ${e.data.version}` : '' }}
        </ExtLink>
      </div>

      <!-- prompt.posted: one line, no buttons: "Q12 asked: …", the prompt's
           state while status has it, and a link to its card (D528-P2) -->
      <div v-else-if="e.kind === 'prompt.posted' && e.data.promptID" class="compact rounded-(--radius) text-sm" data-prompt-row>
        <RouterLink :to="promptTo(e)" class="inline-flex min-h-11 shrink-0 items-center whitespace-nowrap tablet:min-h-0">{{ e.data.promptID }} asked:</RouterLink>
        <span class="min-w-0 flex-1 truncate"><Markdown mode="inline" :text="question" /></span>
        <Badge v-if="prompt" :tone="promptStatus(prompt).tone">{{ shortStatus(prompt) }}</Badge>
      </div>

      <!-- prompt.answered, prompt.closed: one line -->
      <div v-else-if="isPrompt" class="compact rounded-(--radius) text-sm">
        <span><LocalText :text="e.kind === 'prompt.answered' ? promptAnsweredSummary(e, promptOfAnswer(e, prompts)) : e.summary" /></span>
      </div>

      <!-- decision.recorded (R5 of "Desk: the Cockpit newest first by issue") -->
      <CockpitDecision v-else-if="e.kind === 'decision.recorded'" :event="e" />

      <!-- lesson.*: the title is the headline above -->
      <div v-else-if="lessonBadge" class="compact rounded-(--radius) text-sm">
        <Badge :tone="lessonBadge.tone">{{ lessonBadge.label }}</Badge>
        <span v-if="e.data.reason"><LocalText :text="e.data.reason" /></span>
        <ExtLink v-if="e.data.issueURL" :href="e.data.issueURL" class="t text-xs">issue</ExtLink>
      </div>

      <!-- Desk chat -->
      <div v-else-if="e.kind === 'chat.user' || e.kind === 'chat.agent'" class="card">
        <div class="line">
          <b>{{ e.data.authorName || e.actor || (e.data.role === 'agent' ? 'agent' : 'user') }}</b>
          <Badge tone="muted">{{ e.data.role || (e.kind === 'chat.agent' ? 'agent' : 'user') }}</Badge>
          <Badge v-if="e.data.kind && e.data.kind !== 'message'" tone="info">{{ e.data.kind }}</Badge>
          <Badge v-if="e.data.state" tone="progress">{{ e.data.state }}</Badge>
        </div>
        <Markdown v-if="e.data.body" :text="e.data.body" />
        <p v-else-if="e.redacted" class="muted">message hidden</p>
        <RouterLink v-if="taskLink(e)" class="t chat-link text-xs" :to="taskLink(e)!">Open chat</RouterLink>
      </div>

      <div v-else class="compact rounded-(--radius) text-sm">
        <span><LocalText :text="e.summary" /></span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ev {
  display: grid;
  grid-template-columns: 34px minmax(0, 1fr);
  gap: 10px;
  margin-bottom: 14px;
}
/* The card an #event-<id> link opened (cockpitEventLink.ts): a primary ring
   that fades out over about 2 s; static with reduced motion. */
.ev.event-highlight {
  outline: 2px solid var(--primary);
  outline-offset: 4px;
  animation: event-highlight 2s ease-out forwards;
}
@keyframes event-highlight {
  0%,
  60% {
    outline-color: var(--primary);
  }
  100% {
    outline-color: transparent;
  }
}
@media (prefers-reduced-motion: reduce) {
  .ev.event-highlight {
    animation: none;
  }
}
.av {
  width: 30px;
  height: 30px;
  display: grid;
  place-items: center;
  font-weight: 600;
  background: var(--surface-3);
  color: var(--text-2);
}
.meta {
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
  color: var(--text-3);
  margin-bottom: 4px;
}
.meta b {
  color: var(--text);
  font-weight: 600;
}
.ctx {
  color: var(--text-2);
}
.compact {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 8px 12px;
  background: var(--surface);
  border: 1px solid var(--border);
}
/* The global .card, with its padding. */
.card {
  padding: 12px 14px;
}
.card.pilot {
  background: var(--pilot-bg);
  border-color: var(--pilot-border);
}
.card.warn,
.ev.warn .card {
  background: var(--tone-warning-bg);
  border-color: color-mix(in srgb, var(--tone-warning-fg) 25%, var(--border));
}
.card p {
  margin: 0 0 8px;
}
.line {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.why {
  min-width: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
.jobs {
  display: inline-flex;
  gap: 4px;
  flex-wrap: wrap;
}
.t {
  margin-left: auto;
}
.chat-link {
  display: inline-block;
  margin: 8px 0 0;
  margin-left: 0;
}
</style>

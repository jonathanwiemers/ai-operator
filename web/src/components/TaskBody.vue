<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import Markdown from './Markdown.vue'
import { computed } from 'vue'
import { hasFeature } from '../api'
import { ciLabel, ciTone, cost, deferringEngine, shortSHA } from '../format'
import { deferralTail } from '../gitlabLimit'
import { useNow } from '../live'
import { queueDone } from '../milestoneQueue'
import { useRoute } from 'vue-router'
import { promptKey, promptOpen, taskPrompts } from '../promptCard'
import { activityText, restartsText, runInProgress, stepAgeText, taskStatus, taskStep } from '../taskHealth'
import { toneText } from '../badgeTone'
import { pageHeaderUi } from '../pageHeader'
import { tabQuery, taskTabFromRoute, taskTabs, type TaskTab } from '../streamTabs'
import DataList, { type DataListColumn } from '../ui/DataList.vue'
import RouteTabs from '../ui/RouteTabs.vue'
import SwipeTabs from '../ui/SwipeTabs.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import Badge from './Badge.vue'
import HeaderActions from './HeaderActions.vue'
import CostChip from './CostChip.vue'
import { companionRef } from '../companion'
import CompanionChip from './CompanionChip.vue'
import ExtLink from './ExtLink.vue'
import RelTime from './RelTime.vue'
import LocalText from './LocalText.vue'
import StatTile from './StatTile.vue'
import Truncated from '../ui/Truncated.vue'
import LiveTranscript from './LiveTranscript.vue'
import Conversation from './Conversation.vue'
import PromptCard from './PromptCard.vue'
import TaskCalls from './TaskCalls.vue'
import TaskLogs from './TaskLogs.vue'
import RestartRun from './RestartRun.vue'
import type { TaskResponse } from '../types'
import { announceChange } from '../ui/useAnnounce'

// What the Task page holds below its title: stage and links, then tabs by
// ?tab= (R10, decision 11) and the task's banners below them (Decision 4 of
// "Desk: one header and one row of tabs"): Overview (the stat tiles, the
// last run's summary, prompts, the GitLab conversation, review, CI, plan,
// autopilot, then pod and conditions; ?tab=details, the old Details
// tab, and ?tab=chat, the removed Chat tab, open it), Live, Logs (owners)
// and Calls. Only the active tab is mounted, so the live transcript polls
// only while shown (D318-P1). The Task page and the issue page (with a
// live task) both render it from the task they loaded.
// page: on the Task page, where the header has the title; the issue page
// shows the header without it, under its own.
const props = defineProps<{ namespace: string; name: string; task: string; data: TaskResponse; page?: boolean }>()

const t = computed(() => props.data.task)
const project = computed(() => props.data.project)
const run = computed(() => t.value.status.run ?? {})
const issueURL = (iid: number) => `${project.value?.gitlab.webURL}/-/issues/${iid}`

const autopilotItems = computed(() => t.value.status.autopilot?.items ?? [])

// Conditions whose True state is the bad one. An Unknown one is neutral:
// the muted badge's text misses the 4.5:1 contrast of WCAG AA.
const negativeConditions = new Set(['Blocked'])
const conditionTone = (type: string, status: string) => {
  if (status !== 'True' && status !== 'False') return 'neutral'
  return (status === 'True') !== negativeConditions.has(type) ? 'success' : 'danger'
}

// Layout classes used more than once. Two sections side by side from the
// desktop width, stacked below it; a grid item's min-w-0 keeps a long value
// from widening the page.
const cols = 'grid gap-4 desktop:grid-cols-2'
// A section's heading: an h2 on the Task page, an h3 inside the issue
// page's Task section; the .h3 look either way.
const sec = computed(() => (props.page ? 'h2' : 'h3'))
const h3 = 'h3 mb-2.5'
// A definition grid (no preflight: m-0 and ms-0 drop the browser margins of
// dl and dd): label above value on a phone, side by side from the
// tablet width. The phone's one column is minmax(0, 1fr), so a nowrap value
// (the kubectl command) scrolls inside its own box instead of widening it.
const dl = 'm-0 grid grid-cols-[minmax(0,1fr)] items-center gap-x-4.5 tablet:grid-cols-[max-content_minmax(0,1fr)] tablet:gap-y-2.5'
const dt = 'text-meta text-(--text-3)'
const dd = 'ms-0 mb-2.5 min-w-0 break-words last:mb-0 tablet:mb-0'
const chip = 'mr-1.5 mb-1 inline-block rounded-(--radius-sm) bg-(--surface-2) px-1.5 py-px'

const planColumns: DataListColumn[] = [
  { key: 'iid', label: 'Issue' },
  { key: 'title', label: 'Title' },
  { key: 'dependsOn', label: 'Depends on' },
]
const conditionColumns: DataListColumn[] = [
  { key: 'type', label: 'Condition' },
  { key: 'status', label: 'State' },
]

const resultTone = (r: string | undefined) =>
  r === 'Succeeded' ? 'success' : r === 'NeedsInput' || r === 'Deferred' ? 'warning' : r === 'Failed' ? 'danger' : 'muted'

const prompts = computed(() => taskPrompts(props.data.prompts))

// The tabs this task has content for: Overview always, Live with
// transcript access, Calls with the history database (the calls endpoint
// answers 404 without it), Logs for the task's owners. There is no Chat
// tab: the pilot in the milestone's Cockpit is the only chat (R18).
const route = useRoute()
const tabs = computed(() => {
  const has: Record<TaskTab, boolean> = {
    overview: true,
    live: !!props.data.permissions?.transcript,
    logs: !!props.data.permissions?.logs,
    calls: hasFeature('history'),
  }
  return taskTabs.filter((x) => has[x.id])
})
const tab = computed(() => taskTabFromRoute(route.query.tab, route.hash, tabs.value))
const tabTo = (id: TaskTab) => ({ query: tabQuery(route.query, id, taskTabs) })
// Questions waiting for an answer put their count on Overview.
const badges = computed(() => ({ overview: prompts.value.filter(promptOpen).length }))
// The stat tiles keep Overview from being empty; the summary's empty state
// shows only where no other run content (questions, review, plan,
// autopilot) follows it.
const noSummary = computed(
  () => !prompts.value.length && t.value.type !== 'Implement' && !t.value.status.plan?.length && !t.value.status.autopilot,
)

// The header (decision 4, D627-P1): one status, then the run's step with
// its age, restarts only when there were any, and Stalled (R8).
const heading = computed(() => {
  const v = t.value
  if (v.issue) return v.issue.title || `Issue #${v.issue.iid}`
  return `Plan: ${v.milestone?.title ?? v.name}`
})
const status = computed(() => taskStatus(t.value))
// A change of the status on the open task is announced (useAnnounce.ts).
announceChange(() => ({ key: `${props.namespace}/${props.name}/${props.task}`, text: `Task now ${status.value.label}` }))
const health = computed(() => props.data.health)
const step = computed(() => taskStep(run.value, health.value))
const restarts = computed(() => restartsText(health.value))
const now = useNow()
const stepAge = computed(() => stepAgeText(step.value.since, now.value))
const activity = computed(() => activityText(health.value?.activity, now.value))
const canRestart = computed(() => !!props.data.permissions?.restart)
// The links out: the merge request first, then the issue and the pipeline.
const actions = computed(() => [
  ...(run.value.mergeRequestURL ? [{ label: `Merge request !${run.value.mergeRequestIID}`, href: run.value.mergeRequestURL }] : []),
  ...(t.value.issue ? [{ label: 'Issue', href: t.value.issue.webURL || issueURL(t.value.issue.iid) }] : []),
  ...(t.value.status.ci?.pipelineURL ? [{ label: 'Pipeline', href: t.value.status.ci.pipelineURL }] : []),
])
</script>

<template>
  <!-- The header (decision 4, D627-P1): the one status as eyebrow, the
       title on the Task page (the issue page has its own), the meta line
       and the actions. The meta line (data-status-line): step and its age,
       last result, last activity, restarts when there were any, then the
       chips. It wraps on a phone and never scrolls; a long step is clamped
       and opens on tap. Below it what the agent does right now
       (data-activity): the command is agent text, shown as text only. -->
  <UPageHeader :ui="pageHeaderUi" data-task-head>
    <template #headline>
      <span :class="toneText[status.tone]" data-task-status>{{ status.label }}</span>
    </template>
    <template v-if="page" #title>
      <span v-if="t.issue" class="me-2 font-mono font-normal text-(--text-3)">#{{ t.issue.iid }}</span>{{ heading }}
    </template>
    <template #description>
      <div data-status-line class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
        <template v-if="step.text">
          <Truncated class="max-w-full min-w-0 font-[550] text-(--text)" :text="step.text" />
          <span v-if="stepAge">for {{ stepAge }}</span>
          <span aria-hidden="true" class="text-(--text-3)">·</span>
        </template>
        <span :class="toneText[resultTone(run.lastResult)]">{{ run.lastResult ? `last run ${run.lastResult}` : 'no run yet' }}</span>
        <template v-if="run.lastActivityTime">
          <span aria-hidden="true" class="text-(--text-3)">·</span>
          <span>active <RelTime :time="run.lastActivityTime" /></span>
        </template>
        <template v-if="restarts">
          <span aria-hidden="true" class="text-(--text-3)">·</span>
          <span class="min-w-0 break-words text-(--tone-warning-fg)" data-restarts>{{ restarts }}</span>
        </template>
        <template v-if="t.autopilot">
          <span aria-hidden="true" class="text-(--text-3)">·</span>
          <span>autopilot</span>
        </template>
        <Badge v-if="health?.stalled" tone="danger" :title="health.stalledMessage || undefined">
          Stalled<template v-if="health.stalledReason"> · <LocalText :text="health.stalledReason" /></template>
        </Badge>
        <CostChip :cost="data.cost" />
        <CompanionChip v-for="c in t.companions ?? []" :key="companionRef(c)" :companion="c" :named="(t.companions?.length ?? 0) > 1 || !c.mrIID" />
      </div>
      <div v-if="activity" class="mt-1 flex min-w-0 flex-wrap items-baseline gap-x-2" data-activity>
        <Truncated v-if="activity.command" class="mono max-w-full min-w-0 wrap-anywhere text-(--text)" :lines="2" :text="activity.command" />
        <span>{{ activity.text }}</span>
      </div>
    </template>
    <!-- Restart run (owners) is the secondary action beside the merge
         request; the other links out are in ⋯. -->
    <template #links>
      <HeaderActions :actions="actions" :shown="canRestart ? 1 : 2">
        <RestartRun v-if="canRestart" :namespace="namespace" :name="name" :task="task" :running="runInProgress(run)" :activity="health?.activity?.since ? activity : null" :cpu="run.activity?.cpuSeconds" />
      </HeaderActions>
    </template>
  </UPageHeader>

  <RouteTabs class="mt-2 w-fit" :tabs="tabs" :active="tab" :to="tabTo" :badges="badges" label="Task" />

  <!-- The task's banners, below the tabs (Decision 4). -->
  <UAlert v-if="t.runPending && run.deferredUntil && run.blockReason === 'gitlab'" :color="alertColor('warning')" variant="subtle" class="mt-3" data-task-alert data-gitlab-deferral title="Rate limited by GitLab" :ui="{ description: 'opacity-100' }">
    <template #description>
      The run starts again <RelTime :time="run.deferredUntil" /> {{ deferralTail(run, now) }}
    </template>
  </UAlert>
  <UAlert v-else-if="t.runPending && run.deferredUntil" :color="alertColor('warning')" variant="subtle" class="mt-3" data-task-alert title="Waiting for a usage limit">
    <template #description>
      {{ deferringEngine(run) ?? 'The engine' }} hit its limit; the run starts again
      <RelTime :time="run.deferredUntil" /> (deferred {{ run.deferrals ?? 1 }}×).
    </template>
  </UAlert>
  <UAlert v-if="t.status.phase === 'Blocked'" :color="alertColor('danger')" variant="subtle" class="mt-3" data-task-alert title="Blocked">
    <template #description><Markdown mode="inline" :text="t.status.message || 'The task hit a safety limit and needs a human.'" /></template>
  </UAlert>
  <UAlert v-else-if="t.status.message" :color="alertColor('info')" variant="subtle" class="mt-3" data-task-alert>
    <template #description><Markdown mode="inline" :text="t.status.message" /></template>
  </UAlert>
  <UAlert v-if="t.status.agentTermination?.reason === 'OOMKilled'" :color="alertColor('warning')" variant="subtle" class="mt-3" data-task-alert title="Out of memory">
    <template #description>
      The agent container was killed <RelTime :time="t.status.agentTermination.finishedAt" /> at a memory limit of
      {{ t.status.agentTermination.memoryLimit || 'unknown' }}<template v-if="t.status.agentMemoryLimit">;
        it now runs with {{ t.status.agentMemoryLimit }}</template
      >.
    </template>
  </UAlert>

  <!-- The tabs swipe on a touch screen. The surface's flex column inside
       the page's block scroller keeps the .section spacing: nothing in it
       has a bottom margin, and a first child's top margin lands as before. -->
  <SwipeTabs :tabs="tabs" :active="tab" :to="tabTo">
    <template v-if="tab === 'overview'">
      <!-- Phase, current step, last result and last activity are the
           header's status line; the other facts are here. -->
      <div class="stat-tiles section" data-task-figures>
        <StatTile label="Runs" :value="run.runCount ?? 0" :sub="t.runPending ? '+ 1 requested' : undefined" />
        <StatTile label="Model spend" :value="cost(run.costUSD)" />
        <!-- A long branch is clamped to one line and opens on tap. -->
        <StatTile v-if="t.type === 'Implement'" label="Branch">
          <Truncated class="mono text-base" :text="run.branch || '—'" />
        </StatTile>
        <StatTile v-if="t.type === 'Implement'" label="Last push">
          <span class="mono">{{ shortSHA(run.pushedSHA) }}</span>
          <template v-if="run.pushedAt" #sub><RelTime :time="run.pushedAt" /></template>
        </StatTile>
      </div>

      <section v-if="run.summary" class="section">
        <component :is="sec" :class="h3">Summary of the last run</component>
        <Markdown class="card px-4 py-3.5" :text="run.summary" />
      </section>
      <UEmpty v-else-if="noSummary" icon="i-lucide-file-text" title="No run has left a summary yet." size="sm" class="section" />

      <section v-if="prompts.length" class="section">
        <component :is="sec" :class="h3">Questions from the agent</component>
        <div class="mb-3 grid gap-2.5">
          <PromptCard v-for="p in prompts" :key="promptKey(p)" :namespace="namespace" :name="name" :prompt="p" />
        </div>
      </section>

      <!-- The GitLab conversation, once on the removed Chat tab (R18 of
           "Desk: the Cockpit"): the pilot is the only Desk chat. -->
      <section v-if="data.permissions?.gitlab" class="section">
        <component :is="sec" :class="h3">Conversation</component>
        <Conversation
          :namespace="namespace"
          :name="name"
          :task="task"
          :steer="!!data.permissions?.steer"
          :stamp="`${run.observedRunRequest ?? ''}|${run.activeRunRequest ?? ''}|${run.mergeRequestIID ?? ''}|${t.status.ci?.state ?? ''}|${t.status.autopilot?.phase ?? ''}`"
        />
      </section>

      <div v-if="t.type === 'Implement'" :class="['section', cols]">
        <section class="min-w-0">
          <component :is="sec" :class="h3">Review</component>
          <dl :class="['card px-4 py-3.5', dl]">
            <dt :class="dt">Blocking findings</dt>
            <dd :class="dd">
              <Badge :tone="(run.blockingFindings ?? 0) > 0 ? 'danger' : 'success'">{{ run.blockingFindings ?? 0 }}</Badge>
            </dd>
            <dt :class="dt">Failed reviewers</dt>
            <dd :class="dd">
              <Badge :tone="(run.reviewErrors ?? 0) > 0 ? 'warning' : 'success'">{{ run.reviewErrors ?? 0 }}</Badge>
            </dd>
            <dt :class="dt">Reviewed commit</dt>
            <dd :class="dd">
              <span class="mono">{{ shortSHA(run.reviewedSHA) }}</span>
              <span v-if="run.reviewedSHA && run.pushedSHA && run.reviewedSHA !== run.pushedSHA" class="faint">
                (later commits were not reviewed)
              </span>
            </dd>
          </dl>
        </section>
        <section class="min-w-0">
          <component :is="sec" :class="h3">CI</component>
          <dl v-if="t.status.ci" :class="['card px-4 py-3.5', dl]">
            <dt :class="dt">Pipeline</dt>
            <dd :class="dd">
              <Badge :tone="ciTone(t.status.ci.state)">{{ ciLabel[t.status.ci.state] }}</Badge>
              <ExtLink v-if="t.status.ci.pipelineURL" :href="t.status.ci.pipelineURL" class="ml-2">
                #{{ t.status.ci.pipelineID }}
              </ExtLink>
              <Badge v-if="t.ciGreenSinceHold" tone="success" class="ml-2" data-ci-green-since-hold>CI green since the hold</Badge>
            </dd>
            <dt :class="dt">Commit</dt>
            <dd :class="[dd, 'mono']">{{ shortSHA(t.status.ci.sha) }}</dd>
            <dt :class="dt">Fix rounds</dt>
            <dd :class="dd">{{ run.ciRound ?? 0 }}<span v-if="t.status.ci.retried" class="faint"> · failed jobs retried</span></dd>
            <template v-if="t.status.ci.failedJobs?.length">
              <dt :class="dt">Failed jobs</dt>
              <dd :class="dd">
                <code v-for="j in t.status.ci.failedJobs" :key="j" :class="chip">{{ j }}</code>
              </dd>
            </template>
          </dl>
          <UEmpty v-else icon="i-lucide-git-pull-request" title="No pipeline followed yet." size="sm" />
        </section>
      </div>

      <section v-if="t.status.plan?.length" class="section">
        <component :is="sec" :class="h3">Plan</component>
        <div class="card">
          <DataList :columns="planColumns" :rows="t.status.plan" :row-key="(pi) => pi.key">
            <template #cell-iid="{ row: pi }"><ExtLink :href="issueURL(pi.iid)">#{{ pi.iid }}</ExtLink></template>
            <template #cell-dependsOn="{ row: pi }">
              <span v-if="!pi.dependsOn?.length" class="faint">—</span>
              <span v-for="d in pi.dependsOn" :key="d" :class="chip">#{{ d }}</span>
            </template>
          </DataList>
        </div>
      </section>

      <section v-if="t.status.autopilot" class="section">
        <div class="row section-head">
          <component :is="sec" class="h3">Autopilot</component>
          <Badge :tone="t.status.autopilot.phase === 'Paused' ? 'neutral' : 'progress'">{{ t.status.autopilot.phase }}</Badge>
          <span v-if="autopilotItems.length" class="faint">{{ queueDone(autopilotItems) }} / {{ autopilotItems.length }} done</span>
          <span class="grow" />
          <RouterLink
            v-if="t.milestone"
            :to="{ name: 'stream-milestone', params: { namespace, name, iid: String(t.milestone.iid) } }"
          >
            Queue in the milestone stream
          </RouterLink>
          <ExtLink v-if="t.status.autopilot.trackingIssueIID" :href="issueURL(t.status.autopilot.trackingIssueIID)">
            Tracking issue #{{ t.status.autopilot.trackingIssueIID }}
          </ExtLink>
        </div>
        <UAlert v-if="t.status.autopilot.pausedReason" :color="alertColor('warning')" variant="subtle" class="mt-3">
          <template #description>
            <Markdown mode="inline" :text="t.status.autopilot.pausedReason" />
            <template v-if="t.status.autopilot.pausedFor">(issue #{{ t.status.autopilot.pausedFor }})</template>
            <template v-if="t.status.autopilot.resumeWhenReady">
              It continues by itself once a later run of #{{ t.status.autopilot.pausedFor }} is reviewed and green.
            </template>
          </template>
        </UAlert>
      </section>

      <!-- The pod and its conditions close Overview (D673-P1). -->
      <div :class="['section', cols]">
        <section class="min-w-0">
          <component :is="sec" :class="h3">Pod</component>
          <dl :class="['card px-4 py-3.5', dl]">
            <dt :class="dt">Pod</dt>
            <dd :class="[dd, 'mono']">{{ t.status.podName || 'not running' }}</dd>
            <dt :class="dt">Workspace</dt>
            <dd :class="[dd, 'mono']">{{ t.status.workspaceClaimName || '—' }}</dd>
            <template v-if="t.status.agentTermination">
              <dt :class="dt">Agent container</dt>
              <dd :class="dd">
                last stopped <LocalText :text="t.status.agentTermination.reason" /> (exit {{ t.status.agentTermination.exitCode ?? '?' }}),
                {{ t.status.agentTermination.restarts ?? 0 }} restarts
              </dd>
            </template>
            <template v-if="t.status.podName">
              <dt :class="dt">Logs</dt>
              <dd :class="dd">
                <!-- Scrolls inside its own box; the page never does. -->
                <code class="block overflow-x-auto rounded-(--radius-sm) bg-(--surface-2) px-2 py-1.5 whitespace-nowrap"
                  >kubectl -n {{ t.namespace }} logs -f {{ t.status.podName }} -c runner</code
                >
              </dd>
            </template>
          </dl>
        </section>
        <section v-if="t.status.conditions?.length" class="min-w-0">
          <component :is="sec" :class="h3">Conditions</component>
          <div class="card">
            <DataList :columns="conditionColumns" :rows="t.status.conditions" :row-key="(c) => c.type">
              <template #cell-status="{ row: c }">
                <Badge :tone="conditionTone(c.type, c.status)">{{ c.reason || c.status }}</Badge>
                <div v-if="c.message" class="faint"><LocalText :text="c.message" /></div>
              </template>
            </DataList>
          </div>
        </section>
      </div>
    </template>

    <section v-else-if="tab === 'live'" id="live-transcript" class="section">
      <component :is="sec" :class="h3">Live</component>
      <LiveTranscript
        :namespace="namespace"
        :name="name"
        :task="task"
        :pod="t.status.podName"
        :run="String(run.activeRunRequest ?? '')"
      />
    </section>

    <TaskLogs v-else-if="tab === 'logs'" :namespace="namespace" :name="name" :task="task" />

    <TaskCalls v-else-if="tab === 'calls'" :namespace="namespace" :name="name" :task="task" :level="page ? 2 : 3" />
  </SwipeTabs>
</template>

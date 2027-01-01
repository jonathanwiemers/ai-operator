import type { AutopilotItem, Stage, Task } from '../../src/types'
import type { MilestoneIssueRow, MilestoneView, QueueItem, StateRun, WorkState } from '../../src/generated/views'
import { ago } from './clock'
import { checkoutMilestone } from './stream'
import { implementTask } from './task'

// A milestone with one issue in each state (desk-one-state.spec.ts): the word,
// the tone and the line every place shows at the fixtures' time.

const milestone = { iid: 12, title: 'Checkout without account' }
const taskOf = (iid: number) => `shop-${iid}-implement`

const running = (iid: number, run: Pick<StateRun, 'state'> & Partial<StateRun>): WorkState => ({
  state: run.state,
  runs: 1,
  run: { issueIID: iid, milestoneIID: 12, task: taskOf(iid), ...run },
})

interface Case {
  iid: number
  stage: Stage
  lane: QueueItem['lane']
  // column is the Board's.
  column: 'progress' | 'attention' | 'ci'
  work: WorkState
  word: string
  tone: 'progress' | 'danger' | 'neutral' | 'warning'
  line: string
  hold?: QueueItem['hold']
}

export const workCases: Case[] = [
  {
    iid: 301,
    stage: 'working',
    lane: 'running',
    column: 'progress',
    work: running(301, { state: 'working', since: ago(14), step: '3 run implementer', stepSince: ago(9), progressAt: ago(1 / 3) }),
    word: 'Working',
    tone: 'progress',
    line: 'For 14m · implementing · active 20s ago',
  },
  {
    iid: 302,
    stage: 'working',
    lane: 'running',
    column: 'progress',
    work: running(302, { state: 'slow', since: ago(12), command: true, progressAt: ago(12) }),
    word: 'Slow',
    tone: 'progress',
    line: 'One command for 12m · active 12m ago',
  },
  {
    iid: 303,
    stage: 'working',
    lane: 'running',
    column: 'progress',
    work: running(303, { state: 'overdue', since: ago(16), command: true, action: 'looks' }),
    word: 'Overdue',
    tone: 'danger',
    line: 'One command for 16m · the pilot looks at it',
  },
  {
    iid: 304,
    stage: 'ci',
    lane: 'running',
    column: 'ci',
    work: { state: 'waiting', wait: { kind: 'ci', issueIID: 304, milestoneIID: 12, since: ago(8) } },
    word: 'In CI',
    tone: 'progress',
    line: 'For 8m',
  },
  {
    iid: 305,
    stage: 'waiting',
    lane: 'held',
    column: 'progress',
    work: { state: 'waiting', wait: { kind: 'hold', issueIID: 305, milestoneIID: 12, since: ago(30) } },
    word: 'Waiting',
    tone: 'neutral',
    line: 'Held for 30m',
    hold: { kind: 'depFailed', reason: 'An owner looks at the plan first.', since: ago(30) },
  },
  {
    // The autopilot holds it for the failure, and the pilot handles it.
    iid: 306,
    stage: 'failed',
    lane: 'held',
    column: 'progress',
    work: { state: 'failed', failed: { kind: 'run', since: ago(20) } },
    word: 'Failed',
    tone: 'danger',
    line: 'The last run failed 20m ago',
    hold: { kind: 'runFailed', reason: 'The run failed twice.', since: ago(20) },
  },
  {
    // Still held, but the cause is fixed: only its pipeline runs.
    iid: 311,
    stage: 'ci',
    lane: 'held',
    column: 'ci',
    work: {
      state: 'waiting',
      wait: { kind: 'ci', issueIID: 311, milestoneIID: 12, since: ago(4), started: true, done: 9, total: 12 },
      held: { kind: 'ciRed', reason: 'CI failed 3 times', since: ago(60), fixedAt: ago(4) },
    },
    word: 'In CI',
    tone: 'progress',
    line: 'Fixed, 9 of 12 jobs done. Merges by itself when green. Was held for 56m: CI failed 3 times',
    hold: { kind: 'ciRed', reason: 'CI failed 3 times', since: ago(60) },
  },
  {
    iid: 307,
    stage: 'failed',
    lane: 'held',
    column: 'attention',
    work: { state: 'needsYou', needs: { count: 1, issueIID: 307, milestoneIID: 12, since: ago(45) } },
    word: 'Needs you',
    tone: 'warning',
    line: '1 item in the Inbox for 45m',
    hold: { kind: 'needsInput', reason: 'Which currency does the refund use?', since: ago(45) },
  },
]

// The rows without a line: one merged and one that has not started.
export const quiet = [308, 309]

// Its first run waits for a limit: the Waiting lane says that, not "for a free slot".
export const limited = { iid: 310, line: /^Usage limit until \d/, work: { state: 'waiting', wait: { kind: 'usageLimit', issueIID: 310, milestoneIID: 12, until: ago(-60) } } satisfies WorkState }

const title = (iid: number) => `Guest checkout, part ${iid}: keep the cart, the address and the voucher after a sign-in on another device`

const row = (c: Case): MilestoneIssueRow => ({ iid: c.iid, title: title(c.iid), state: 'active', task: taskOf(c.iid), work: c.work })
const item = (c: Case): QueueItem => ({ iid: c.iid, title: title(c.iid), state: 'Active', lane: c.lane, task: taskOf(c.iid), hold: c.hold, work: c.work })
const spec = (c: Case): AutopilotItem => ({ iid: c.iid, state: 'Active', hold: c.hold })
const task = (c: Case): Task => ({
  ...implementTask(c.iid, title(c.iid), milestone, c.stage, {
    phase: c.lane === 'running' && c.stage === 'working' ? 'Running' : 'Idle',
    run: c.stage === 'working' ? { activeRunRequest: 1, observedRunRequest: 0, currentStep: '3 run implementer', currentStepSince: ago(9) } : {},
  }),
  work: c.work,
})

const queue = (items: QueueItem[], m: MilestoneView): MilestoneView['autopilot'] => ({ ...m.autopilot!, running: items.filter((i) => i.lane === 'running').length, items })

export const workMilestone: MilestoneView = {
  ...checkoutMilestone,
  working: [],
  issues: [...workCases.map(row), { iid: 308, title: title(308), state: 'merged', mergedAt: ago(90) }, { iid: 309, title: title(309), state: 'planned' }],
  autopilot: queue(
    [
      ...workCases.map(item),
      { iid: 308, title: title(308), state: 'Merged', lane: 'done' },
      { iid: 309, title: title(309), state: 'Pending', lane: 'waiting', waitingFor: [301] },
      { iid: limited.iid, title: title(limited.iid), state: 'Pending', lane: 'waiting', task: taskOf(limited.iid), work: limited.work },
    ],
    checkoutMilestone,
  ),
  spec: { ...checkoutMilestone.spec, status: { ...checkoutMilestone.spec.status, autopilot: { ...checkoutMilestone.spec.status.autopilot!, items: workCases.map(spec) } } },
  tasks: workCases.map(task),
}

// Paused only since its one running issue is held, whose fix is in CI: nobody is needed.
const fixed = workCases.find((c) => c.work.held)!
const ofFixed = [308, 309, fixed.iid]
export const fixedMilestone: MilestoneView = {
  ...workMilestone,
  state: 'paused',
  work: { ...fixed.work, wait: { ...fixed.work.wait!, nextIID: 309 } },
  issues: workMilestone.issues.filter((i) => ofFixed.includes(i.iid)),
  autopilot: {
    ...queue(workMilestone.autopilot!.items.filter((i) => ofFixed.includes(i.iid)), workMilestone)!,
    phase: 'Paused', pauseKind: 'stuck', pausedReason: 'Every running issue is held',
    holds: [{ iid: fixed.iid, title: title(fixed.iid), kind: 'ciRed', reason: fixed.hold!.reason, since: ago(60), exits: [] }],
  },
  tasks: [task(fixed)],
}

// 20 merged issues and one at work (A7).
export const quietMilestone: MilestoneView = {
  ...workMilestone,
  issues: [
    ...Array.from({ length: 20 }, (_, i): MilestoneIssueRow => ({ iid: 400 + i, title: `Merged part ${i + 1}`, state: 'merged', mergedAt: ago(200 + i) })),
    row(workCases[0]!),
  ],
  autopilot: queue(
    [...Array.from({ length: 20 }, (_, i): QueueItem => ({ iid: 400 + i, title: `Merged part ${i + 1}`, state: 'Merged', lane: 'done' })), item(workCases[0]!)],
    checkoutMilestone,
  ),
  tasks: [task(workCases[0]!)],
}

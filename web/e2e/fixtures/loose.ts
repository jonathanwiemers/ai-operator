// The shop's loose issues queue (LooseIssues.vue, R8 of "Loose issues"):
// the Queue task's items in every state and the open issues without a
// milestone, #350 and #421 among them. The shop's own detail keeps
// looseIssues off; loose-issues.spec.ts turns it on.
import { ago } from './clock'
import type { LooseIssue, LooseIssues, LooseItem, LooseProblem, ProblemThread } from '../../src/generated/views'
import type { Facts } from '../../src/generated/problem'

const web = 'https://gitlab.example.com/team-a/shop/-/'
const issueURL = (iid: number) => `${web}issues/${iid}`

const sections: Partial<Record<LooseItem['state'], LooseItem['section']>> = { Pending: 'next', Active: 'working' }

const item = (iid: number, title: string, state: LooseItem['state'], extra: Partial<LooseItem> = {}): LooseItem => ({
  iid,
  title,
  webURL: issueURL(iid),
  state,
  section: sections[state] ?? 'finished',
  ...extra,
})

export const looseItems: LooseItem[] = [
  item(128, 'Webhook retries log twice', 'Active', {
    task: 'shop-128-implement',
    headSHA: '4f2a9c1e8b7d',
    mergeRequestIID: 902,
    mergeRequestURL: `${web}merge_requests/902`,
    doing: { step: '3 run implementer, step 2', since: ago(4), liveTask: 'shop-128-implement' },
  }),
  item(131, 'Rate limit the search API', 'Active', {
    task: 'shop-131-implement',
    headSHA: '5a6b7c8d9e0f',
    mergeRequestIID: 903,
    mergeRequestURL: `${web}merge_requests/903`,
    doing: { wait: 'ci', since: ago(6), ci: 'Running', pipelineURL: `${web}pipelines/7720` },
  }),
  item(46, 'Cache the GitLab user lookup', 'Active', {
    task: 'shop-46-implement',
    headSHA: '9b1c0d2e3f4a',
    section: 'onIt',
    holdReason: 'CI stays red after 3 fix rounds (job `unit`).',
    mergeRequestIID: 899,
    mergeRequestURL: `${web}merge_requests/899`,
  }),
  item(190, 'Typo in the install guide', 'Pending', { takenBy: '@ada', takenAt: ago(30) }),
  item(58, 'Flaky e2e: checkout timeout', 'Merged', { mergeRequestIID: 880, mergeRequestURL: `${web}merge_requests/880`, mergedAt: ago(95) }),
  item(677, 'Duplicate of #678', 'Left', { leftReason: 'dropped by @ada', leftAt: ago(200) }),
]

// looseFinished are 23 more finished issues, #600 the newest, each a day older.
export const looseFinished: LooseItem[] = Array.from({ length: 23 }, (_, i) =>
  item(600 + i, `Finished issue ${i + 1}`, 'Merged', { mergeRequestIID: 700 + i, mergeRequestURL: `${web}merge_requests/${700 + i}`, mergedAt: ago(1440 * (i + 1)) }),
)

// report46: the pilot works on #46, which is held with tries left.
const report46: LooseProblem = { issueIID: 46, section: 'onIt', what: 'The job unit of #46 fails.', trying: 'The pilot looks into it', openedAt: ago(50), prompts: [], report: { tried: [] } }
const facts46: Facts = { iid: 46, issue: { iid: 46, title: 'Cache the GitLab user lookup', url: issueURL(46) } }

const issue = (iid: number, title: string, labels: string[], author: string, minutes: number, inQueue = false): LooseIssue => ({
  iid,
  title,
  labels,
  author,
  updatedAt: ago(minutes),
  webURL: issueURL(iid),
  inQueue,
})

// The answer of GET .../loose-issues/open.
export const looseOpenIssues: LooseIssue[] = [
  issue(421, 'Runner timeout in the e2e job', ['ci::flaky'], 'grace', 20),
  issue(420, 'Runner timeout in the lint job', ['ci::flaky'], 'grace', 45),
  issue(350, 'Flaky helm-lint', ['ci::flaky', 'agent::ready'], 'ai-operator', 180),
  issue(190, 'Typo in the install guide', ['docs'], 'linus', 600, true),
  issue(128, 'Webhook retries log twice', ['bug'], 'ada', 1440, true),
  issue(46, 'Cache the GitLab user lookup', [], 'ada', 2880, true),
]

export const looseIssues: LooseIssues = {
  queue: { phase: 'Running', maxParallel: 3, slotsUsed: 3, slotsHeld: 1, blockedBy: 'slots', blocked: 'The next issue starts when one merges, or a held one is solved or dropped.' },
  items: looseItems,
  take: true,
  ownerSubjects: ['ada@example.com'],
  queueTask: 'shop-loose-issues',
  problems: [facts46],
  reports: [report46],
  prompts: [],
  proposals: [],
}

// loosePilot is the queue with its pilot (R6 of "a pilot for the queue"):
// #421 held for red CI, with its problem facts and a question to the
// owners, a proposal of the pilot, and round 2 of five issues.
const facts421: Facts = {
  iid: 421,
  issue: { iid: 421, title: 'Runner timeout in the e2e job', url: issueURL(421) },
  mergeRequest: { iid: 905, url: `${web}merge_requests/905` },
  pipeline: { id: 7712, url: `${web}pipelines/7712`, status: 'failed', failedJobs: [{ name: 'e2e', url: `${web}jobs/9911` }] },
}

// report421: #421 is handed over: the pilot has no tries left.
const report421: LooseProblem = {
  issueIID: 421,
  section: 'needsYou',
  what: 'The job `e2e` of #421 runs into its 10 minute limit.',
  trying: 'Retried the job e2e of #421',
  openedAt: ago(40),
  prompts: ['Q9'],
  report: {
    handedOverAt: ago(12),
    handedOverFor: 'triesUsed',
    tried: [{ at: ago(25), what: 'Retried the job e2e of #421', result: 'failed' }],
    summary: {
      what: 'The job `e2e` of #421 runs into its 10 minute limit.',
      why: 'The new image takes 6 minutes to pull on every run.',
      confidence: 'likely',
      evidence: [{ text: 'The log of the job e2e', url: `${web}jobs/9911` }],
      fixes: [
        { text: 'Resume #421', command: '/agent resume #421' },
        { text: 'Raise the limit of the job in `.gitlab-ci.yml`' },
      ],
      by: 'pilot',
      at: ago(12),
    },
  },
}

export const loosePilot: LooseIssues = {
  ...looseIssues,
  queue: { ...looseIssues.queue!, maxParallel: 4, slotsUsed: 4, slotsHeld: 2 },
  items: [
    ...looseItems,
    item(421, 'Runner timeout in the e2e job', 'Active', {
      task: 'shop-421-implement',
      headSHA: '7c3e1a2b4d5f',
      section: 'needsYou',
      holdReason: 'CI stays red after 3 fix rounds (job `e2e`).',
      mergeRequestIID: 905,
      mergeRequestURL: `${web}merge_requests/905`,
    }),
  ],
  problems: [facts46, facts421],
  reports: [report46, report421],
  prompts: [
    {
      id: 'Q9',
      kind: 'assessment',
      question: 'Retry the `e2e` job of #421 once more, or drop the issue?',
      options: [
        { id: 'retry', label: 'Retry the job', actions: ['Retries job e2e'], recommended: true, fromAnswer: false },
        { id: 'drop', label: 'Drop #421', actions: ['Drops #421 from the queue'], recommended: false, fromAnswer: false },
      ],
      allowFreeText: true,
      state: 'open',
      issueIID: 421,
      postedAt: ago(12),
      canAnswer: true,
      target: { namespace: 'team-a', task: 'shop-loose-pilot' },
    },
  ],
  proposals: [{ id: 3, summary: 'Rebase !905 onto main: the e2e image changed there.', postedAt: ago(8) }],
  pilotTask: 'shop-loose-pilot',
  round: { number: 2, startedAt: ago(150), finished: 1, roundIssues: 5, roundHours: 24, costUSD: '0.85' },
}

// looseBoth is loosePilot with a question about #190 that the operator answers in 1 h 30 min.
export const looseBoth: LooseIssues = {
  ...loosePilot,
  items: loosePilot.items.map((it) => (it.iid === 190 ? { ...it, section: 'onIt' as const } : it)),
  prompts: [
    ...loosePilot.prompts,
    {
      ...loosePilot.prompts[0]!,
      id: 'Q10',
      question: 'Is the install guide the right place for #190?',
      options: [
        { id: 'A', label: 'Yes, keep it there', actions: [], recommended: true, fromAnswer: false },
        { id: 'B', label: 'Move it to the reference', actions: [], recommended: false, fromAnswer: false },
      ],
      issueIID: 190,
      postedAt: ago(30),
      answerAt: ago(-90),
    },
  ],
}

// looseThread421 is #421's History (GET .../loose-issues/problems/421):
// its hold, a pilot act and a "problem: #421" exchange, newest first, with
// the open question left out (the card shows it). chat: the owner's
// permission to write to the pilot.
export function looseThread421(chat = true, history = true): ProblemThread {
  const base = { namespace: 'team-a', project: 'shop', issueIID: 421 }
  const pilot = { ...base, task: 'shop-loose-pilot' }
  const perms = { gitlab: false, steer: false, chat, transcript: false, merge: false, draft: false, followUp: false, dismiss: false }
  return {
    problem: { id: 0, issueIID: 421, title: 'Runner timeout in the e2e job', state: 'open', status: 'waiting', cause: '', openedAt: ago(40) },
    facts: facts421,
    prompts: [],
    exits: [],
    history,
    pilot: 'shop-loose-pilot',
    permissions: perms as ProblemThread['permissions'],
    events: !history
      ? []
      : [
          {
            ...pilot,
            id: 3,
            at: ago(5),
            kind: 'chat.agent',
            summary: 'The e2e job times out on the runner; a retry is worth it.',
            data: { body: 'The e2e job times out on the runner; a retry is worth it.', role: 'agent', kind: 'message', authorName: 'pilot' },
          },
          {
            ...pilot,
            id: 2,
            at: ago(6),
            kind: 'chat.user',
            summary: 'problem: #421\n\nwhy is it held?',
            actor: 'jo',
            data: { body: 'problem: #421\n\nwhy is it held?', role: 'user', kind: 'message', authorName: 'Jo' },
          },
          {
            ...base,
            id: 2,
            at: ago(20),
            kind: 'pilot.acted',
            summary: 'Asked the owners about #421',
            data: { why: 'CI stays red after 3 fix rounds.', lines: ['- **ask** #421: posted Q9'], ran: true },
          },
          { ...base, id: 1, at: ago(39), kind: 'hold.set', summary: 'Held: CI stays red', data: { holdKind: 'ciRed' } },
        ],
  }
}

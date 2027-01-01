import { pausePrompt } from './pauseCard.ts'
import { isStuck } from './projectState.ts'
import { splitPrompts } from './promptCard.ts'
import type { InboxItem, MilestoneView, PromptView, ProposalView } from './types'

type Hold = NonNullable<NonNullable<MilestoneView['autopilot']>['holds']>[number]

// OpenProblem is what is open on one problem, an issue (iid 0: the
// milestone). paused: the milestone's pause belongs to it; prompts: its
// open prompts without the pause or hold card's own. item is the Inbox item
// that says it needs an owner; without one (working) the operator is on it.
// fixed: the cause of its hold is fixed, and it merges once its pipeline is green.
interface OpenProblem {
  iid: number
  title?: string
  paused: boolean
  hold?: Hold
  prompts: PromptView[]
  item?: InboxItem
  working: boolean
  fixed: boolean
}

// NeedsOpen is what the Open section of a milestone's Needs you tab lists:
// one row per problem (Decision 1), then the proposals.
export interface NeedsOpen {
  problems: OpenProblem[]
  proposals: ProposalView[]
  // count: the problems that need an owner and the proposals, the tab's badge.
  count: number
}

// needsOpen groups a milestone view for the Needs you tab. Whether a problem
// needs an owner is the server's answer: the milestone's Inbox items, which the
// Inbox and the map show too. A stored milestone has nothing open.
export function needsOpen(m: MilestoneView): NeedsOpen {
  if (m.stored) return { problems: [], proposals: [], count: 0 }
  const ap = m.autopilot
  // Paused only because every running issue is held, while one of them is in CI:
  // nothing is stuck.
  const pauseIssue = ap && isStuck(ap.phase, m.work) ? ap.pauseIssue ?? ap.pausedFor ?? 0 : undefined
  const holds = ap?.holds ?? []
  const own = new Set(
    [pauseIssue !== undefined ? ap?.pauseKind : undefined, ...holds.map((h) => h.kind)].map((k) => pausePrompt(k, m.prompts)?.id),
  )
  const open = splitPrompts(m.prompts).open.filter((p) => !own.has(p.id))
  const items = new Map<number, InboxItem>()
  for (const it of m.inbox ?? []) {
    const iid = problemOf(it, m.prompts, pauseIssue)
    if (iid !== undefined && !items.has(iid)) items.set(iid, it)
  }
  const fixed = new Set(ap?.items?.filter((i) => i.work?.held).map((i) => i.iid))
  // A pause belongs to its issue's problem (pauseIssue), else the
  // milestone's; the milestone's own problem comes first, issues by IID.
  const iids = new Set<number>([...(pauseIssue !== undefined ? [pauseIssue] : []), ...holds.map((h) => h.iid), ...open.map((q) => q.issueIID ?? 0), ...items.keys()])
  const problems = [...iids]
    .sort((a, b) => a - b)
    .map((iid) => ({
      iid,
      title: iid ? m.issues?.find((i) => i.iid === iid)?.title : undefined,
      paused: iid === pauseIssue,
      hold: holds.find((h) => h.iid === iid),
      prompts: open.filter((q) => (q.issueIID ?? 0) === iid),
      item: items.get(iid),
      working: !items.has(iid),
      fixed: fixed.has(iid),
    }))
  const proposals = m.pilot?.proposals ?? []
  return { problems, proposals, count: problems.filter((p) => !p.working).length + proposals.length }
}

// problemOf is the issue (0: the milestone) whose problem an Inbox item is;
// undefined for what is none, such as a proposal or a budget warning. A pause
// is the problem of the issue it waits for. The item of a question names no
// issue, unless an agent asks it.
function problemOf(it: InboxItem, prompts: PromptView[] | undefined, pauseIssue?: number): number | undefined {
  if (it.kind === 'prompt' && it.reason !== 'needsInput') return prompts?.find((p) => p.id === it.promptID)?.issueIID ?? it.issueIID ?? 0
  if (it.kind === 'pause' && !it.hold) return pauseIssue ?? it.issueIID ?? 0
  return it.kind === 'problem' || it.kind === 'pause' || it.kind === 'prompt' ? (it.issueIID ?? 0) : undefined
}

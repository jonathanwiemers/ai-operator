import { needsOpen } from './needsOpen.ts'
import { nowAndNext } from './nowAndNext.ts'
import { pauseKindLabel } from './pauseCard.ts'
import { pausedInCI } from './projectState.ts'
import type { MilestoneView, ProposalView } from './types'
import { fixedLine, lower, stateWord } from './workState.ts'

// Where it stands (R8 of docs/specs/desk-chat-feed.spec.md, Decision 8): the
// milestone Cockpit's card under the text box. One line says the phase, the
// merged issues and the top need, or what the milestone waits for when
// nothing needs you; the top need and the other needs follow. Pure: no Vue.

type Problem = ReturnType<typeof needsOpen>['problems'][number]

// Need is one thing that needs you: a problem (an issue's, iid 0 the
// milestone's) with its pause, hold and open questions, or a proposal of
// the pilot. text is its part of the line ("#919 needs you: CI is red"). A
// problem the operator works on is listed last and says so; one whose fix is in
// CI is none.
export type Need =
  | { kind: 'problem'; key: string; text: string; problem: Problem }
  | { kind: 'proposal'; key: string; text: string; proposal: ProposalView }

export interface WhereItStands {
  line: string
  top?: Need
  rest: Need[]
}

// reasonMax: a reason longer than this is cut on the line (the card shows it
// all).
const reasonMax = 90

function short(text: string | undefined): string {
  const first = (text ?? '').trim().split('\n', 1)[0]?.trim() ?? ''
  return first.length > reasonMax ? `${first.slice(0, reasonMax - 1).trimEnd()}…` : first
}

// phase: Running, Paused, Waiting, Done or Off; a milestone without an
// autopilot shows its state (Planned).
function phase(m: MilestoneView): string {
  const p = m.autopilot?.phase
  if (pausedInCI(m.state, m.work)) return stateWord.inCI
  if (m.stored || m.state === 'done' || p === 'Done') return 'Done'
  if (p === 'Paused' || p === 'Off') return p
  if (m.state === 'waiting') return 'Waiting'
  if (p === 'Running') return 'Running'
  return m.state.charAt(0).toUpperCase() + m.state.slice(1)
}

// merged: "3/4 merged", from the autopilot's queue (skipped issues count as
// done, as the milestone's progress does), else from the issues.
function merged(m: MilestoneView): string {
  const items = m.autopilot?.items?.filter((i) => i.state !== 'Left')
  const rows = items?.length ? items.map((i) => i.state.toLowerCase()) : (m.issues ?? []).map((i) => i.state)
  if (!rows.length) return ''
  return `${rows.filter((s) => s === 'merged' || s === 'skipped').length}/${rows.length} merged`
}

function subject(iid: number): string {
  return iid ? `#${iid}` : 'The milestone'
}

// problemReason: the question an owner is asked, else what the summary says is wrong, else the pause's or hold's
// reason, else the first open question or the Inbox's reason; the kind's title
// when all are empty.
function problemReason(m: MilestoneView, p: Problem): string {
  if (p.item?.question) return short(p.item.question)
  if (p.paused) return short(m.autopilot?.report?.summary?.what) || short(m.autopilot?.pausedReason) || pauseKindLabel(m.autopilot?.pauseKind)
  if (p.hold) return short(p.hold.report?.summary?.what) || short(p.hold.reason) || pauseKindLabel(p.hold.kind)
  return short(p.prompts[0]?.question ?? p.item?.reason) || 'open questions'
}

// says is what the line says of a problem: whether it needs you, or why not.
function says(m: MilestoneView, p: Problem): string {
  const report = p.paused ? m.autopilot?.report : p.hold?.report
  if (!p.working) return 'needs you'
  if (report?.leftByOwner) return 'was left as it is'
  // An owner paused it, or each running issue has a problem of its own.
  return p.paused && !p.iid && !report?.progress ? 'is paused' : 'has the operator on it'
}

// rank orders the needs: the pause, then holds, then questions, then
// proposals, then what the operator works on; within a rank the milestone's problem first, issues by IID.
function rank(n: Need): number {
  if (n.kind === 'proposal') return 3
  if (n.problem.working) return 4
  return n.problem.paused ? 0 : n.problem.hold ? 1 : 2
}

// waitsFor: when nothing needs you, the most advanced active item as Now &
// next says it ("#920 merging", "#921 reviewing · 4 min").
const laneOrder = ['landing', 'ready', 'running', 'held', 'waiting']
function waitsFor(m: MilestoneView, now: number): string {
  // The phase says that it is in CI.
  const ci = pausedInCI(m.state, m.work) && m.work?.wait
  if (ci) return `#${ci.issueIID} ${lower(fixedLine(ci))}${ci.nextIID ? `, then #${ci.nextIID}` : ''}`
  const items = m.autopilot?.items ?? []
  const it = items
    .filter((i) => laneOrder.includes(i.lane))
    .sort((a, b) => laneOrder.indexOf(a.lane) - laneOrder.indexOf(b.lane))[0]
  if (!it) return ''
  const n = nowAndNext({ milestone: m, items, tasks: m.tasks, queue: undefined, now })
  const row = [...n.running, ...n.waiting, ...n.next].find((r) => r.iid === it.iid)
  return row?.text ?? `#${it.iid}`
}

// whereItStands builds the card's content from a milestone view.
export function whereItStands(m: MilestoneView, now: number): WhereItStands {
  const open = needsOpen(m)
  const needs: Need[] = [
    ...open.problems.filter((p) => !p.fixed || !p.working).map((p): Need => ({
      kind: 'problem',
      key: `issue-${p.iid}`,
      text: `${subject(p.iid)} ${says(m, p)}: ${problemReason(m, p)}`,
      problem: p,
    })),
    ...open.proposals.map((p): Need => ({
      kind: 'proposal',
      key: `P${p.id}`,
      text: `Proposal P${p.id} needs you: ${short(p.summary)}`,
      proposal: p,
    })),
  ]
  // A stable sort keeps needsOpen's order within a rank.
  needs.sort((a, b) => rank(a) - rank(b))
  const [top, ...rest] = needs
  const parts = [phase(m), merged(m), top ? top.text : waitsFor(m, now)].filter(Boolean)
  return { line: parts.join(' · '), top, rest }
}

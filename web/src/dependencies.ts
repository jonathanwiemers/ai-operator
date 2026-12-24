import { relTime, type Tone } from './format.ts'
import type { DependencyProject, DependencyRow } from './generated/views'

// The Dependencies page and tab (R8 of "Renovate merge requests get an
// assessment"): the open Renovate merge requests, their order, filters,
// verdict badges and the header's meta line. Pure, for node --test.

// VerdictGroup is a row's place in the order; notAssessed also holds the
// pending and assessing rows (D957-P2).
export type VerdictGroup = 'risky' | 'notSensible' | 'notAssessed' | 'sameBehaviour' | 'harmless'
const verdictGroups: VerdictGroup[] = ['risky', 'notSensible', 'notAssessed', 'sameBehaviour', 'harmless']

const verdictLabel: Record<VerdictGroup, string> = {
  risky: 'Risky',
  notSensible: "Doesn't make sense",
  notAssessed: 'Not assessed',
  sameBehaviour: 'Same behaviour',
  harmless: 'Harmless',
}
const verdictTone: Record<VerdictGroup, Tone> = {
  risky: 'warning',
  notSensible: 'warning',
  notAssessed: 'neutral',
  sameBehaviour: 'info',
  harmless: 'success',
}

function verdictGroup(r: Pick<DependencyRow, 'state' | 'verdict'>): VerdictGroup {
  const v = r.state === 'assessed' ? r.verdict : undefined
  return v === 'risky' || v === 'notSensible' || v === 'sameBehaviour' || v === 'harmless' ? v : 'notAssessed'
}

// verdictBadge is the Verdict column: the label, its tone and the reason as
// tooltip. Pending and assessing rows say so: waiting helps there.
export function verdictBadge(r: Pick<DependencyRow, 'state' | 'verdict' | 'reason'>): { label: string; tone: Tone; hint?: string } {
  const hint = r.reason || undefined
  if (r.state === 'pending') return { label: 'Pending', tone: 'neutral', hint }
  if (r.state === 'assessing') return { label: 'Assessing', tone: 'neutral', hint }
  const g = verdictGroup(r)
  return { label: verdictLabel[g], tone: verdictTone[g], hint }
}

// rowTime is when a row last moved: its assessment, or else the head.
const rowTime = (r: DependencyRow) => Date.parse(r.assessedAt ?? r.headSeenAt ?? '') || 0

// sortRows: Risky, Doesn't make sense, Not assessed (with pending), Same
// behaviour, Harmless; newest first within each.
export function sortRows(rows: readonly DependencyRow[]): DependencyRow[] {
  const rank = (r: DependencyRow) => verdictGroups.indexOf(verdictGroup(r))
  return [...rows].sort((a, b) => rank(a) - rank(b) || rowTime(b) - rowTime(a) || a.mr - b.mr)
}

export const projectKey = (p: { namespace: string; name?: string; project?: string }) => `${p.namespace}/${p.name ?? p.project}`

// filterRows keeps the rows of project (namespace/name, null for all) with
// verdict (null for all).
export function filterRows(rows: readonly DependencyRow[], project: string | null, verdict: VerdictGroup | null): DependencyRow[] {
  return rows.filter((r) => (!project || projectKey(r) === project) && (!verdict || verdictGroup(r) === verdict))
}

export const verdictItems = [
  { label: 'All verdicts', value: 'all' },
  ...verdictGroups.map((g) => ({ label: verdictLabel[g], value: g })),
]

// ciLook is the CI column: GitLab's pipeline status in a tone.
export function ciLook(status: string | undefined): { label: string; tone: Tone } {
  if (!status) return { label: 'none', tone: 'muted' }
  const tone: Tone = status === 'success' ? 'success' : status === 'failed' ? 'danger' : status === 'running' || status === 'pending' ? 'progress' : 'neutral'
  return { label: status, tone }
}

// dependenciesMeta is the header's meta line: "3 open · 1 risky · checked
// 5 minutes ago", the check of the newest lastCheck of the projects.
export function dependenciesMeta(rows: readonly DependencyRow[], projects: readonly DependencyProject[], now: number): string {
  const risky = rows.filter((r) => verdictGroup(r) === 'risky').length
  const last = projects.map((p) => p.lastCheck ?? '').sort().pop()
  return [`${rows.length} open`, `${risky} risky`, last ? `checked ${relTime(last, now)}` : 'not checked yet'].join(' · ')
}

// checkNow is the Check now button: enabled for one picked project the
// caller may check; else the tooltip says what is missing or who may act.
export function checkNow(projects: readonly DependencyProject[], picked: string | null): { enabled: boolean; hint: string } {
  const p = picked ? projects.find((q) => projectKey(q) === picked) : undefined
  if (!p) return { enabled: false, hint: 'Pick one project to check it now.' }
  if (p.checkNow) return { enabled: true, hint: `List the open Renovate merge requests of ${p.name} now.` }
  if (!p.ownerSubjects.length) return { enabled: false, hint: 'Only owners may check now: no owners set (looseIssues.ownerSubjects).' }
  return { enabled: false, hint: `Only the project's owners may check now: ${p.ownerSubjects.join(', ')}.` }
}

// chatOffNotice is the alert of a project with agents.chat: false, on its
// page and its Dependencies tab, for a caller who would otherwise chat.
export const chatOffNotice =
  'Live chat is off for this project. Set agents.chat: true on its AgentProject to chat with its agents and act on Renovate merge requests.'

// bumpURL links an extra bump's merge request: the row's own link with the
// other IID, as both are in the same project.
export function bumpURL(rowURL: string | undefined, mr: number | undefined): string | undefined {
  if (!rowURL || !mr) return undefined
  return /\/merge_requests\/\d+$/.test(rowURL) ? rowURL.replace(/\d+$/, String(mr)) : undefined
}

// issueURL links the queue issue: the row's merge request link with the
// issue's IID, as both are in the same project.
export function issueURL(rowURL: string | undefined, iid: number): string | undefined {
  return rowURL && /\/merge_requests\/\d+$/.test(rowURL) ? rowURL.replace(/merge_requests\/\d+$/, `issues/${iid}`) : undefined
}

// assessmentAnswers are the three questions of an assessment with their
// answers, as the merge request's page shows them.
export function assessmentAnswers(r: Pick<DependencyRow, 'answers'>): { q: string; a: string }[] {
  return [
    { q: 'Does it make sense?', a: r.answers?.sense ?? '' },
    { q: 'Harmless, or a change that keeps the behaviour?', a: r.answers?.behaviour ?? '' },
    { q: 'Other dependencies feasible?', a: r.answers?.feasibility ?? '' },
  ]
}

// milestoneURL links a plan's milestone: the row's merge request link with
// the milestone's IID, as both are in the same project.
function milestoneURL(rowURL: string | undefined, iid: number): string | undefined {
  return rowURL && /\/merge_requests\/\d+$/.test(rowURL) ? rowURL.replace(/merge_requests\/\d+$/, `milestones/${iid}`) : undefined
}

type StateRow = Pick<
  DependencyRow,
  'namespace' | 'project' | 'mr' | 'state' | 'handover' | 'issue' | 'landedMR' | 'waitingReason' | 'acceptedBy' | 'closedBy' | 'webURL' | 'plan' | 'milestone'
>

// PlanTo is the Desk route of a plan page.
type PlanTo = { name: 'plans'; params: { namespace: string; name: string; plan: string } }

// StateLink is the State column's link: href a GitLab page, to a Desk route.
type StateLink = { text: string; href?: string; to?: PlanTo }

// stateLabel is the State column: where the merge request stands after its
// assessment (its handover), a link to the issue, the merge or milestone
// that landed it or the plan that links it, and a hint the column also
// shows as text on a phone.
export function stateLabel(r: StateRow): { label: string; tone: Tone; link?: StateLink; hint?: string } {
  const milestone = r.milestone ? { text: `%${r.milestone}`, href: milestoneURL(r.webURL, r.milestone) } : undefined
  const landed = milestone ?? (r.landedMR ? { text: `!${r.landedMR}`, href: bumpURL(r.webURL, r.landedMR) } : undefined)
  // Merged or closed on GitLab before anything was handed over: it no longer
  // waits for an owner.
  if (r.state === 'left' && (!r.handover || (r.handover === 'waiting' && !r.issue))) return { label: 'Left', tone: 'muted', hint: 'no longer open on GitLab' }
  switch (r.handover) {
    case 'queued':
      return {
        label: 'Queued',
        tone: 'progress',
        link: r.issue ? { text: `#${r.issue}`, href: issueURL(r.webURL, r.issue) } : undefined,
        hint: r.acceptedBy ? `Go ahead by ${r.acceptedBy}` : undefined,
      }
    case 'merged':
      // Renovate's own merge request landed, not a fix: the row links it already.
      if (!milestone && r.landedMR && r.landedMR === r.mr) return { label: 'Merged by itself', tone: 'success' }
      return { label: 'Merged', tone: 'success', link: landed }
    case 'waiting':
      return { label: 'Waiting for you', tone: 'warning', hint: r.waitingReason || undefined }
    case 'closed':
      return { label: 'Closed', tone: 'muted', hint: r.closedBy ? `Closed by ${r.closedBy}` : undefined }
    case 'superseded':
      return { label: 'Superseded', tone: 'muted', link: landed }
    case 'planned': {
      const plan = r.plan ? { text: 'plan', to: { name: 'plans' as const, params: { namespace: r.namespace, name: r.project, plan: r.plan } } } : undefined
      return { label: 'Planned', tone: 'progress', link: milestone ?? plan }
    }
  }
  // The queue is off: nothing is handed over, the reason says so.
  if (r.waitingReason) return { label: 'Not handed over', tone: 'neutral', hint: r.waitingReason }
  return { label: '—', tone: 'muted' }
}

// noteURL links the assessment's note on the merge request; none without
// a note ID.
export function noteURL(webURL: string | undefined, noteID: number | undefined): string | undefined {
  return webURL && noteID ? `${webURL}#note_${noteID}` : undefined
}

// assessedStale: the assessment is of an older head than the merge
// request's current one.
export function assessedStale(r: Pick<DependencyRow, 'headSHA' | 'assessedSHA'>): boolean {
  return !!r.headSHA && !!r.assessedSHA && r.headSHA !== r.assessedSHA
}

const needsQueueNote = 'Fixing and merging needs the loose issues queue'

// plannable: Plan a milestone may start from the row (Decision 9): assessed,
// no queue fix, and not handed over or only waiting for an owner. The
// server checks the same and refuses a link to another live plan.
export function plannable(r: Pick<DependencyRow, 'state' | 'handover' | 'handedOver' | 'issue'>): boolean {
  return r.state === 'assessed' && !r.handedOver && !r.issue && (!r.handover || r.handover === 'waiting')
}

// rowActions is a row's menu: null without one (the caller may neither act
// on its project nor plan in it, or the merge request ended); else whether
// Close MR and Plan a milestone show, and Go ahead, hidden (null) once
// handed over or without canAct, disabled while the queue is off (D970-P2).
export function rowActions(
  r: Pick<DependencyRow, 'state' | 'handover' | 'issue' | 'handedOver'>,
  p: Pick<DependencyProject, 'canAct' | 'canPlan' | 'needsQueue'> | undefined,
): { go: { disabled: boolean; hint?: string } | null; close: boolean; plan: boolean } | null {
  if (!(p?.canAct || p?.canPlan) || r.state === 'left') return null
  const open = !r.handover || r.handover === 'waiting'
  if (!open) return null
  const go = !p.canAct || r.issue ? null : p.needsQueue ? { disabled: true, hint: needsQueueNote } : { disabled: false }
  return { go, close: !!p.canAct, plan: !!p.canPlan && plannable(r) }
}


// queueNote is the note above the table while projects listed have the
// queue off (Decision 7): their names on the page, none on a tab.
export function queueNote(projects: readonly DependencyProject[], picked: string | null): string | null {
  const off = projects.filter((p) => p.needsQueue && (!picked || projectKey(p) === picked))
  if (!off.length) return null
  return picked ? `${needsQueueNote}.` : `${needsQueueNote}: ${off.map((p) => p.name).join(', ')}.`
}

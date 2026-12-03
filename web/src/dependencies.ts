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

// bumpURL links an extra bump's merge request: the row's own link with the
// other IID, as both are in the same project.
export function bumpURL(rowURL: string | undefined, mr: number | undefined): string | undefined {
  if (!rowURL || !mr) return undefined
  return /\/merge_requests\/\d+$/.test(rowURL) ? rowURL.replace(/\d+$/, String(mr)) : undefined
}

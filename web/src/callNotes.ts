import { plural } from './format.ts'
import { writtenLabel } from './lines.ts'
import { basisNote, unmeteredNote } from './spend.ts'
import type { SpendBreakdown, SpendChild, SpendTotals, StepLines } from './types'

// The notes on agent calls in the spend tables: written lines, step-gate
// nudges, checkpoints and companions. Pure, for node --test. Apart from
// spend.ts, whose chunk the Metrics page loads too: it uses none of them.

// The call kinds of the implementer: their calls leave the step commit's
// lines (linesAdded/linesDeleted).
const implementerKinds = ['implement', 'fix', 'ci', 'conflict']

// callLines is "+A/−D", the uncommitted lines an implementer call left;
// "" for other kinds and calls without the field.
export function callLines(c: Pick<SpendChild, 'kind' | 'linesAdded' | 'linesDeleted'>): string {
  if (!c.kind || !implementerKinds.includes(c.kind) || c.linesAdded === undefined) return ''
  return `+${c.linesAdded}/−${c.linesDeleted ?? 0}`
}

// kindLines is a By kind row's written lines, "+A/−D" (missing fields
// counting 0), for the implementer kinds; "—" for the others, whose calls
// write none.
export function kindLines(b: Pick<SpendBreakdown, 'key' | 'totals'>): string {
  return implementerKinds.includes(b.key) ? writtenLabel(b.totals) : '—'
}

// per100Notes is the notes of a scope's cost per 100 merged production
// lines, those of its cost: token basis and unmetered calls, joined; ""
// without any. "2 of 3 measured" is on the merged lines next to it.
export function per100Notes(t: SpendTotals): string {
  return [basisNote(t), unmeteredNote(t)].filter(Boolean).join(' · ')
}

// callNudges is "2 step-gate nudges", how often the step-size gate told
// the implementer to close its step during the call; "" without a nudge.
export function callNudges(c: Pick<SpendChild, 'stepGateNudges'>): string {
  const n = c.stepGateNudges ?? 0
  return n > 0 ? `${n} step-gate ${plural(n, 'nudge')}` : ''
}

// stepLinesLine sums the scope's step commits (implement calls that left
// lines): "4 step commits: median 175, p90 775, max 1000 lines · 2
// step-gate nudges"; "" without step data.
export function stepLinesLine(s: StepLines | undefined): string {
  if (!s || (s.count === 0 && s.nudges === 0)) return ''
  const nudges = `${s.nudges} step-gate ${plural(s.nudges, 'nudge')}`
  if (s.count === 0) return nudges
  const commits = `${s.count} step ${plural(s.count, 'commit')}`
  return `${commits}: median ${s.median}, p90 ${s.p90}, max ${s.max} lines · ${nudges}`
}

// checkpointsLine sums the checkpoints of the byCheckpoint rows by their
// count, those saved without a call (budget stop, lost pod) included:
// "2 checkpoints: usage-limit, pod-lost" or "1 checkpoint: timeout"; "" without
// one. Rows come by reason, the most frequent first.
export function checkpointsLine(rows: SpendBreakdown[]): string {
  const n = rows.reduce((s, r) => s + r.count, 0)
  if (n === 0) return ''
  const reasons = rows.filter((r) => r.count > 0).map((r) => (r.count > 1 ? `${r.key} ×${r.count}` : r.key))
  return `${n} ${plural(n, 'checkpoint')}: ${reasons.join(', ')}`
}

// checkpointsNote is the title of a checkpoint count.
export const checkpointsNote =
  'Checkpoint commits of the work tree: saved when an agent call was cut off, ' +
  'and saved without a call (budget stop, lost pod, OOM kill)'

// companionNote is the tooltip of an issue row's companion marker: the
// companion projects whose changes its calls made too (they count to the
// home issue); '' for other rows and issues without a companion.
export function companionNote(c: Pick<SpendChild, 'level' | 'companions'>): string {
  const projects = (c.companions || []).map((p) => p.trim()).filter(Boolean)
  if (c.level !== 'issue' || projects.length === 0) return ''
  return `Also changes ${projects.join(', ')}: its calls count to this issue`
}

// companionMark is the text of an issue row's companion marker:
// "companion", or the count with several ("2 companions").
export function companionMark(c: Pick<SpendChild, 'companions'>): string {
  const n = (c.companions || []).filter((p) => p.trim()).length
  return n > 1 ? `${n} companions` : 'companion'
}

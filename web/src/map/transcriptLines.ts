// The last lines of a live transcript as plain text, a row each, for the large card of
// an issue at work and the panel. They are untrusted. No DOM here: node tests it.
import type { TranscriptStream } from '../transcriptStreams'
import type { TranscriptEntry } from '../types'

// longest is more than a row has room for.
const longest = 300

// lineOf is an entry in one line, empty when it says nothing.
export function lineOf(e: TranscriptEntry): string {
  const text = {
    step: () => [e.step, e.status].filter(Boolean).join(' '),
    cli: () => `${e.role || 'agent'} started`,
    prompt: () => `Prompt to ${e.role || 'agent'}`,
    answers: () => 'Answers on GitLab',
    tool: () => [e.tool, e.input].filter(Boolean).join(': '),
    thinks: () => e.text,
    says: () => e.text,
    user: () => e.text,
  }[e.kind]?.()
  return (text ?? '').slice(0, longest * 2).replace(/\s+/g, ' ').trim().slice(0, longest)
}

// lastLines are the last n that say something, the newest last.
export function lastLines(entries: TranscriptEntry[], n: number): string[] {
  const out: string[] = []
  for (let i = entries.length - 1; i >= 0 && out.length < n; i--) {
    const line = lineOf(entries[i]!)
    if (line) out.unshift(line)
  }
  return out
}

// headOf is what stands above them.
export function headOf(s: Pick<TranscriptStream, 'state' | 'endReason'> | null, over: boolean): string {
  if (over) return 'The run has ended'
  if (s?.state === 'ended' && s.endReason === 'pod stopped') return 'The pod has stopped'
  return s?.state === 'ended' || s?.state === 'error' ? 'The transcript is not available' : 'Live transcript'
}

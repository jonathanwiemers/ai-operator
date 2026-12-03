import { ciLabel, ciTone, plural, type Tone } from './format.ts'
import type { CockpitStep, StepActor } from './stream.ts'
import type { CIState, StreamEvent } from './types.ts'

// The one line of a Cockpit step (R7 of "Desk: one scroll, newest first",
// Decision 6): who acted, the summary, a state badge where the kind has one.

export const actorLook: Record<StepActor, { label: string; icon: string }> = {
  you: { label: 'You', icon: 'i-lucide-user' },
  pilot: { label: 'Pilot', icon: 'i-lucide-compass' },
  operator: { label: 'Operator', icon: 'i-lucide-cog' },
  agent: { label: 'Agent', icon: 'i-lucide-bot' },
  ci: { label: 'CI', icon: 'i-lucide-circle-check' },
}

const firstLine = (s: string | undefined) => (s ?? '').trim().split('\n')[0] ?? ''

// stepSummary is the step's one line: an owner message's first line, a
// group's groupSummary, a note thread's first note, a chat
// event's body (a reply still being written), else the event's summary.
export function stepSummary(s: CockpitStep): string {
  switch (s.type) {
    case 'message':
      return firstLine(s.message.data.body || s.message.summary) || 'Message'
    case 'group':
      return s.summary
    case 'notes':
      return firstLine(s.notes[0]?.summary) || 'Comments'
    case 'event': {
      const chat = s.event.kind === 'chat.user' || s.event.kind === 'chat.agent'
      return firstLine(chat ? s.event.data.body || s.event.summary : s.event.summary) || s.event.kind
    }
  }
}

// runResultTone is the tone of a run's result (run.finished).
export function runResultTone(r: string | undefined): Tone {
  switch (r) {
    case 'Succeeded':
      return 'success'
    case 'NeedsInput':
      return 'warning'
    case 'Failed':
      return 'danger'
    case 'Deferred':
      return 'muted'
    default:
      return 'neutral'
  }
}

export type StepBadge = { label: string; tone: Tone }

function eventBadge(e: StreamEvent): StepBadge | undefined {
  switch (e.kind) {
    case 'ci': {
      const state = e.data.state as CIState | undefined
      return { label: state ? (ciLabel[state] ?? state) : 'CI', tone: ciTone(state) }
    }
    case 'review': {
      const n = e.data.blocking ?? 0
      if (n > 0) return { label: `${n} ${plural(n, 'finding')}`, tone: 'danger' }
      return e.data.reviewErrors ? { label: 'review errors', tone: 'warning' } : { label: 'review clean', tone: 'success' }
    }
    case 'run.finished':
      return { label: e.data.result || 'done', tone: runResultTone(e.data.result) }
    default:
      return undefined
  }
}

// stepBadge is the state badge of a step: a CI result, review findings or a
// run outcome; a group's is its newest such event's. Other kinds have none.
export function stepBadge(s: CockpitStep): StepBadge | undefined {
  if (s.type === 'event') return eventBadge(s.event)
  if (s.type !== 'group') return undefined
  for (let i = s.events.length - 1; i >= 0; i--) {
    const b = eventBadge(s.events[i]!)
    if (b) return b
  }
  return undefined
}

// stepVersion changes when a step grew (an answer, a folded event), so the
// feed counts it as new on top (useNewOnTop).
export function stepVersion(s: CockpitStep): string {
  if (s.type === 'message') return s.answers.length ? `${s.key}+${s.answers.at(-1)!.id}` : s.key
  if (s.type === 'group') return `${s.key}+${s.events.length}`
  return s.key
}

// holdsEvent: the step shows the history event id in its card, the target
// of an #event-<id> link. Chat ids collide with history ids, so messages and
// note threads never match.
export function holdsEvent(s: CockpitStep, id: number): boolean {
  if (s.type === 'event') return s.event.id === id && s.event.kind !== 'chat.agent'
  return s.type === 'group' && s.events.some((e) => e.id === id)
}

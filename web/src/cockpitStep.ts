import { eventMessage, messagePhase } from './chatView.ts'
import { ciLabel, ciTone, plural, type Tone } from './format.ts'
import { promptStatus, shortStatus } from './promptCard.ts'
import { releaseEventBadge } from './releaseEvents.ts'
import { groupSummary, promptForEvent, type CockpitStep, type StepActor } from './stream.ts'
import type { CIState, PromptView, StreamEvent, StreamKind } from './types.ts'

// The one line of a Cockpit step (R7 of "Desk: one scroll, newest first",
// Decision 6, extended by "Desk: every Cockpit step shows its state"): who
// acted, the summary and its state badges.

export const actorLook: Record<StepActor, { label: string; icon: string }> = {
  you: { label: 'You', icon: 'i-lucide-user' },
  pilot: { label: 'Pilot', icon: 'i-lucide-compass' },
  operator: { label: 'Operator', icon: 'i-lucide-cog' },
  agent: { label: 'Agent', icon: 'i-lucide-bot' },
  ci: { label: 'CI', icon: 'i-lucide-circle-check' },
  person: { label: 'Person', icon: 'i-lucide-user-round' },
}

// stepActorLabel names who acted: a person's @username, else the actor's label.
export function stepActorLabel(s: CockpitStep): string {
  return s.type === 'notes' && s.actor === 'person' && s.author ? `@${s.author}` : actorLook[s.actor].label
}

const firstLine = (s: string | undefined) => (s ?? '').trim().split('\n')[0] ?? ''

const commentMax = 120

// commentLine is a comment body's first non-empty line as plain text:
// heading, list and quote markers, **, __, backticks and link syntax (the
// text stays) removed, cut at 120 characters with "…". The body is
// untrusted; the result is shown as text, never as HTML.
export function commentLine(body: string): string {
  for (const raw of body.split('\n')) {
    let line = raw.trim()
    // Leading markers may nest ("> - ## x"), so strip until none is left.
    for (let prev = ''; prev !== line; ) {
      prev = line
      line = line.replace(/^(?:#{1,6}(?=\s|$)|[-*+](?=\s)|\d+[.)](?=\s)|>)\s*/, '')
    }
    line = line
      .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
      .replace(/\*\*|__|`/g, '')
      .trim()
    if (!line) continue
    const chars = [...line]
    return chars.length > commentMax ? `${chars.slice(0, commentMax - 1).join('').trimEnd()}…` : line
  }
  return ''
}

// stepSummary is the step's one line: an owner message's first line, a
// group's groupSummary, a note thread's newest comment (and how many), a chat
// event's body (a reply still being written), else the event's summary.
export function stepSummary(s: CockpitStep): string {
  switch (s.type) {
    case 'message':
      return firstLine(s.message.data.body || s.message.summary) || 'Message'
    case 'group':
      return s.summary
    case 'story':
      return groupSummary(s.parts)
    case 'notes': {
      const newest = s.notes.at(-1)
      const line = commentLine(newest?.data.body ?? '') || firstLine(newest?.summary) || 'Comments'
      return s.notes.length > 1 ? `${line} · ${s.notes.length} comments` : line
    }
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

// BadgeContext is what a badge needs beyond its event: the loaded prompts
// for prompt.posted.
export type BadgeContext = { prompts?: PromptView[] }

const badge = (label: string, tone: Tone): StepBadge => ({ label, tone })

// kindBadge is the badge of each kind, in the words and tone of its card
// (EventCard), or the kind's name in neutral where it has no state. A
// Record over StreamKind fails the type check on a new kind.
const kindBadge: Record<StreamKind, (e: StreamEvent, ctx: BadgeContext) => StepBadge> = {
  'run.started': () => badge('running', 'progress'),
  'run.finished': (e) => badge(e.data.result || 'done', runResultTone(e.data.result)),
  push: () => badge('pushed', 'info'),
  checkpoint: (e) => badge(e.data.reason || 'checkpoint', 'warning'),
  ci: (e) => {
    const state = e.data.state as CIState | undefined
    return badge(state ? (ciLabel[state] ?? state) : 'CI', ciTone(state))
  },
  'ci.started': () => badge('CI running', 'progress'),
  review: (e) => {
    const n = e.data.blocking ?? 0
    if (n > 0) return badge(`${n} ${plural(n, 'finding')}`, 'danger')
    return e.data.reviewErrors ? badge('review errors', 'warning') : badge('review clean', 'success')
  },
  merged: () => badge('merged', 'success'),
  closed: () => badge('closed', 'muted'),
  'item.skipped': () => badge('skipped', 'muted'),
  autopilot: (e) => badge(e.data.phase || 'autopilot', 'progress'),
  'autopilot.paused': () => badge('paused', 'warning'),
  'autopilot.resumed': () => badge('resumed', 'success'),
  'milestone.started': () => badge('started', 'progress'),
  'hold.set': () => badge('held', 'warning'),
  'hold.cleared': () => badge('lifted', 'success'),
  'problem.opened': () => badge('problem', 'danger'),
  'problem.resolved': () => badge('resolved', 'success'),
  needs: () => badge('needs you', 'warning'),
  'prompt.posted': (e, ctx) => {
    const p = promptForEvent(e, ctx.prompts)
    return p ? badge(shortStatus(p), promptStatus(p).tone) : badge('question', 'info')
  },
  'prompt.answered': () => badge('answered', 'success'),
  'prompt.closed': () => badge('closed', 'muted'),
  'release.decided': () => badge('decided', 'neutral'),
  'release.started': (e) => {
    const n = e.data.attempt ?? 0
    return badge(n > 1 ? `started · attempt ${n}` : 'started', 'progress')
  },
  'release.ended': (e) => releaseEventBadge(e) ?? badge('ended', 'neutral'),
  'pilot.acted': () => badge('acted', 'info'),
  'pilot.writeFailed': () => badge('write failed', 'danger'),
  'decision.recorded': () => badge('decision', 'neutral'),
  proposal: () => badge('proposal', 'neutral'),
  retrospective: () => badge('retrospective', 'neutral'),
  note: () => badge('comment', 'neutral'),
  'chat.agent': () => badge('message', 'neutral'),
  'chat.user': () => badge('message', 'neutral'),
}

// The badge of an owner message, by the state behind its state line.
const phaseBadge: Record<ReturnType<typeof messagePhase>, StepBadge> = {
  sending: badge('Sending', 'neutral'),
  sent: badge('Sent', 'neutral'),
  pickedUp: badge('Picked up', 'progress'),
  answered: badge('Answered', 'success'),
  deferred: badge('Deferred', 'muted'),
  notSent: badge('Not sent', 'danger'),
  failed: badge('Failed', 'danger'),
}

// A folded group's outcomes, in the order their badges show.
const groupOutcomes: StreamKind[][] = [['run.started', 'run.finished'], ['ci', 'ci.started'], ['review']]

// stepBadges are the state badges of a step, never none: one for an event,
// a message or a note thread; for a group one each for its newest run, CI
// and review, or without any its newest event's.
export function stepBadges(s: CockpitStep, ctx: BadgeContext = {}): StepBadge[] {
  switch (s.type) {
    case 'event':
      return [kindBadge[s.event.kind](s.event, ctx)]
    case 'notes':
      return [badge('comment', 'neutral')]
    case 'message':
      return [phaseBadge[messagePhase(eventMessage(s.message), s.answers.length > 0)]]
    case 'group':
    case 'story': {
      const events = s.type === 'group' ? s.events : s.parts
      const out: StepBadge[] = []
      for (const kinds of groupOutcomes) {
        const e = events.filter((x) => kinds.includes(x.kind)).at(-1)
        if (e) out.push(kindBadge[e.kind](e, ctx))
      }
      const last = events.at(-1)
      if (!out.length && last) out.push(kindBadge[last.kind](last, ctx))
      return out
    }
  }
}

// stepVersion changes when a step grew (an answer, a folded event), so the
// feed counts it as new on top (useNewOnTop).
export function stepVersion(s: CockpitStep): string {
  if (s.type === 'message') return s.answers.length ? `${s.key}+${s.answers.at(-1)!.id}` : s.key
  if (s.type === 'group') return `${s.key}+${s.events.length}`
  if (s.type === 'story') return `${s.key}+${s.parts.length}`
  return s.key
}

// holdsEvent: the step shows the history event id in its card, the target
// of an #event-<id> link. Chat ids collide with history ids, so messages and
// note threads never match.
export function holdsEvent(s: CockpitStep, id: number): boolean {
  if (s.type === 'event') return s.event.id === id && s.event.kind !== 'chat.agent'
  if (s.type === 'story') return s.parts.some((e) => e.id === id && e.kind !== 'chat.agent' && e.kind !== 'note')
  return s.type === 'group' && s.events.some((e) => e.id === id)
}

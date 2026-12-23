import { eventMessage, messagePhase } from './chatView.ts'
import { ciLabel, ciTone, plural, type Tone } from './format.ts'
import { promptAnsweredSummary, promptOfAnswer, promptOpen, promptStatus, shortStatus } from './promptCard.ts'
import { lessonEventBadge } from './lessonEvents.ts'
import { releaseEventBadge } from './releaseEvents.ts'
import { eventActor, groupSummary, promptForEvent, type CockpitScope, type CockpitStep, type StepActor } from './stream.ts'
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

export type PlaceChip = {
  label: string
  aria: string
  to: { name: 'stream-project' | 'stream-milestone'; params: Record<string, string>; query: { tab: string } }
}

// placeChips are the chips that say where a step happened, beside the
// Overview's project chip: its milestone (%iid), or for the loose issues
// queue and its pilot the project's Loose issues tab. A milestone's own
// Cockpit shows neither. milestoneTitle names the milestone in the label.
export function placeChips(s: CockpitStep, scope: CockpitScope | undefined, milestoneTitle?: string): PlaceChip[] {
  if (!scope || scope === 'milestone') return []
  const params = { namespace: s.namespace, name: s.project }
  const out: PlaceChip[] = []
  if (s.milestoneIID) {
    const iid = s.milestoneIID
    out.push({
      label: `%${iid}`,
      aria: milestoneTitle ? `Milestone %${iid}: ${milestoneTitle}` : `Milestone %${iid}`,
      to: { name: 'stream-milestone', params: { ...params, iid: String(iid) }, query: { tab: 'cockpit' } },
    })
  }
  if (s.queue) {
    out.push({ label: 'Loose issues', aria: `Loose issues of ${s.project}`, to: { name: 'stream-project', params, query: { tab: 'loose' } } })
  }
  return out
}

const firstLine =(s: string | undefined) => (s ?? '').trim().split('\n')[0] ?? ''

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
      return storySummary(s)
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
const lessonBadge = (e: StreamEvent): StepBadge => lessonEventBadge(e) ?? badge('lesson', 'neutral')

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
  'lesson.proposed': lessonBadge,
  'lesson.accepted': lessonBadge,
  'lesson.dismissed': lessonBadge,
  'lesson.expired': lessonBadge,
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
      return withNewest(s.events, outcomeBadges(s.events, ctx), ctx)
    case 'story': {
      const out = s.parts.some((e, i) => waitsForYou(e, s.parts.slice(i + 1), ctx)) ? [badge('needs you', 'warning')] : []
      out.push(...outcomeBadges(s.parts, ctx))
      const end = storyEnding(s.parts, ctx)
      if (end) out.push(end)
      return withNewest(s.parts, out, ctx)
    }
  }
}

// outcomeBadges: one badge each for the newest run, CI and review event.
function outcomeBadges(events: StreamEvent[], ctx: BadgeContext): StepBadge[] {
  const out: StepBadge[] = []
  for (const kinds of groupOutcomes) {
    const e = events.filter((x) => kinds.includes(x.kind)).at(-1)
    if (e) out.push(kindBadge[e.kind](e, ctx))
  }
  return out
}

// withNewest keeps out, or when it is empty gives the newest event's badge.
function withNewest(events: StreamEvent[], out: StepBadge[], ctx: BadgeContext): StepBadge[] {
  const last = events.at(-1)
  return !out.length && last ? [kindBadge[last.kind](last, ctx)] : out
}

const endingKinds: StreamKind[] = ['merged', 'closed', 'item.skipped']

// storyEnding is how a story ended: merged, closed or skipped, else held
// when its last hold was not lifted after it.
function storyEnding(parts: StreamEvent[], ctx: BadgeContext): StepBadge | undefined {
  const end = parts.filter((e) => endingKinds.includes(e.kind)).at(-1)
  if (end) return kindBadge[end.kind](end, ctx)
  const holds = parts.filter((e) => e.kind === 'hold.set' || e.kind === 'hold.cleared')
  return holds.at(-1)?.kind === 'hold.set' ? badge('held', 'warning') : undefined
}

// waitsForYou: the part still waits for the owner (D5): a problem with no
// problem.resolved later in the step, a loaded prompt still open, or a
// proposal its card shows as open (EventCard).
function waitsForYou(e: StreamEvent, later: StreamEvent[], ctx: BadgeContext): boolean {
  switch (e.kind) {
    case 'problem.opened':
      return !later.some((x) => x.kind === 'problem.resolved')
    case 'prompt.posted': {
      const p = promptForEvent(e, ctx.prompts)
      return !!p && promptOpen(p)
    }
    case 'proposal':
      return !e.data.proposalState || e.data.proposalState === 'open'
    default:
      return false
  }
}

// What a round's line counts (groupSummary) instead of naming; runs are
// left out, a round is one run, and so is ci.started.
const countedKinds: StreamKind[] = ['push', 'ci', 'review', 'checkpoint']
const silentKinds: StreamKind[] = ['run.started', 'run.finished', 'ci.started']

// inARow drops a word repeated in a row.
const inARow = (list: string[]) => list.filter((w, i) => w !== list[i - 1])

const label = (e: StreamEvent) => kindBadge[e.kind](e, {}).label

// withNewestLabel ends a pair's line with its newest part's badge.
function withNewestLabel(head: string, parts: StreamEvent[]): string {
  const last = parts.at(-1)
  return last ? `${head} · ${label(last)}` : head
}

// storySummary is a story's line (D7): a round's counts and the words of
// its other parts, a pair's thing and its newest part's badge, the finish's
// parts. Event text is untrusted and stays plain text.
function storySummary(s: CockpitStep & { type: 'story' }): string {
  const parts = s.parts
  switch (s.story) {
    case 'round': {
      const counted = parts.filter((e) => countedKinds.includes(e.kind))
      const named = parts
        .filter((e) => !countedKinds.includes(e.kind) && !silentKinds.includes(e.kind))
        .map((e) => (e.kind === 'prompt.posted' ? 'question' : label(e)))
      const body = [...(counted.length ? [groupSummary(counted, '')] : []), ...inARow(named)].join(', ')
      const issue = s.issueIID != null ? `#${s.issueIID}` : 'Round'
      const has = (k: StreamKind) => parts.some((e) => e.kind === k)
      const head =
        s.round != null ? `${issue} · round ${s.round}` : has('run.started') && !has('run.finished') ? `${issue} · running` : issue
      return body ? `${head}: ${body}` : head
    }
    case 'release': {
      const version = parts.map((e) => e.data.version).filter(Boolean).at(-1)
      return withNewestLabel(version ? `Release ${version}` : 'Release', parts)
    }
    case 'pause': {
      const paused = parts.find((e) => e.kind === 'autopilot.paused')
      const reason = firstLine(paused?.data.reason) || firstLine(paused?.summary)
      return withNewestLabel(reason ? `Paused: ${reason}` : 'Paused', parts)
    }
    case 'prompt': {
      const posted = parts.find((e) => e.kind === 'prompt.posted') ?? parts[0]
      return withNewestLabel(firstLine(posted?.summary) || 'Question', parts)
    }
    case 'finish':
      return ['Milestone done', ...new Set(finishWords(parts))].join(' · ')
  }
}

// finishWords names the finish's parts in order: the final release
// ("released <version>" when it succeeded, else its badge; decided and
// started only until it ended), the retrospective, "<n> comments" for the
// bot's notes.
function finishWords(parts: StreamEvent[]): string[] {
  const notes = parts.filter((e) => e.kind === 'note').length
  const ended = parts.some((e) => e.kind === 'release.ended')
  return parts.flatMap((e) => {
    if (e.kind === 'autopilot') return []
    if (e.kind === 'note') return [`${notes} ${plural(notes, 'comment')}`]
    if (e.kind === 'release.ended' && e.data.state === 'Released' && e.data.version) return [`released ${e.data.version}`]
    if (ended && (e.kind === 'release.decided' || e.kind === 'release.started')) return []
    return [label(e)]
  })
}

// PartContext is what a part's line needs: the badge's context and the
// viewer's GitLab username.
export type PartContext = BadgeContext & { me?: string }

export type PartLine = { actor: StepActor; actorLabel: string; icon: string; summary: string; badge: StepBadge; at: string }

// partLine is one part's line in an opened story (D4): who acted (a note's
// author as Pilot, You or @user), the first line of its summary, its badge
// and its time. Pure; the text is untrusted and stays plain text.
export function partLine(e: StreamEvent, ctx: PartContext = {}): PartLine {
  let actor = eventActor(e)
  let actorLabel = actorLook[actor].label
  if (e.kind === 'note') {
    actor = e.data.bot ? 'pilot' : ctx.me && e.actor === ctx.me ? 'you' : 'person'
    actorLabel = actor === 'person' && e.actor ? `@${e.actor}` : actorLook[actor].label
  }
  const answered = e.kind === 'prompt.answered' ? promptAnsweredSummary(e, promptOfAnswer(e, ctx.prompts)) : ''
  const summary = (e.kind === 'note' && commentLine(e.data.body ?? '')) || firstLine(answered || e.summary) || e.kind
  return { actor, actorLabel, icon: actorLook[actor].icon, summary, badge: kindBadge[e.kind](e, ctx), at: e.at }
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

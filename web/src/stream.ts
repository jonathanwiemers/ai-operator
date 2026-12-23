import { plural } from './format.ts'
import type { GitLabStatus, ProjectDetail, PromptView, Stage, StreamEvent, StreamKind } from './types'

// Every kind is in one of two lists: pilot kinds (questions, pauses,
// what the pilot did, the owners' messages, decisions, lessons, the retrospective)
// or runtime kinds (runs, pushes, CI, reviews, merges). Mirrors internal/ui/stream.go.
export const pilotStreamKinds = [
  'prompt.posted',
  'prompt.answered',
  'prompt.closed',
  'needs',
  'autopilot',
  'autopilot.paused',
  'autopilot.resumed',
  'proposal',
  'pilot.writeFailed',
  'note',
  'chat.user',
  'chat.agent',
  'retrospective',
  'release.decided',
  'release.started',
  'release.ended',
  'milestone.started',
  'problem.opened',
  'problem.resolved',
  'hold.set',
  'hold.cleared',
  'pilot.acted',
  'decision.recorded',
  'lesson.proposed',
  'lesson.accepted',
  'lesson.dismissed',
  'lesson.expired',
] as const satisfies readonly StreamKind[]

export const runtimeStreamKinds = [
  'run.started',
  'run.finished',
  'push',
  'ci',
  'ci.started',
  'review',
  'merged',
  'closed',
  'item.skipped',
  'checkpoint',
] as const satisfies readonly StreamKind[]

// A StreamKind in neither list fails the type check here.
const coversStreamKind: Exclude<
  StreamKind,
  (typeof pilotStreamKinds)[number] | (typeof runtimeStreamKinds)[number]
> extends never
  ? true
  : false = true
void coversStreamKind

export const chatStreamKinds: StreamKind[] = ['chat.user', 'chat.agent']

// History kinds only: chat rows collide on id, so they need an explicit kinds=.
export const historyStreamKinds: StreamKind[] = [...pilotStreamKinds, ...runtimeStreamKinds].filter(
  (k) => !chatStreamKinds.includes(k),
)

// allStreamKinds is kinds= for every kind: with includeChat it names them
// all, chat.user and chat.agent among them (chat rows come only when named);
// without it none, so the API sends its history kinds.
export function allStreamKinds(includeChat: boolean): StreamKind[] | undefined {
  return includeChat ? [...historyStreamKinds, ...chatStreamKinds] : undefined
}

// streamEventKey dedupes history and chat rows whose numeric ids collide.
export function streamEventKey(e: Pick<StreamEvent, 'id' | 'kind'>): string {
  return `${e.kind.startsWith('chat.') ? 'chat' : 'event'}:${e.id}`
}

// Project rail status from board stage counts.
export type ProjectDot = 'running' | 'needs-you' | 'idle'

export function projectDot(stages: Partial<Record<Stage, number>> | undefined): ProjectDot {
  if ((stages?.working ?? 0) > 0) return 'running'
  const needs =
    (stages?.['needs-input'] ?? 0) + (stages?.failed ?? 0) + (stages?.blocked ?? 0)
  if (needs > 0) return 'needs-you'
  return 'idle'
}

export function projectNeedsYou(stages: Partial<Record<Stage, number>> | undefined): number {
  return (stages?.['needs-input'] ?? 0) + (stages?.failed ?? 0) + (stages?.blocked ?? 0)
}

export function projectStateLine(
  stages: Partial<Record<Stage, number>> | undefined,
  autopilot?: { phase: string; title?: string; waitingFor?: number }[],
): string {
  if ((stages?.working ?? 0) > 0) {
    const waiting = autopilot?.find((a) => a.waitingFor)
    if (waiting?.waitingFor) return `running #${waiting.waitingFor}`
    return `running · ${stages!.working} ${plural(stages!.working ?? 0, 'task')}`
  }
  const needs = projectNeedsYou(stages)
  if (needs > 0) {
    const paused = autopilot?.find((a) => a.phase === 'Paused')
    if (paused) return `paused · needs you`
    return `needs you · ${needs}`
  }
  return 'idle'
}

// Day divider label in the user's local timezone.
export function dayLabel(iso: string, now = Date.now()): string {
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return ''
  const today = new Date(now)
  const startToday = new Date(today.getFullYear(), today.getMonth(), today.getDate())
  const startThat = new Date(t.getFullYear(), t.getMonth(), t.getDate())
  const diffDays = Math.round((startToday.getTime() - startThat.getTime()) / 86400000)
  const weekday = t.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })
  if (diffDays === 0) return `Today · ${weekday}`
  if (diffDays === 1) return `Yesterday · ${weekday}`
  return weekday
}

export function sameLocalDay(a: string, b: string): boolean {
  const da = new Date(a)
  const db = new Date(b)
  if (Number.isNaN(da.getTime()) || Number.isNaN(db.getTime())) return false
  return (
    da.getFullYear() === db.getFullYear() &&
    da.getMonth() === db.getMonth() &&
    da.getDate() === db.getDate()
  )
}

// Cursor for "jump to end of day" on the activity strip.
export function dayEndCursor(dayYYYYMMDD: string): string {
  // Local end of day as RFC 3339; backend accepts t:<RFC3339>.
  const [y, m, d] = dayYYYYMMDD.split('-').map(Number)
  const end = new Date(y!, m! - 1, d!, 23, 59, 59, 999)
  return `t:${end.toISOString()}`
}

// mirroredPrompt matches the markers of the bot's comments that mirror a
// prompt (internal/marker Prompt) and its answer reply.
const mirroredPrompt = /<!-- ai-operator:prompt(?:-answer)?=Q\d+ /

// isMirroredPrompt: the note is the bot's mirror of a prompt (or of its
// answer); the stream shows the prompt card instead.
export function isMirroredPrompt(note: Pick<StreamEvent, 'kind' | 'data'>): boolean {
  return note.kind === 'note' && mirroredPrompt.test(note.data?.body ?? '')
}

// promptForEvent looks up the prompt a prompt.posted event is about in the
// milestone view's prompts; undefined when status dropped it (the event's
// summary line stands alone then).
export function promptForEvent(
  e: Pick<StreamEvent, 'kind' | 'data'>,
  prompts: PromptView[] | undefined,
): PromptView | undefined {
  if (e.kind !== 'prompt.posted') return undefined
  const id = e.data?.promptID
  return id ? prompts?.find((p) => p.id === id) : undefined
}

type ThreadGroup = {
  kind: 'thread'
  key: string
  at: string
  notes: StreamEvent[]
}

export type StreamItem =
  | { kind: 'event'; event: StreamEvent }
  | ThreadGroup

// Group notes on the same issue/MR: one card at the newest, notes chrono inside.
export function groupThreads(events: StreamEvent[]): StreamItem[] {
  const noteKey = (e: StreamEvent): string | null => {
    if (e.kind !== 'note') return null
    const noteable = e.data.noteable ?? (e.mergeRequestIID ? 'mr' : 'issue')
    const iid = noteable === 'mr' ? e.mergeRequestIID : e.issueIID
    if (iid == null) return null
    return `${e.namespace}/${e.project}/${noteable}/${iid}`
  }

  events = events.filter((e) => !isMirroredPrompt(e))
  const groups = new Map<string, StreamEvent[]>()
  for (const e of events) {
    const k = noteKey(e)
    if (!k) continue
    const list = groups.get(k)
    if (list) list.push(e)
    else groups.set(k, [e])
  }

  const emitted = new Set<string>()
  const out: StreamItem[] = []
  for (const e of events) {
    const k = noteKey(e)
    if (!k) {
      out.push({ kind: 'event', event: e })
      continue
    }
    if (emitted.has(k)) continue
    emitted.add(k)
    const notes = groups.get(k)!
    // Newest-first stream: place the group where the newest note sits.
    const chrono = [...notes].sort((a, b) => Date.parse(a.at) - Date.parse(b.at) || a.id - b.id)
    out.push({ kind: 'thread', key: k, at: chrono[chrono.length - 1]!.at, notes: chrono })
  }
  return out
}

export function heatLevel(events: number, max: number): 0 | 1 | 2 | 3 {
  if (events <= 0 || max <= 0) return 0
  const r = events / max
  if (r < 0.25) return 1
  if (r < 0.5) return 2
  return 3
}

// heatCellLabel is a heatmap cell's aria-label and tooltip: the date as the
// heatmap shows it (locale, short month) and the count, "12 Nov: 3 events" (the count is the stream events the cell colours by).
export function heatCellLabel(day: string, events: number, locale?: string): string {
  const date = new Date(day + 'T12:00:00').toLocaleDateString(locale, { day: 'numeric', month: 'short' })
  return `${date}: ${events} ${plural(events, 'event')}`
}

// heatSummary is the heatmap's text: the total and the busiest day.
export function heatSummary(days: { day: string; events: number }[], locale?: string): string {
  const total = days.reduce((a, d) => a + d.events, 0)
  if (!days.length || total === 0) return 'No activity in this range'
  const top = days.reduce((a, d) => (d.events > a.events ? d : a))
  return `${total} ${plural(total, 'event')} in ${days.length} days; busiest day ${heatCellLabel(top.day, top.events, locale)}`
}

// Stream notes (the Composer's note mode, docs/contributing/web-ui.md "Composer"): a comment
// on a milestone's tracking issue as /pilot …, or on a task's issue.
export type NoteTarget =
  | { type: 'pilot'; milestoneIID: number; title: string; trackingIssueIID?: number }
  | { type: 'task'; task: string; issueIID: number; title: string }

// noteTargets are the pilots of the milestones with a running or paused
// autopilot, the preferred milestone's first (also without one), then the
// project's tasks with an issue.
export function noteTargets(project: ProjectDetail | null, preferMilestone?: number): NoteTarget[] {
  if (!project) return []
  const out: NoteTarget[] = []
  const ms = project.milestones
  const ordered = preferMilestone
    ? [...ms.filter((m) => m.iid === preferMilestone), ...ms.filter((m) => m.iid !== preferMilestone)]
    : ms
  for (const m of ordered) {
    if (!m.trackingIssueIID && !m.spec) continue
    const phase = m.spec?.status.autopilot?.phase
    if (preferMilestone !== m.iid && phase !== 'Running' && phase !== 'Paused') continue
    out.push({ type: 'pilot', milestoneIID: m.iid, title: m.title, trackingIssueIID: m.trackingIssueIID })
  }
  for (const t of [...ms.flatMap((m) => m.tasks), ...project.unplanned]) {
    if (t.issue) out.push({ type: 'task', task: t.name, issueIID: t.issue.iid, title: t.issue.title })
  }
  return out
}

function sameNoteTarget(a: NoteTarget, b: NoteTarget): boolean {
  if (a.type === 'pilot' && b.type === 'pilot') return a.milestoneIID === b.milestoneIID
  if (a.type === 'task' && b.type === 'task') return a.task === b.task
  return false
}

// keepNoteTarget keeps the picked target while it is still offered, else
// takes the first.
export function keepNoteTarget(list: NoteTarget[], current: NoteTarget | null): NoteTarget | null {
  if (!list.length) return null
  if (current && list.some((t) => sameNoteTarget(t, current))) return current
  return list[0]!
}

// noteDisabledReason is why the composer cannot post: GitLab is not
// connected (or loading), the roles may not comment, or there is no
// target. Empty when it can post.
export function noteDisabledReason(status: GitLabStatus | null, steer: boolean | undefined, targets: number): string {
  if (!status) return 'Loading…'
  if (!status.connected && status.login) return 'Connect GitLab to post.'
  if (!status.connected) return 'GitLab is not set up for your user here.'
  if (steer === false) return 'Your roles may not post comments on this project.'
  if (!targets) return 'No pilot or issue to post to yet.'
  return ''
}

export function noteHint(t: NoteTarget | null): string {
  if (!t) return 'Pick where to post'
  if (t.type === 'pilot') {
    const track = t.trackingIssueIID ? `tracking issue #${t.trackingIssueIID}` : `milestone %${t.milestoneIID}`
    return `Posts on ${track} as /pilot … in your GitLab name`
  }
  return `Comment on #${t.issueIID}; start with /agent to start a run`
}

export function noteTargetLabel(t: NoteTarget | null): string {
  if (!t) return '→ Pick target'
  if (t.type === 'pilot') return `→ Pilot · ${t.title}`
  return `→ #${t.issueIID} ${t.title}`
}

export function notePlaceholder(t: NoteTarget | null): string {
  return t?.type === 'pilot' ? 'Message the pilot…  /  for commands' : 'Comment…  /  for commands'
}

export interface SlashSuggestion {
  cmd: string
  hint: string
}

export const slashSuggestions: SlashSuggestion[] = [
  { cmd: '/pilot pause', hint: 'stop starting and merging' },
  { cmd: '/pilot resume', hint: 'resume starting and merging' },
  { cmd: '/pilot skip #', hint: 'skip a planned issue' },
  { cmd: '/agent use claude opus high', hint: 'model for the target issue' },
  { cmd: '/agent effort high', hint: 'effort for the next run' },
  { cmd: '/agent revisit ', hint: 'change a recorded decision' },
  { cmd: 'yes P', hint: "accept the pilot's proposal" },
]

// slashOpens: the commands menu shows while the body is a lone /word or
// the start of "yes P".
export function slashOpens(body: string): boolean {
  return /^\/\S*$/.test(body) || /^yes P?$/.test(body)
}

// slashPick is the body after picking a command: a space to go on, unless
// it ends in one or in "#".
export function slashPick(cmd: string): string {
  return cmd.endsWith(' ') || cmd.endsWith('#') ? cmd : `${cmd} `
}

// The % reference menu's opening and picking, beside the / menu's.
export { refItems, refPick, refQuery, type RefItem, type RefItemSource } from './refMenu.ts'

// Cockpit (R9): every kind is pinned (open problems, proposals and
// questions; the open card is pinned from the views, the event stays in the
// time stream as its history), shown, or folded into one-line groups. A
// Record over StreamKind fails the type check on a new kind.
type CockpitClass = 'pinned' | 'shown' | 'folded'

export const cockpitClass: Record<StreamKind, CockpitClass> = {
  'prompt.posted': 'pinned',
  proposal: 'pinned',
  'problem.opened': 'pinned',
  needs: 'pinned',
  'pilot.acted': 'shown',
  'pilot.writeFailed': 'shown',
  'chat.user': 'shown',
  'chat.agent': 'shown',
  note: 'shown',
  merged: 'shown',
  closed: 'shown',
  autopilot: 'shown',
  'autopilot.paused': 'shown',
  'autopilot.resumed': 'shown',
  'release.decided': 'shown',
  'release.started': 'shown',
  'release.ended': 'shown',
  'milestone.started': 'shown',
  'decision.recorded': 'shown',
  'lesson.proposed': 'shown',
  'lesson.accepted': 'shown',
  'lesson.dismissed': 'shown',
  'lesson.expired': 'shown',
  retrospective: 'shown',
  'problem.resolved': 'shown',
  'prompt.answered': 'shown',
  'prompt.closed': 'shown',
  'hold.set': 'shown',
  'hold.cleared': 'shown',
  'item.skipped': 'shown',
  'run.started': 'folded',
  'run.finished': 'folded',
  push: 'folded',
  ci: 'folded',
  'ci.started': 'folded',
  review: 'folded',
  checkpoint: 'folded',
}

// The kinds an issue's round holds (cockpitFeed, scopes milestone and
// project): everything of one issue from one agent run up to its next. A
// Record over StreamKind fails the type check on a new kind.
export const roundKind: Record<StreamKind, boolean> = {
  'run.started': true,
  'run.finished': true,
  push: true,
  checkpoint: true,
  ci: true,
  'ci.started': true,
  review: true,
  'hold.set': true,
  'hold.cleared': true,
  'pilot.acted': true,
  'pilot.writeFailed': true,
  'problem.opened': true,
  'problem.resolved': true,
  needs: true,
  'prompt.posted': true,
  'prompt.answered': true,
  'prompt.closed': true,
  'decision.recorded': true,
  proposal: true,
  merged: true,
  closed: true,
  'item.skipped': true,
  'chat.user': false,
  'chat.agent': false,
  note: false,
  autopilot: false,
  'autopilot.paused': false,
  'autopilot.resumed': false,
  'release.decided': false,
  'release.started': false,
  'release.ended': false,
  'milestone.started': false,
  'lesson.proposed': false,
  'lesson.accepted': false,
  'lesson.dismissed': false,
  'lesson.expired': false,
  retrospective: false,
}

// trackingIssues maps each milestone (namespace/project/milestoneIID) to its
// tracking issue: the issueIID of its autopilot events in the stream. Pure.
function trackingIssues(events: StreamEvent[]): Map<string, number> {
  const out = new Map<string, number>()
  for (const e of events) {
    if (e.kind === 'autopilot' && e.issueIID != null) out.set(`${e.namespace}/${e.project}/${e.milestoneIID ?? ''}`, e.issueIID)
  }
  return out
}

type PairStory = 'release' | 'pause' | 'prompt' | 'finish'
const isRelease = (k: StreamKind) => k === 'release.decided' || k === 'release.started' || k === 'release.ended'
const noteable = (e: StreamEvent) => e.data.noteable ?? (e.mergeRequestIID ? 'mr' : 'issue')

// storyBuckets maps each event of a pair or of a milestone's finish to its
// story and bucket (cockpitFeed, scopes milestone and project); events in
// no bucket are left out. Each event gets one bucket, the finish first:
//   - finish: from a milestone's first loaded autopilot Done, every Done,
//     its retrospective, its final releases (data.final; all events of a
//     releaseID one of which is final), and the bot's notes on its tracking
//     issue at or after Done. No Done, no finish;
//   - release: release events of one (project, releaseID);
//   - pause: an autopilot.paused and the milestone's autopilot phase events
//     after it, up to and including the next autopilot.resumed;
//   - prompt: prompt events without an issue, by (project, promptID).
// Notes carry no milestone, so a note finds its milestone by its tracking
// issue. Pure.
function storyBuckets(stream: StreamEvent[], tracking: Map<string, number>): Map<StreamEvent, { story: PairStory; id: string }> {
  const oldest = [...stream].reverse()
  const proj = (e: StreamEvent) => `${e.namespace}/${e.project}`
  const msOf = (e: StreamEvent) =>
    e.kind === 'note'
      ? [...tracking].find(([k, iid]) => iid === e.issueIID && noteable(e) === 'issue' && k.startsWith(`${proj(e)}/`))?.[0]
      : `${proj(e)}/${e.milestoneIID ?? ''}`
  const rel = (e: StreamEvent) => (e.data.releaseID ? `${proj(e)}/${e.data.releaseID}` : undefined)
  const isDone = (e: StreamEvent) => e.kind === 'autopilot' && e.data.phase === 'Done'

  const done = new Map<string, number>()
  for (const e of oldest) if (isDone(e) && !done.has(msOf(e)!)) done.set(msOf(e)!, Date.parse(e.at))
  const finalRelease = new Set<string>()
  for (const e of oldest) if (isRelease(e.kind) && e.data.final && done.has(msOf(e)!) && rel(e)) finalRelease.add(rel(e)!)
  const inFinish = (e: StreamEvent, ms: string | undefined) => {
    const at = ms == null ? undefined : done.get(ms)
    if (at == null) return false
    if (isDone(e) || e.kind === 'retrospective') return true
    if (isRelease(e.kind)) return !!e.data.final || finalRelease.has(rel(e) ?? '')
    return e.kind === 'note' && !!e.data.bot && Date.parse(e.at) >= at
  }

  const out = new Map<StreamEvent, { story: PairStory; id: string }>()
  const pauses = new Map<string, string>()
  for (const e of oldest) {
    const ms = msOf(e)
    if (inFinish(e, ms)) {
      out.set(e, { story: 'finish', id: `finish:${ms}` })
      continue
    }
    const r = rel(e)
    if (isRelease(e.kind) && r) {
      out.set(e, { story: 'release', id: `release:${r}` })
      continue
    }
    if (ms != null && e.kind === 'autopilot.paused' && !pauses.has(ms)) pauses.set(ms, `pause:${streamEventKey(e)}`)
    const p = ms == null ? undefined : pauses.get(ms)
    if (p && (e.kind === 'autopilot.paused' || e.kind === 'autopilot' || e.kind === 'autopilot.resumed')) {
      out.set(e, { story: 'pause', id: p })
      if (e.kind === 'autopilot.resumed') pauses.delete(ms!)
      continue
    }
    const promptID = e.data.promptID
    if (e.kind.startsWith('prompt.') && e.issueIID == null && promptID) out.set(e, { story: 'prompt', id: `prompt:${proj(e)}/${promptID}` })
  }
  return out
}

// Across all projects only merges and milestone state are shown.
const allScopeShown: StreamKind[] = [
  'merged',
  'closed',
  'autopilot',
  'autopilot.paused',
  'autopilot.resumed',
  'release.decided',
  'release.started',
  'release.ended',
  'milestone.started',
  'retrospective',
]

export type CockpitScope = 'milestone' | 'project' | 'all'

// Who acted in a Cockpit step. A Record over StreamKind fails the type
// check on a new kind.
// person is another GitLab user, the author of a comment step (its author).
export type StepActor = 'you' | 'pilot' | 'operator' | 'agent' | 'ci' | 'person'

// eventActor is who acted in e: the operator when it took a timed answer,
// else the kind's actor.
export function eventActor(e: Pick<StreamEvent, 'kind' | 'data'>): StepActor {
  if (e.kind === 'prompt.answered' && e.data?.via === 'timeout') return 'operator'
  return streamActor[e.kind]
}

export const streamActor: Record<StreamKind, StepActor> = {
  'chat.user': 'you',
  note: 'you',
  'prompt.answered': 'you',
  'lesson.accepted': 'you',
  'lesson.dismissed': 'you',
  'pilot.acted': 'pilot',
  'pilot.writeFailed': 'pilot',
  'chat.agent': 'pilot',
  proposal: 'pilot',
  'decision.recorded': 'pilot',
  autopilot: 'operator',
  'autopilot.paused': 'operator',
  'autopilot.resumed': 'operator',
  'hold.set': 'operator',
  'hold.cleared': 'operator',
  'problem.opened': 'operator',
  'problem.resolved': 'operator',
  needs: 'operator',
  'prompt.posted': 'operator',
  'prompt.closed': 'operator',
  'release.decided': 'operator',
  'release.started': 'operator',
  'release.ended': 'operator',
  'milestone.started': 'operator',
  'lesson.proposed': 'operator',
  'lesson.expired': 'operator',
  retrospective: 'operator',
  'item.skipped': 'operator',
  'run.started': 'agent',
  'run.finished': 'agent',
  push: 'agent',
  checkpoint: 'agent',
  ci: 'ci',
  'ci.started': 'ci',
  review: 'ci',
  merged: 'ci',
  closed: 'ci',
}

// One step of the Cockpit feed. at is the time of its newest part.
export type CockpitStep = {
  key: string
  at: string
  actor: StepActor
  namespace: string
  project: string
  milestoneIID?: number
  issueIID?: number
  // queue: the step's task is the loose issues queue or its pilot.
  queue?: boolean
} & (
  | { type: 'event'; event: StreamEvent }
  | { type: 'message'; message: StreamEvent; answers: StreamEvent[] }
  | { type: 'group'; events: StreamEvent[]; summary: string }
  | { type: 'notes'; notes: StreamEvent[]; author?: string }
  // parts oldest first; round is a round's number, absent when unknown.
  | { type: 'story'; story: 'round' | 'release' | 'pause' | 'prompt' | 'finish'; parts: StreamEvent[]; round?: number }
)

const stepPlace = (e: StreamEvent) => ({
  namespace: e.namespace,
  project: e.project,
  ...(e.milestoneIID != null && { milestoneIID: e.milestoneIID }),
  ...(e.issueIID != null && { issueIID: e.issueIID }),
  ...(e.queue && { queue: true }),
})

// cockpitFeed turns a stream (newest first, all loaded pages) into the
// Cockpit's one feed of steps, newest first; ties keep the stream order.
// An owner message (chat.user) and the pilot's answers to it (replyTo) are
// one step at its newest part. Folded kinds of one (project, milestone,
// issue) join one group until a step of their own of the same key breaks it;
// steps of other keys in between do not. With scope 'all' only
// allScopeShown kinds (and chat) are steps of their own, the rest folds per
// project. issue keeps only the steps of that issue. A comment thread's
// actor is its newest note's author: pilot for the bot account, you for me
// (the viewer's GitLab username), else person with its author.
// With scopes milestone and project, the roundKind events of one
// issue that is not its milestone's tracking issue form rounds instead: a
// run.started opens one, and every later round event of the issue joins it
// up to the issue's next run.started; events before the first loaded run
// form a round of their own. A round part breaks the open group of its key.
// Before rounds, storyBuckets takes the events of pairs (release, pause,
// prompt) and of a milestone's finish: one story step per bucket, keyed by
// its first part, actor that part's. Events of the tracking issue in no
// bucket stay alone. Pure.
export function cockpitFeed(
  events: StreamEvent[],
  opts: { scope?: CockpitScope; issue?: number; me?: string } = {},
): CockpitStep[] {
  const scope = opts.scope ?? 'milestone'
  const stream = events.filter((e) => !isMirroredPrompt(e))
  const index = new Map(stream.map((e, i) => [e, i]))
  const pos = (e: StreamEvent) => index.get(e)!
  const isChat = (k: StreamKind) => k === 'chat.user' || k === 'chat.agent'
  const shown = (k: StreamKind) =>
    isChat(k) || (scope === 'all' ? allScopeShown.includes(k) : cockpitClass[k] !== 'folded')
  const foldKey = (e: StreamEvent) =>
    scope === 'all'
      ? `${e.namespace}/${e.project}`
      : `${e.namespace}/${e.project}/${e.milestoneIID ?? ''}/${e.issueIID ?? ''}`

  // pos is the stream index of the step's newest part, for ties.
  const steps: { step: CockpitStep; pos: number }[] = []
  const messages = new Map<number, { step: CockpitStep & { type: 'message' }; pos: number }>()
  for (const e of stream) {
    if (e.kind !== 'chat.user') continue
    const s = { step: { type: 'message' as const, key: streamEventKey(e), at: e.at, actor: 'you' as const, ...stepPlace(e), message: e, answers: [] }, pos: pos(e) }
    messages.set(e.id, s)
    steps.push(s)
  }

  const open = new Map<string, { step: CockpitStep & { type: 'group' }; pos: number }>()
  const fold = (e: StreamEvent) => {
    const key = foldKey(e)
    const g = open.get(key)
    if (g) {
      g.step.events.push(e)
      g.step.at = e.at
      g.pos = pos(e)
      return
    }
    const place = scope === 'all' ? { namespace: e.namespace, project: e.project } : stepPlace(e)
    const s = { step: { type: 'group' as const, key: `group:${key}/${streamEventKey(e)}`, at: e.at, actor: 'agent' as const, ...place, events: [e], summary: '' }, pos: pos(e) }
    open.set(key, s)
    steps.push(s)
  }

  // Each issue's rounds, oldest first, by fold key.
  type Round = { step: CockpitStep & { type: 'story' }; pos: number }
  const rounds = new Map<string, Round[]>()
  const tracking = scope !== 'all' ? trackingIssues(stream) : undefined
  const roundKey = (e: StreamEvent) =>
    tracking && roundKind[e.kind] && e.issueIID != null && tracking.get(`${e.namespace}/${e.project}/${e.milestoneIID ?? ''}`) !== e.issueIID
      ? foldKey(e)
      : undefined
  const joinRound = (key: string, e: StreamEvent) => {
    open.delete(key)
    const list = rounds.get(key) ?? []
    rounds.set(key, list)
    const r = list.at(-1)
    if (r && e.kind !== 'run.started') {
      r.step.parts.push(e)
      r.step.at = e.at
      r.pos = pos(e)
      return
    }
    const s = { step: { type: 'story' as const, story: 'round' as const, key: `story:round:${streamEventKey(e)}`, at: e.at, actor: 'agent' as const, ...stepPlace(e), parts: [e] }, pos: pos(e) }
    list.push(s)
    steps.push(s)
  }

  // Pairs and finishes, oldest first: a story per bucket, keyed by its first part.
  const buckets = tracking ? storyBuckets(stream, tracking) : new Map<StreamEvent, never>()
  const pairs = new Map<string, { step: CockpitStep & { type: 'story' }; pos: number }>()
  for (const e of [...stream].reverse()) {
    const b = buckets.get(e)
    if (!b) continue
    const p = pairs.get(b.id)
    if (p) {
      p.step.parts.push(e)
      p.step.at = e.at
      p.pos = pos(e)
      continue
    }
    const s = { step: { type: 'story' as const, story: b.story, key: `story:${b.story}:${streamEventKey(e)}`, at: e.at, actor: eventActor(e), ...stepPlace(e), parts: [e] }, pos: pos(e) }
    pairs.set(b.id, s)
    steps.push(s)
  }

  // Oldest first, so groups and answers grow in time order. A bucketed note
  // leaves its thread; the rest of the thread stays a notes step.
  for (const item of groupThreads(stream.filter((e) => e.kind !== 'note' || !buckets.has(e))).reverse()) {
    if (item.kind === 'thread') {
      if (scope === 'all') {
        item.notes.forEach(fold)
        continue
      }
      const first = item.notes[0]!
      open.delete(foldKey(first))
      const newest = item.notes.at(-1)!
      const actor: StepActor = newest.data.bot ? 'pilot' : opts.me && newest.actor === opts.me ? 'you' : 'person'
      steps.push({
        step: {
          type: 'notes',
          key: item.key,
          at: item.at,
          actor,
          ...stepPlace(first),
          notes: item.notes,
          ...(actor === 'person' && newest.actor && { author: newest.actor }),
        },
        pos: Math.min(...item.notes.map(pos)),
      })
      continue
    }
    const e = item.event
    if (buckets.has(e)) {
      open.delete(foldKey(e))
      continue
    }
    const rk = roundKey(e)
    if (rk) {
      joinRound(rk, e)
      continue
    }
    if (!shown(e.kind)) {
      fold(e)
      continue
    }
    open.delete(foldKey(e))
    if (e.kind === 'chat.user') continue
    const m = e.kind === 'chat.agent' && e.data.replyTo != null ? messages.get(e.data.replyTo) : undefined
    if (m) {
      m.step.answers.push(e)
      if (Date.parse(e.at) >= Date.parse(m.step.at)) {
        m.step.at = e.at
        m.pos = pos(e)
      }
      continue
    }
    steps.push({ step: { type: 'event', key: streamEventKey(e), at: e.at, actor: eventActor(e), ...stepPlace(e), event: e }, pos: pos(e) })
  }

  for (const list of rounds.values()) numberRounds(list.map((r) => r.step))
  const isCI = (e: StreamEvent) => e.kind === 'ci' || e.kind === 'ci.started' || e.kind === 'review'
  for (const { step } of steps) {
    if (step.type === 'story' && step.parts.some(isCI)) step.actor = 'ci'
    if (step.type !== 'group') continue
    step.summary = groupSummary(step.events, scope === 'all' ? step.project : undefined)
    if (step.events.some(isCI)) step.actor = 'ci'
  }
  return steps
    .sort((a, b) => Date.parse(b.step.at) - Date.parse(a.step.at) || a.pos - b.pos)
    .map((s) => s.step)
    .filter((s) => opts.issue == null || s.issueIID === opts.issue)
}

// numberRounds numbers one issue's rounds (oldest first): a round by its
// run.finished's runCount; a running round (a run.started, no run.finished
// yet) by the previous round's number + 1 when that has one; else none. It
// never counts loaded runs, so an older page changes no newer number.
function numberRounds(rounds: { parts: StreamEvent[]; round?: number }[]) {
  let prev: number | undefined
  for (const r of rounds) {
    const finished = r.parts.find((e) => e.kind === 'run.finished')
    const n = finished ? finished.data.runCount : r.parts[0]?.kind === 'run.started' && prev != null ? prev + 1 : undefined
    if (n != null) r.round = n
    prev = n
  }
}

// groupSummary is a folded group's line, "#712 · 3 runs, 2 CI rounds,
// review clean": runs count run.started, or run.finished when the group has
// none (a lone finished run), CI rounds ci (not ci.started); the review is the
// last one's verdict. Parts with zero are left out. The prefix is the
// project (scope 'all'), else the issue, else the milestone.
export function groupSummary(events: StreamEvent[], projectName?: string): string {
  const count = (k: StreamKind) => events.filter((e) => e.kind === k).length
  const parts: string[] = []
  const runs = count('run.started') || count('run.finished')
  if (runs) parts.push(`${runs} ${plural(runs, 'run')}`)
  const pushes = count('push')
  if (pushes) parts.push(`${pushes} ${plural(pushes, 'push', 'pushes')}`)
  const ci = count('ci')
  if (ci) parts.push(`${ci} CI ${plural(ci, 'round')}`)
  const review = [...events].reverse().find((e) => e.kind === 'review')
  if (review) {
    const blocking = review.data?.blocking ?? 0
    if (blocking > 0) parts.push(`review: ${blocking} ${plural(blocking, 'finding')}`)
    else if (review.data?.reviewErrors) parts.push('review with errors')
    else parts.push('review clean')
  }
  const checkpoints = count('checkpoint')
  if (checkpoints) parts.push(`${checkpoints} ${plural(checkpoints, 'checkpoint')}`)
  if (!parts.length) parts.push(`${events.length} ${plural(events.length, 'event')}`)

  const first = events[0]
  const prefix =
    projectName ??
    (first?.issueIID != null ? `#${first.issueIID}` : first?.milestoneIID != null ? `%${first.milestoneIID}` : first?.project)
  return prefix ? `${prefix} · ${parts.join(', ')}` : parts.join(', ')
}

// cockpitStreamQuery is GET /stream's query for a Cockpit's scope (one
// milestone, a project's milestones, or everything without a namespace):
// all kinds, the chat kinds only with the chat feature (their ids collide
// with history ids, so they are named explicitly), the search, a cursor.
export function cockpitStreamQuery(
  scope: { namespace?: string; name?: string; milestoneIID?: number },
  opts: { chat?: boolean; q?: string; before?: string; after?: string } = {},
): URLSearchParams {
  const params = new URLSearchParams()
  if (scope.namespace && scope.name) {
    params.set('project', `${scope.namespace}/${scope.name}`)
    if (scope.milestoneIID) params.set('milestone', String(scope.milestoneIID))
  }
  params.set('kinds', [...historyStreamKinds, ...(opts.chat ? chatStreamKinds : [])].join(','))
  const q = opts.q?.trim()
  if (q) params.set('q', q)
  if (opts.before) params.set('before', opts.before)
  if (opts.after) params.set('after', opts.after)
  params.set('limit', '50')
  return params
}

// chatAnswer is the pilot's complete answer to the chat message id among
// events: the chat.agent whose replyTo is id (a reply still being written
// has no replyTo). After a send from the Cockpit composer the Cockpit
// refreshes its newest events until it is there (useCockpitStream's
// expectAnswer), so another message's answer never counts.
export function chatAnswer<E extends Pick<StreamEvent, 'kind' | 'data'>>(events: E[], id: number): E | undefined {
  return events.find((e) => e.kind === 'chat.agent' && e.data.replyTo === id)
}

// What a card of the live map says (docs/specs/desk-live-map.spec.md): its
// words, its colour and its links, for every kind of card. What goes on in a
// project, a milestone, an issue or an agent has the words and colours of the
// other pages (workState.ts, projectState.ts).
// Titles and reasons are untrusted text: the components print them as text.
import type { CIState } from '../types'
import type { CIJobs } from '../generated/api'
import type { InboxItem, MapAgentInfo, MapCard, MapLink, MapProblem, MapRole, PlanChange, PlanRequirement, StateRun, WorkState } from '../generated/views'
import { clockTime, durationShort, plural, relTime, stageInfo, type Tone } from '../format.ts'
import { asksLine } from '../needText.ts'
import { pastLine, type AnyCard } from './past.ts'
import { jobsDone, jobsLine, jobsTogether, jobsWords } from './jobs.ts'
import { milestoneLine, pausedInCI, rowWork, stateLine } from '../projectState.ts'
import { capital, fixedLine, isSlow, mergesItself, shownState, stateColor, stateWord, stepWords, wasHeld, workLine, type Shown, type StateKind } from '../workState.ts'

interface Fact {
  label: string
  text: string
  // code: one may copy it, so it is monospace.
  code?: boolean
}

// Mark is the sign of a card's state, one shape each, so the colour is never
// the only thing that tells.
export type Mark = 'needs' | 'run' | 'slow' | 'done' | 'fail' | 'pause' | 'off' | 'wait' | 'idle'

export interface CardText {
  // kind and ref name the card: "Issue", "#77".
  kind: string
  ref: string
  title: string
  // word is its state in a word, tone its colour, mark its sign. A card that
  // needs an owner needs you, whatever its state is.
  word: string
  tone: Tone
  mark: Mark
  line: string
  facts: Fact[]
  // change is what the planner's or the owner's last change did to a draft or a
  // requirement: New or Changed.
  change?: string
  // jobs says the CI jobs of a pipeline, of an issue in CI and of a release, for
  // the name of its card.
  jobs?: string
}

const roles: Record<MapRole, string> = {
  implement: 'Implementer',
  plan: 'Planner of the milestone',
  pilot: 'Pilot',
  queue: 'Loose issues queue',
  dependencies: 'Dependency updates',
  lessons: 'Lessons',
  planner: 'Planner',
}

// shortRole says the same where that does not fit.
const shortRole: Partial<Record<MapRole, string>> = { plan: 'Planner', queue: 'Queue', dependencies: 'Updates' }
export const roleNames = (role: MapRole | undefined): string[] => (role ? [roles[role], shortRole[role] ?? '', 'Agent'].filter(Boolean) : [])

const kinds: Record<AnyCard['kind'], string> = {
  project: 'Project',
  milestone: 'Milestone',
  issue: 'Issue',
  release: 'Release',
  mergeRequest: 'Merge request',
  agent: 'Agent',
  pipeline: 'CI',
  plan: 'Plan',
  queue: 'Loose issues',
  draft: 'Draft',
  requirement: 'Requirement',
  month: 'Month',
  past: 'Milestone',
}

// ciWords is what a merge request says of its pipeline.
const ciWords: Record<CIState, string> = {
  Pending: 'CI runs',
  Running: 'CI runs',
  Fixing: 'CI is being fixed',
  Success: 'CI passed',
  Failed: 'CI failed',
  BaseFailing: 'Default branch is broken',
  Canceled: 'CI was canceled',
  None: 'Open',
}

const words: Record<MapCard['state'], [string, Tone]> = {
  running: ['Running', 'progress'],
  slow: ['Slow', 'progress'],
  overdue: ['Overdue', 'danger'],
  waiting: ['Waiting', 'neutral'],
  paused: ['Paused', 'neutral'],
  failed: ['Failed', 'danger'],
  done: ['Done', 'success'],
  idle: ['Idle', 'muted'],
  needsYou: ['Needs you', 'warning'],
}

const span = (from: string | undefined, now: number) => (from ? durationShort(Math.max(0, (now - Date.parse(from)) / 1000)) : '')

// ciRuns says it whole, since a tile has no room for the word In CI beside the time:
// how far its jobs are, where they are known.
const ciRuns = (time: string, jobs: string) => (jobs ? [jobs, time.replace(/^For /, '')].filter(Boolean).join(' · ') : ['The pipeline runs', time.toLowerCase()].filter(Boolean).join(' '))

// ciLine is the line of an issue in CI: that of a held one says that it is fixed.
export const ciLine = (s: Shown<WorkState>, now: number, jobs?: CIJobs): string => (s.held ? fixedLine(s.wait, jobsDone(jobs)) : ciRuns(workLine(s, now), jobsLine(jobs)))

// doneWords is how many finished milestones a project or a month has.
export const doneWords = (n: number): string => `${n} done`

export function describe(c: AnyCard, now: number): CardText {
  // A page left open over an update may get a kind or a state it does not know.
  const [word, tone] = words[c.state] ?? [c.state, 'neutral']
  const out: CardText = { kind: kinds[c.kind] ?? 'Card', ref: '', title: c.title, word, tone, mark: 'wait', line: '', facts: [] }
  const fact = (label: string, text: string | number | undefined, code?: boolean) => {
    if (text !== undefined && text !== '') out.facts.push({ label, text: String(text), ...(code && { code }) })
  }
  const jobs = jobsTogether(c.pipelines)
  const state = (s: StateKind) => Object.assign(out, { word: stateWord[s], tone: s === 'idle' ? 'muted' : stateColor[s] })
  if (c.projectInfo) {
    const s = shownState(c.projectInfo.state, now)
    state(s.state)
    out.line = stateLine(s, now)
    fact('Milestone', milestoneLine(s))
    fact('GitLab', c.projectInfo.path, true)
  }
  if (c.milestoneInfo) {
    const m = c.milestoneInfo
    if (c.kind === 'milestone') {
      out.ref = `%${c.iid}`
      out.line = m.total ? `${m.merged} of ${m.total} merged` : c.state === 'waiting' ? 'Its issues come later' : 'Not planned yet'
      if (m.position && c.state === 'waiting') fact('In the queue', `${m.position}.`)
    } else out.line = `${m.total} open`
    const work = rowWork(m.state, m.work)
    if (work) fact('Now', stateLine(shownState(work, now), now))
    if (pausedInCI(m.state, m.work)) state('inCI')
    else {
      if (m.pausedSince) fact('Paused for', span(m.pausedSince, now))
      fact('Reason', m.pausedReason)
    }
  }
  if (c.pastInfo) {
    out.ref = `%${c.iid}`
    out.line = pastLine(c, now)
  }
  if (c.monthInfo) out.word = doneWords(c.monthInfo.count)
  if (c.issueInfo) {
    const i = c.issueInfo
    out.ref = `#${c.iid}`
    const s = i.work && shownState(i.work, now)
    if (i.state === 'merged') out.word = 'Merged'
    else if (i.state === 'closed' || (i.state === 'skipped' && !s)) Object.assign(out, { word: capital(i.state), tone: 'muted' })
    else if (s) state(s.state)
    else if (i.hold) out.word = 'Held'
    else if (i.stage) out.word = stageInfo[i.stage].label
    if (c.state === 'done') out.line = [i.mergeRequestIID ? `!${i.mergeRequestIID}` : '', i.mergedAt ? relTime(i.mergedAt, now) : ''].filter(Boolean).join(' · ')
    else if (s && s.wait?.kind !== 'dependency') {
      out.line = s.state === 'inCI' ? ciLine(s, now, jobs) : workLine(s, now)
      if (s.state === 'inCI') out.jobs = jobsWords(jobs)
      if (s.held) {
        fact('Next', mergesItself)
        fact('Before', plain(wasHeld(s.held)))
      }
      fact('Reason', i.hold)
    } else if (i.hold) out.line = i.hold
    else if (i.waitsFor?.length) out.line = `After ${i.waitsFor.map((n) => `#${n}`).join(', ')}`
    else if (i.stage) out.line = stageInfo[i.stage].hint
    else out.line = 'Not started'
  }
  if (c.releaseInfo) {
    const r = c.releaseInfo
    out.word = releaseWords[r.state] ?? r.state
    out.line = [jobsLine(jobs), r.afterIssue ? `After #${r.afterIssue}` : ''].filter(Boolean).join(' · ')
    out.jobs = jobsWords(jobs)
    fact('Why', r.why)
    fact('Result', r.reason)
  }
  if (c.mergeInfo) {
    const m = c.mergeInfo
    out.ref = `!${c.iid}`
    out.word = ciWords[m.ci || 'None'] ?? 'Open'
    out.line = m.companion ? `In ${m.companion}` : ''
    fact('Failed jobs', m.failedJobs?.join(', '), true)
  }
  if (c.agentInfo) {
    const a = c.agentInfo
    out.kind = roles[a.role]
    out.ref = c.iid ? `#${c.iid}` : ''
    const run = runOf(a, now)
    if (run) {
      state(run.state)
      out.line = workLine({ state: run.state, run }, now)
    } else {
      if (c.state === 'running') out.word = stateWord.working
      out.line = [a.since ? `For ${span(a.since, now)}` : '', a.step ? stepWords(a.step) : ''].filter(Boolean).join(' · ')
    }
    if (a.noTranscript) out.line ||= 'Its work has no transcript here'
    const act = a.activity
    if (act?.thinking) fact('Now', 'Thinking')
    else if (act?.since) fact('Now', `${act.tool ? `${act.tool}, ` : 'One command, '}for ${span(act.since, now)}`)
    fact('Command', act?.command, true)
    if (a.restarts) fact('Restarts', a.restarts)
  }
  if (c.kind === 'pipeline') {
    out.word = 'Running'
    out.jobs = jobsWords(jobs)
    out.line = out.jobs || 'The merge request turns green or red when it ends'
  }
  if (c.planInfo) {
    const p = c.planInfo
    out.word = p.phase
    out.line = p.drafts.length ? `${p.drafts.length} ${plural(p.drafts.length, 'draft')}` : 'No draft yet'
    fact('Drafts', p.drafts.join(', '))
    if (p.openDecisions) fact('Open decisions', p.openDecisions)
  }
  const wanted = c.draftInfo ?? c.requirementInfo
  if (wanted) {
    out.word = c.state === 'done' ? 'Created' : c.draftInfo?.creating ? 'Being created' : 'Planned'
    if (wanted.change) out.change = changeWords[wanted.change]
  }
  if (c.draftInfo) {
    const d = c.draftInfo
    const created = d.createdMilestoneIID && `Created as %${d.createdMilestoneIID}`
    out.line = [created, d.requirements ? `${d.requirements} ${plural(d.requirements, 'requirement')}` : 'No numbered requirements'].filter(Boolean).join(' · ')
    if (d.removed?.length) fact('Removed', removedNames(d.removed))
  }
  if (c.requirementInfo) out.ref = `R${c.requirementInfo.number}`
  if (c.needs?.length) {
    if (out.word !== stateWord.needsYou) fact('State', out.word)
    state('needsYou')
    fact(`${c.needs.length} ${plural(c.needs.length, 'thing needs you', 'things need you')}`, c.needs.map((n) => asksFor(n, c)).join(' · '))
  }
  out.mark = markOf(c, out)
  return out
}

export const changeWords: Record<PlanChange, string> = { new: 'New', changed: 'Changed' }

// removedNames are the requirements that left a draft, by number and title.
export const removedNames = (list: Pick<PlanRequirement, 'number' | 'title'>[]): string => list.map((r) => `R${r.number} ${r.title}`.trim()).join(' · ')

// shortName is what a button to a card says.
export const shortName = (c: AnyCard, text: CardText): string => text.ref || (c.kind === 'pipeline' ? text.kind : c.title)

// stateName is what a button to a card says with its state, for those who do
// not see its seal.
export const stateName = (label: string, text: CardText): string => `${label}, ${text.word}`

// comesAfter is what the name of a card says of the cards before it: what it
// waits for, and in any state those whose arrow found no way (lost).
export function comesAfter(c: AnyCard, text: CardText, lost: AnyCard[]): string {
  const waits = waitsFor(c, text)
  // Not every line of a waiting issue names them: it may wait for a limit first.
  const listed = !c.issueInfo?.hold && waits.startsWith('After ')
  const said: string[] = (listed && waits.match(/#\d+/g)) || []
  const more = lost.filter((b) => b.kind !== 'issue' || !said.includes(`#${b.iid}`)).map((b) => (b.kind === 'issue' ? `#${b.iid}` : b.title))
  if (!more.length) return waits
  return listed ? `${waits}, ${more.join(', ')}` : [waits, `After ${more.join(', ')}`].filter(Boolean).join(', ')
}

// plain is a text without its marks of code.
export const plain = (s?: string) => (s ?? '').replaceAll('`', '')

// waitsFor is what an issue that has not begun waits for, all of it, also what
// has no arrow, or why it is held.
export function waitsFor(c: AnyCard, text: CardText): string {
  const i = c.issueInfo
  if (!i || c.state === 'done' || c.needs?.length) return ''
  if (i.hold) return plain(`Held: ${i.hold}`)
  return i.waitsFor?.length && c.state === 'waiting' ? text.line : ''
}

// asksFor is what a card needs from its owner, in a line below its title: not
// the title again, which many a need has as its own.
export const asksFor = (n: InboxItem, c: AnyCard): string => asksLine(n, c.title)

// runOf is an agent's run at now: a command turns slow by the time alone,
// between two messages.
function runOf({ run, activity }: MapAgentInfo, now: number): StateRun | undefined {
  if (run?.state !== 'working' || !isSlow(activity?.since, now)) return run
  return { ...run, state: 'slow', since: activity!.since, command: true }
}

function markOf(c: AnyCard, { tone, word }: CardText): Mark {
  if (tone === 'warning') return 'needs'
  if (tone === 'danger') return 'fail'
  if (tone === 'progress') return c.state === 'slow' || word === stateWord.slow ? 'slow' : 'run'
  if (c.state === 'paused' || (c.issueInfo?.hold && c.state !== 'done')) return 'pause'
  if (word === stateWord.idle) return 'idle'
  if (c.state !== 'done') return 'wait'
  const { issueInfo, releaseInfo } = c
  return (issueInfo && issueInfo.state !== 'merged') || releaseInfo?.state === 'NotNeeded' || releaseInfo?.state === 'NotApplicable' ? 'off' : 'done'
}

// Segment is a part of a milestone's bar: n issues in one state.
export interface Segment {
  mark: Mark
  n: number
}

// barOf is the bar of a milestone: a segment per issue, the merged ones first,
// or one per state when there are too many to tell apart.
export function barOf(issues: MapCard[], now: number): Segment[] {
  const count = new Map<Mark, number>()
  for (const c of issues) {
    const m = describe(c, now).mark
    const mark = m === 'off' ? 'done' : m === 'pause' || m === 'idle' ? 'wait' : m === 'slow' ? 'run' : m
    count.set(mark, (count.get(mark) ?? 0) + 1)
  }
  const order: Mark[] = ['done', 'run', 'needs', 'fail', 'wait']
  return order.flatMap((mark) => {
    const n = count.get(mark) ?? 0
    return !n ? [] : issues.length > 40 ? [{ mark, n }] : Array.from({ length: n }, () => ({ mark, n: 1 }))
  })
}

const segmentWords: Partial<Record<Mark, string>> = { done: 'merged', run: 'at work', needs: 'waiting for you', fail: 'stuck', wait: 'waiting' }

// barWords says the same as a bar.
export function barWords(bar: Segment[]): string {
  const count = new Map<Mark, number>()
  for (const s of bar) count.set(s.mark, (count.get(s.mark) ?? 0) + s.n)
  return [...count].map(([mark, n]) => `${n} ${segmentWords[mark] ?? mark}`).join(' · ')
}

// workOf is what happens on an issue now, from the agent at work on it: its
// step, or what it runs, and since when. When the server sent its run, the line
// of the card says that, as on the other pages; only the restarts are left.
export function workOf(agent: MapCard | undefined, now: number): { doing: string; time: string } {
  const a = agent?.agentInfo
  if (!a) return { doing: '', time: '' }
  const again = a.restarts ? `restarted ${a.restarts === 1 ? 'once' : `${a.restarts} times`}` : ''
  if (a.run) return { doing: '', time: again }
  const act = a.activity
  const doing = a.step || (act?.thinking ? 'Thinking' : act?.since ? `${act.tool ? `${act.tool}, ` : 'One command, '}for ${span(act.since, now)}` : '')
  return { doing, time: [span(a.since, now), again].filter(Boolean).join(', ') }
}

const releaseWords: Partial<Record<string, string>> = { AlreadyReleased: 'Released', NotNeeded: 'Not needed', NotApplicable: 'Not applicable' }

// pageOf is the Desk page of a card, where one can act on it today; null
// without one: then its GitLab page is all there is.
export function pageOf(c: AnyCard) {
  const params = { namespace: c.namespace, name: c.project }
  const milestone = c.milestoneIID ? { ...params, iid: String(c.milestoneIID) } : null
  switch (c.kind) {
    case 'project':
      return { name: 'stream-project' as const, params }
    case 'milestone':
    case 'past':
      return { name: 'stream-milestone' as const, params: milestone! }
    case 'queue':
      return { name: 'stream-project' as const, params, query: { tab: 'loose' } }
    case 'issue':
      if (milestone) return { name: 'issue' as const, params: { ...milestone, issue: String(c.iid) } }
      return { name: 'stream-project' as const, params, query: { tab: 'loose' } }
    case 'release':
      return { name: 'stream-milestone' as const, params: milestone!, query: { tab: 'issues' } }
    case 'plan':
    case 'draft':
    case 'requirement':
      return { name: 'plans' as const, params: { ...params, plan: (c.planInfo?.name ?? c.draftInfo?.plan ?? c.requirementInfo?.plan)! } }
    case 'agent':
      if (c.agentInfo?.task) return { name: 'task' as const, params: { ...params, task: c.agentInfo.task } }
      return { name: 'stream-project' as const, params, query: { tab: 'plans' } }
  }
  return null
}

// problemText is a reason why the operator is not healthy, the first one being
// the word in the top bar.
export function problemText(p: MapProblem, now: number): { word: string; text: string } {
  const until = p.until ? `Runs wait until ${clockTime(p.until, now)}.` : ''
  switch (p.kind) {
    case 'operatorSilent':
      return { word: 'No sign of the operator', text: `The last sync of a project was ${relTime(p.since, now)}.` }
    case 'syncFailed':
      return { word: 'A project does not sync', text: `The last sync of ${p.project} failed.` }
    case 'gitlabLimit':
      return { word: 'GitLab limit reached', text: until }
    case 'usageLimit':
      return { word: 'Usage limit reached', text: `${p.engine}: ${until}` }
    case 'usageCap':
      return { word: 'Usage cap reached', text: until }
  }
}

// What a link says at the card it comes from, and at the card it leads to.
const linkWords: Record<MapLink['kind'], [string, string]> = {
  owns: ['Works on', 'Project'],
  on: ['Works on', 'At work'],
  belongs: ['Belongs to', 'Attached'],
  waitsFor: ['Waits for', 'Next after this'],
  next: ['Comes after', 'Next after this'],
  companion: ['Together with', 'Together with'],
}

// connections are the cards a card has lines to, by what the lines mean.
export function connections<C extends AnyCard>(id: string, links: MapLink[], get: (id: string) => C | undefined): { word: string; cards: C[] }[] {
  const out = new Map<string, C[]>()
  for (const l of links) {
    const other = l.from === id ? get(l.to) : l.to === id ? get(l.from) : undefined
    if (!other) continue
    const word = linkWords[l.kind]?.[l.from === id ? 0 : 1] ?? 'Connected'
    out.set(word, [...(out.get(word) ?? []), other])
  }
  return [...out].map(([word, cards]) => ({ word, cards }))
}

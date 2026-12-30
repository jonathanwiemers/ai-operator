// What a card of the live map says (docs/specs/desk-live-map.spec.md): its
// words, its colour and its links, for every kind of card. The words of a
// project's and a run's state are those of the other pages (projectState.ts).
// Titles and reasons are untrusted text: the components print them as text.
import type { MapCard, MapLink, MapProblem, MapRole } from '../generated/views'
import { ciLabel, clockTime, durationShort, plural, relTime, stageInfo, type Tone } from '../format.ts'
import { inboxReason } from '../inboxRoute.ts'
import { isSlow, milestoneLine, shownState, stateLine } from '../projectState.ts'

interface Fact {
  label: string
  text: string
}

export interface CardText {
  // kind and ref name the card: "Issue", "#77".
  kind: string
  ref: string
  icon: string
  title: string
  // word is its state in a word, tone its colour. A card that needs an owner
  // is orange whatever its state is.
  word: string
  tone: Tone
  line: string
  facts: Fact[]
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

const kinds: Record<MapCard['kind'], [string, string]> = {
  project: ['Project', 'i-lucide-folder'],
  milestone: ['Milestone', 'i-lucide-flag'],
  issue: ['Issue', 'i-lucide-circle-dot'],
  release: ['Release', 'i-lucide-tag'],
  mergeRequest: ['Merge request', 'i-lucide-git-pull-request'],
  agent: ['Agent', 'i-lucide-bot'],
  pipeline: ['Pipeline', 'i-lucide-workflow'],
  plan: ['Plan', 'i-lucide-map'],
  queue: ['Loose issues', 'i-lucide-list'],
}

const words: Record<MapCard['state'], [string, Tone]> = {
  running: ['Running', 'progress'],
  slow: ['Slow', 'danger'],
  overdue: ['Overdue', 'danger'],
  waiting: ['Waiting', 'neutral'],
  paused: ['Paused', 'neutral'],
  failed: ['Failed', 'danger'],
  done: ['Done', 'success'],
  idle: ['Idle', 'muted'],
}

const span = (from: string | undefined, now: number) => (from ? durationShort(Math.max(0, (now - Date.parse(from)) / 1000)) : '')

export function describe(c: MapCard, now: number): CardText {
  // A page left open over an update may get a kind or a state it does not know.
  const [kind, icon] = kinds[c.kind] ?? ['Card', 'i-lucide-square']
  // A run turns slow by the time alone, between two messages.
  const turnedSlow = c.state === 'running' && !!c.agentInfo?.activity?.since && isSlow(c.agentInfo.activity.since, now)
  const [word, tone] = words[turnedSlow ? 'slow' : c.state] ?? [c.state, 'neutral']
  const out: CardText = { kind, icon, ref: '', title: c.title, word, tone, line: '', facts: [] }
  const fact = (label: string, text: string | number | undefined) => {
    if (text !== undefined && text !== '') out.facts.push({ label, text: String(text) })
  }
  if (c.projectInfo) {
    const s = shownState(c.projectInfo.state, now)
    out.line = stateLine(s, now)
    fact('Milestone', milestoneLine(s))
    fact('GitLab', c.projectInfo.path)
  }
  if (c.milestoneInfo) {
    const m = c.milestoneInfo
    if (c.kind === 'milestone') {
      out.ref = `%${c.iid}`
      out.line = m.total ? `${m.merged} of ${m.total} merged` : 'Not planned yet'
      if (m.position && c.state === 'waiting') fact('In the queue', `${m.position}.`)
    } else out.line = `${m.total} open`
    if (m.pausedSince) fact('Paused for', span(m.pausedSince, now))
    fact('Reason', m.pausedReason)
  }
  if (c.issueInfo) {
    const i = c.issueInfo
    out.ref = `#${c.iid}`
    if (i.state === 'merged') out.word = 'Merged'
    else if (i.state === 'skipped') out.word = 'Skipped'
    else if (i.state === 'closed') out.word = 'Closed'
    else if (i.hold) out.word = 'Held'
    else if (i.stage) out.word = stageInfo[i.stage].label
    if (c.state === 'done') out.line = [i.mergeRequestIID ? `!${i.mergeRequestIID}` : '', i.mergedAt ? relTime(i.mergedAt, now) : ''].filter(Boolean).join(' · ')
    else if (i.hold) out.line = i.hold
    else if (i.waitsFor?.length) out.line = `After ${i.waitsFor.map((n) => `#${n}`).join(', ')}`
    else if (i.stage) out.line = stageInfo[i.stage].hint
    else out.line = 'Not started'
  }
  if (c.releaseInfo) {
    const r = c.releaseInfo
    out.word = releaseWords[r.state] ?? r.state
    out.line = r.afterIssue ? `After #${r.afterIssue}` : ''
    fact('Why', r.why)
    fact('Result', r.reason)
  }
  if (c.mergeInfo) {
    const m = c.mergeInfo
    out.ref = `!${c.iid}`
    out.word = m.ci ? `Pipeline: ${ciLabel[m.ci].toLowerCase()}` : 'Open'
    out.line = m.companion ? `In ${m.companion}` : ''
    fact('Failed jobs', m.failedJobs?.join(', '))
  }
  if (c.agentInfo) {
    const a = c.agentInfo
    out.kind = roles[a.role]
    out.ref = c.iid ? `#${c.iid}` : ''
    out.line = [a.since ? `For ${span(a.since, now)}` : '', a.step ?? ''].filter(Boolean).join(' · ')
    const act = a.activity
    if (act?.thinking) fact('Now', 'Thinking')
    else if (act?.since) fact('Now', `${act.tool ? `${act.tool}, ` : 'One command, '}for ${span(act.since, now)}`)
    fact('Command', act?.command)
    if (a.restarts) fact('Restarts', a.restarts)
  }
  if (c.kind === 'pipeline') {
    out.word = 'Running'
    out.line = 'The merge request turns green or red when it ends'
  }
  if (c.planInfo) {
    const p = c.planInfo
    out.word = p.phase
    out.line = p.drafts.length ? `${p.drafts.length} ${plural(p.drafts.length, 'draft')}` : 'No draft yet'
    fact('Drafts', p.drafts.join(', '))
    if (p.openDecisions) fact('Open decisions', p.openDecisions)
  }
  if (c.needs?.length) {
    out.tone = 'warning'
    fact(`${c.needs.length} ${plural(c.needs.length, 'thing needs you', 'things need you')}`, c.needs.map((n) => inboxReason(n) || n.title).join(' · '))
  }
  return out
}

// Mark is the sign of a card's state, one shape each, so the colour is never
// the only thing that tells.
export type Mark = 'needs' | 'run' | 'done' | 'fail' | 'pause' | 'off' | 'wait'

export function markOf(c: MapCard, tone: Tone): Mark {
  if (c.needs?.length) return 'needs'
  if (tone === 'danger') return 'fail'
  if (c.state === 'running') return 'run'
  if (c.state === 'paused') return 'pause'
  if (c.state !== 'done') return 'wait'
  return c.issueInfo && c.issueInfo.state !== 'merged' ? 'off' : 'done'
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
    const m = markOf(c, describe(c, now).tone)
    const mark = m === 'off' ? 'done' : m === 'pause' ? 'wait' : m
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
// step, or what it runs, and since when.
export function workOf(agent: MapCard | undefined, now: number): { doing: string; time: string } {
  const a = agent?.agentInfo
  if (!a) return { doing: '', time: '' }
  const act = a.activity
  const doing = a.step || (act?.thinking ? 'Thinking' : act?.since ? `${act.tool ? `${act.tool}, ` : 'One command, '}for ${span(act.since, now)}` : '')
  const again = a.restarts ? `restarted ${a.restarts === 1 ? 'once' : `${a.restarts} times`}` : ''
  return { doing, time: [span(a.since, now), again].filter(Boolean).join(', ') }
}

const releaseWords: Partial<Record<string, string>> = { AlreadyReleased: 'Released', NotNeeded: 'Not needed', NotApplicable: 'Not applicable' }

// pageOf is the Desk page of a card, where one can act on it today; null
// without one: then its GitLab page is all there is.
export function pageOf(c: MapCard) {
  const params = { namespace: c.namespace, name: c.project }
  const milestone = c.milestoneIID ? { ...params, iid: String(c.milestoneIID) } : null
  switch (c.kind) {
    case 'project':
      return { name: 'stream-project' as const, params }
    case 'milestone':
      return { name: 'stream-milestone' as const, params: milestone! }
    case 'queue':
      return { name: 'stream-project' as const, params, query: { tab: 'loose' } }
    case 'issue':
      if (milestone) return { name: 'issue' as const, params: { ...milestone, issue: String(c.iid) } }
      return { name: 'stream-project' as const, params, query: { tab: 'loose' } }
    case 'release':
      return { name: 'stream-milestone' as const, params: milestone!, query: { tab: 'issues' } }
    case 'plan':
      return { name: 'plans' as const, params: { ...params, plan: c.planInfo!.name } }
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
export function connections(id: string, links: MapLink[], get: (id: string) => MapCard | undefined): { word: string; cards: MapCard[] }[] {
  const out = new Map<string, MapCard[]>()
  for (const l of links) {
    const other = l.from === id ? get(l.to) : l.to === id ? get(l.from) : undefined
    if (!other) continue
    const word = linkWords[l.kind]?.[l.from === id ? 0 : 1] ?? 'Connected'
    out.set(word, [...(out.get(word) ?? []), other])
  }
  return [...out].map(([word, cards]) => ({ word, cards }))
}

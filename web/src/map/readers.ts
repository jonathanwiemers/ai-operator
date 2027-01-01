// Who reads the text box of the live map's panel, how a message gets there,
// and when the panel follows the card in view (docs/specs/desk-live-map.spec.md,
// "A. Act on the map"). No DOM and no request here: node tests it.
import type { GitLabStatusView as GitLabStatus, LooseIssues, MapCard, MapLink, MilestoneView, PlanView, TaskResponse } from '../generated/views'
import { planIdOf } from './pages.ts'

// Reader is one who reads a message. id names its draft: it has the issue a
// message is about, so a text about #283 never stands under #284.
export interface Reader {
  id: string
  // new: a plan that is not there yet. Without a project one picks it first.
  kind: 'pilot' | 'queue' | 'agent' | 'planner' | 'new'
  namespace: string
  project: string
  label: string
  milestoneIID?: number
  // issue is the agent's, or the one a message to a pilot starts with.
  issue?: number
  task?: string
  plan?: string
  // ended: the agent's run is over, so nobody reads a message to it.
  ended?: boolean
}

// Subject is what a card is about. The panel keeps it, so a card that is gone
// still has its readers.
export interface Subject {
  card: MapCard
  // home is the milestone's number, or the loose issues queue.
  home: number | 'queue' | null
  issue?: number
  // task is the issue's or the agent's.
  task?: string
  // plan is the one of a plan, its planner, a draft or a requirement; id is its card,
  // draft the key of the draft.
  plan?: { id: string; name: string; title: string; draft?: number }
}

type Get = (id: string) => MapCard | undefined
const out = (id: string, kind: MapLink['kind'], links: MapLink[]) => links.find((l) => l.from === id && l.kind === kind)?.to

// aboutOf is the card the panel is about with this one in view. On the map of a project
// (inside) that is the project where no card of the stream is: nobody works on a past
// milestone or a month any more, so a text starts a plan there.
export const aboutOf = (id: string | null, inside: string | null, has: (id: string) => boolean) => (inside && (!id || !has(id)) ? inside : id)

export function subjectOf(card: MapCard, get: Get, links: MapLink[]): Subject {
  const parent = card.parent ? get(card.parent) : undefined
  const queue = card.kind === 'queue' || parent?.kind === 'queue' || (card.kind === 'agent' && card.agentInfo?.role === 'pilot')
  const subject: Subject = { card, home: card.milestoneIID || parent?.milestoneIID || (queue ? 'queue' : null) }
  if (card.kind === 'plan' && card.planInfo) subject.plan = { id: card.id, name: card.planInfo.name, title: card.title }
  const planID = planIdOf(card)
  if (planID) {
    const name = (card.draftInfo ?? card.requirementInfo)!.plan
    subject.plan = { id: planID, name, title: get(planID)?.title ?? name, draft: card.draftInfo?.key ?? card.requirementInfo?.draft }
    return subject
  }
  if (card.kind === 'agent') {
    if (card.agentInfo?.role === 'planner' && parent?.planInfo) subject.plan = { id: parent.id, name: parent.planInfo.name, title: parent.title }
    if (card.agentInfo?.role === 'implement') Object.assign(subject, { issue: card.iid || undefined, task: card.agentInfo.task })
    return subject
  }
  // A pipeline tests a merge request, which belongs to an issue.
  let at: MapCard | undefined = card
  for (let i = 0; at && at.kind !== 'issue' && i < 3; i++) {
    const next: string | undefined = out(at.id, 'belongs', links) ?? out(at.id, 'on', links)
    at = next ? get(next) : undefined
  }
  if (at?.kind === 'issue') {
    // An agent that runs names its task before the issue's card does.
    const agent = links.flatMap((l) => (l.kind === 'on' && l.to === at.id ? (get(l.from) ?? []) : [])).find((c) => c.agentInfo?.role === 'implement')
    Object.assign(subject, { issue: at.iid, task: agent?.agentInfo?.task ?? at.issueInfo?.task })
  }
  return subject
}

// Start is a project one may start a plan in.
export interface Start {
  namespace: string
  name: string
}
const newPlan = ({ namespace, name }: Start): Reader => ({ id: `new:${namespace}/${name}`, kind: 'new', namespace, project: name, label: `A new plan in ${name}` })

// readersOf lists who can read a message about the subject, the default first.
// running tells whether a task's agent runs. An agent that ended is listed only
// while there is a text for it, which then finds another reader. On a project, and on
// the whole map, a text starts a plan in one of starts.
export function readersOf(s: Subject | null, running: (task: string) => boolean, drafted: (id: string) => boolean, starts: Start[] = []): Reader[] {
  if (!s) {
    const all = starts.map(newPlan)
    // Two namespaces may have a project of the same name.
    for (const r of all) if (all.some((o) => o !== r && o.project === r.project)) r.label = `A new plan in ${r.namespace}/${r.project}`
    return all.length > 1 ? [{ id: 'new:', kind: 'new', namespace: '', project: '', label: 'A new plan: pick a project' }, ...all] : all
  }
  if (s.card.kind === 'project') return starts.filter((p) => p.namespace === s.card.namespace && p.name === s.card.project).map(newPlan)
  const { card, home, issue, task } = s
  const at = { namespace: card.namespace, project: card.project }
  const key = `${at.namespace}/${at.project}`
  const about = issue ? `#${issue}` : ''
  if (s.plan) return [{ ...at, id: `planner:${key}/${s.plan.name}`, kind: 'planner', plan: s.plan.name, label: `Planner of ${s.plan.title}` }]
  if (card.kind === 'plan' || (card.kind === 'agent' && !['implement', 'pilot'].includes(card.agentInfo?.role ?? ''))) return []
  const pilot: Reader[] = []
  if (home === 'queue') pilot.push({ ...at, id: `queue:${key}${about}`, kind: 'queue', issue, label: 'Pilot of the loose issues' })
  else if (home) pilot.push({ ...at, id: `pilot:${key}/${home}${about}`, kind: 'pilot', milestoneIID: home, issue, label: `Pilot of %${home}` })
  if (!task) return pilot
  const agent: Reader = { ...at, id: `agent:${key}/${task}`, kind: 'agent', task, issue, label: issue ? `Agent of #${issue}` : 'Agent' }
  if (running(task)) return [agent, ...pilot]
  return drafted(agent.id) ? [...pilot, { ...agent, ended: true }] : pilot
}

// nextReader picks who reads the box now. held: there is text in it or it has
// the focus, and then the reader never changes under one's hands. picked is
// the reader chosen in To: for this card.
export function nextReader(list: Reader[], now: Reader | null, at: { held: boolean; picked: string; drafted: (id: string) => boolean }): Reader | null {
  if (now && at.held) return list.find((r) => r.id === now.id) ?? { ...now, ended: now.kind === 'agent' }
  return list.find((r) => r.id === at.picked) ?? list.find((r) => at.drafted(r.id)) ?? list[0] ?? null
}

// follow is the card the panel shows, and the card it offers to switch to:
// it follows the card in view, but stays while held, also with the whole map (null).
export function follow(shown: string | null, view: string | null, held: boolean): { card: string | null; offer: string | null } {
  return held && shown !== view ? { card: shown, offer: view } : { card: view, offer: null }
}

// Views are the answers that say what the user may do; undefined until they
// have come.
export interface Views {
  milestone?: Pick<MilestoneView, 'permissions' | 'pilot' | 'stored' | 'tracking'> | null
  loose?: Pick<LooseIssues, 'take' | 'pilotTask'> | null
  plan?: Pick<PlanView, 'permissions'> | null
  task?: Pick<TaskResponse, 'permissions'> | null
  gitlab?: GitLabStatus | null
  chatOff?: boolean
}

// Way is how a message gets to its reader. line says what Send does, or why
// there is no box; title is set when nobody is there to read.
export interface Way {
  how: 'chat' | 'comment' | 'plan' | 'new' | 'none' | 'loading'
  line: string
  title?: string
  // task is the one with the chat or the comments; target and iid the issue
  // the comment goes to.
  task?: string
  target?: 'issue' | 'tracking'
  iid?: number
  // off: Send is off. connect: until GitLab is connected.
  off?: boolean
  connect?: boolean
}

const loading: Way = { how: 'loading', line: '' }
export const chatOffText = 'Desk chat is off for this project.'

function comment(w: Pick<Way, 'task' | 'target' | 'iid'>, posts: string, steer: boolean | undefined, gitlab: GitLabStatus | null | undefined): Way {
  if (!steer) return { how: 'none', line: 'Your roles may not post comments on this project.' }
  if (!gitlab) return loading
  if (gitlab.connected) return { ...w, how: 'comment', line: posts }
  if (gitlab.login) return { ...w, how: 'comment', line: 'Connect GitLab to post in your name. Your text stays here.', off: true, connect: true }
  return { how: 'none', line: 'GitLab is not set up for your user here.' }
}

export function wayTo(r: Reader, v: Views): Way {
  const starts = (n?: number) => (n ? `, starting with “#${n}: ”` : '')
  switch (r.kind) {
    case 'new':
      return r.project ? { how: 'new', line: `Starts a plan in ${r.project} with your text as its first message.` } : { how: 'new', line: 'Pick a project above to start the plan.', off: true }
    case 'pilot': {
      const m = v.milestone
      if (!m) return loading
      if (m.stored) return { how: 'none', line: 'This milestone is done. Its pilot reads no more messages.' }
      if (m.permissions?.chat) {
        if (!m.pilot) return { how: 'none', title: 'No pilot for this milestone.', line: 'Autopilot, or /pilot coordinate on an issue, starts one.' }
        return { how: 'chat', task: m.pilot.task, line: `Sends a message to the pilot${starts(r.issue)}.` }
      }
      if (m.permissions?.steer) {
        const iid = m.tracking?.iid
        return comment({ target: 'tracking', iid }, `Posts a /pilot comment on ${iid ? `#${iid}` : 'the tracking issue'} in your name${starts(r.issue)}.`, true, v.gitlab)
      }
      return { how: 'none', line: v.chatOff ? chatOffText : "Read-only: only the milestone's owners can message the pilot." }
    }
    case 'queue':
      if (!v.loose) return loading
      if (!v.loose.pilotTask) return { how: 'none', title: 'No pilot for the loose issues.', line: 'The queue works without one.' }
      if (v.loose.take) return { how: 'chat', task: v.loose.pilotTask, line: `Sends a message to the queue's pilot${starts(r.issue)}.` }
      return { how: 'none', line: v.chatOff ? chatOffText : "Read-only: only the queue's owners can message the pilot." }
    case 'agent':
      if (!v.task) return loading
      return comment({ task: r.task, target: 'issue', iid: r.issue }, `Posts a comment on #${r.issue} in your name.`, v.task.permissions?.steer, v.gitlab)
    case 'planner':
      if (!v.plan) return loading
      return { how: 'plan', line: v.plan.permissions?.steer ? 'Sends a message to the planner.' : 'Read-only: your roles may not message the planner.' }
  }
}

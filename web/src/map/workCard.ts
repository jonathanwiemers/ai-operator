// What the large card of an issue at work says, and how much of it shows at a size
// (docs/specs/desk-live-map.spec.md, "L2. The large card"). MapWork.vue draws it.
// Texts are untrusted. No DOM here: node tests it.
import type { MapCard } from '../generated/views'
import { ciLabel, plural, relTime } from '../format.ts'
import { activeText, capital, lower, mergesItself, shownState, since, stepWords, wasHeld, workLine } from '../workState.ts'
import type { Parts } from './atWork'
import type { Room } from './face'
import { ciLine } from './describe.ts'
import { jobsWords } from './jobs.ts'
import { ofCard, releaseText, reviewLine, stepAt, stepsOf, type IssueStep, type StepKey } from './steps.ts'

interface WorkDetail {
  label: string
  text: string
  // code: one may copy it, so it is monospace.
  code?: boolean
}

export interface WorkSaid {
  at: StepKey | 'over' | null
  // steps are those that come, without one that is known not to.
  steps: IssueStep[]
  // title is the step it is at, says a sentence on what happens now, time how long.
  title: string
  says: string
  time: string
  // details are what that step says, the most telling first.
  details: WorkDetail[]
}

const agentSays = (step?: string) => {
  const words = stepWords(step)
  // A step without words of its own shows its name.
  return (step ?? '').replace(/^\d+\s+/, '').trim() === words ? capital(words) : `The agent is ${words}`
}

// saidOf is what the card says. parts is what the issue took in.
export function saidOf(card: MapCard, now: number, parts?: Parts): WorkSaid {
  const facts = ofCard(card, now, parts?.release)
  const at = stepAt(facts)
  const all = stepsOf(facts)
  const step = all.find((s) => s.state === 'now')
  const i = card.issueInfo
  const work = i?.work && shownState(i.work, now)
  const merged = i?.state === 'merged'
  const failed = card.state === 'failed'
  const out: WorkSaid = { at, steps: all.filter((s) => s.state !== 'none'), title: failed && step ? `Failed at ${step.title}` : (step?.title ?? ''), says: '', time: '', details: [] }
  const detail = (label: string, text: string | undefined, code?: boolean) => void (text && out.details.push({ label, text, ...(code && { code }) }))
  const lasts = (from?: string) => void (out.time = since(from, now).trim())

  if (card.state === 'done') {
    const ago = i?.mergedAt ? `Merged ${relTime(i.mergedAt, now)}` : 'Merged'
    if (!merged) Object.assign(out, { title: capital(i?.state ?? 'done'), says: 'Nothing is left to do' })
    else if (at === 'over') Object.assign(out, { title: facts.version ? 'Released' : 'Merged', says: facts.version ? `In ${facts.version}` : ago })
    else out.says = ago
  } else if (card.needs?.length) {
    out.says = card.needs.length > 1 ? `${card.needs.length} things wait for you` : 'It waits for you'
    lasts(work?.needs?.since)
  } else if (work?.run?.state === 'working') {
    out.says = agentSays(work.run.step)
    lasts(work.run.since)
  } else if (work?.held) {
    out.says = ciLine(work, now, facts.jobs)
    detail('Next', mergesItself)
    detail('Before', wasHeld(work.held))
  } else if (work?.state === 'inCI') {
    const { ci } = facts.run ?? {}
    out.says = !ci || ci === 'Pending' || ci === 'Running' ? 'The pipeline runs' : `The pipeline: ${ciLabel[ci].toLowerCase()}`
    lasts(work.wait?.since)
  } else if (work) out.says = workLine(work, now)
  else out.says = i?.hold ? `Held: ${i.hold}` : 'Not started'
  if (work && i?.hold && !out.says.startsWith('Held: ')) detail('Reason', i.hold)

  const act = parts?.agent?.agentInfo?.activity
  if (act?.command || act?.since || act?.thinking) detail('Now', act.thinking ? 'Thinking' : [act.tool || 'One command', act.since && since(act.since, now).trim()].filter(Boolean).join(', '))
  else if (work?.run) detail('Last sign', capital(activeText(work.run, now)))
  detail('Command', act?.command, true)
  const merges = parts?.merges ?? []
  const { mergeRequest, change } = i?.facts ?? {}
  if (at === 'review' && facts.run) detail('Review', reviewLine(facts.run))
  if (at === 'ci') {
    detail('Jobs', jobsWords(facts.jobs))
    if (!facts.jobs) detail('Failed jobs', merges.flatMap((m) => m.mergeInfo?.failedJobs ?? []).join(', '), true)
  }
  if (at === 'merge' || at === 'release' || at === 'over') {
    detail('Merge request', mergeRequest && `!${mergeRequest.iid}`, true)
    // One row for all of them: MapWork.vue tells the rows apart by their labels.
    detail('Together with', merges.flatMap((m) => (m.mergeInfo?.companion ? `${m.mergeInfo.companion}!${m.iid}` : [])).join(', '), true)
  }
  if (at === 'release') detail('Release', releaseText(facts))
  if (at === 'write' && facts.run?.runs) detail('So far', `${facts.run.runs} ${plural(facts.run.runs, 'run')}`)
  detail('Changes', change)
  return out
}

// workText is all of it in one line, for the list.
export const workText = (said: WorkSaid) => [said.title, [said.says, said.time].filter(Boolean).join(' '), ...said.details.map((d) => `${d.label}: ${d.text}`)].filter(Boolean).join(' · ')

// workLabel is what the name of the card's link says after its number and title:
// the state, the step and what happens.
export function workLabel(word: string, said: WorkSaid): string {
  const step = said.title && said.title !== word ? said.title : ''
  return [word, step, [lower(said.says), said.time].filter(Boolean).join(' ')].filter(Boolean).join(', ')
}

// Shows is how much of the card there is room for. What does not fit whole goes in
// this order: the acceptance points, the goal, the lines of the transcript, the details
// of the step, the names of the steps, the sentence. The number, the state and the step
// it is at stay.
export interface Shows {
  // head, ring and sign are heights in pixels: of the header, of a step's ring and
  // of the large sign.
  head: number
  ring: number
  sign: number
  says: boolean
  names: boolean
  // details is how many of them, and rows how many lines each may take.
  details: number
  rows: number
  // lines is how many of the last lines of its transcript, a row each below a heading.
  lines: number
  // goal is how many lines it has, points how many acceptance points.
  goal: number
  points: number
  // links: the header has room for the buttons to its page and to GitLab.
  links: boolean
}

export interface Has {
  details: number
  needs: boolean
  // lines is how many rows its transcript takes, also while it has fewer lines.
  lines?: number
  goal: boolean
  points: number
}

// The parts of the card in lines of the map's text; the template has the same.
export const workGap = 0.6
export const detailRow = 1.35
// transcriptRows is how many lines of its transcript the card one reads has room for.
export const transcriptRows = 4
const aside = 44
// linked: from here on the header has room for the buttons beside the title. The card
// one reads on a tablet beside the menu is 30 wide.
const linked = 28

// workHeight is how high a card has to be to say all of it.
export function workHeight({ w, line }: Pick<Room, 'w' | 'line'>, has: Has): number {
  const [gap, head] = [line * workGap, Math.max(w >= linked * line ? 32 : 28, line * 2)]
  const left = Math.max(20, line * 1.35) + gap + line * 2.7 + (has.needs ? gap + Math.max(24, line * 1.5) : 0) + line + gap + has.details * line * detailRow + (has.lines ? gap + (has.lines + 1) * line * detailRow : 0)
  const right = w < line * aside ? 0 : ((has.goal ? (has.points ? 4 : 7) : 0) + (has.points ? 2.5 + has.points * 2.2 : 0) + 1) * line
  return Math.ceil(head + gap * 2 + Math.max(left, right)) + 1
}

// workShows is what shows in a room, null when that is too small for a card: it is a
// tile then.
export function workShows({ w, h, line }: Room, has: Has): Shows | null {
  const links = w >= linked * line
  const head = Math.max(links ? 32 : 28, line * 2)
  const ring = Math.max(20, line * 1.35)
  const gap = line * workGap
  const out: Shows = { head, ring, sign: 0, says: false, names: false, details: 0, rows: 1, lines: 0, goal: 0, points: 0, links }
  let left = h - head - gap * 2 - ring
  if (w < line * 12.5 || left < 0) return null
  const body = left + ring
  // The sentence stands beside the large sign, below it the buttons of what needs
  // its owner.
  const sign = line * 2.7
  const block = gap + sign + (has.needs ? gap + Math.max(24, line * 1.5) : 0)
  if (left < block) return out
  left -= block
  Object.assign(out, { says: true, sign })
  if (left < line) return out
  left -= line
  out.names = true
  const row = line * detailRow
  let fit = Math.floor((left - gap) / row)
  out.details = Math.max(0, Math.min(has.details, fit))
  if (out.details < has.details) return out
  // Its lines have a place of their own, so what comes changes nothing around them.
  if (has.lines) {
    const taken = has.details ? gap + has.details * row : 0
    out.lines = Math.max(0, Math.min(has.lines, Math.floor((left - taken - gap) / row) - 1))
    if (out.lines) fit = Math.floor((left - gap * 2) / row) - out.lines - 1
  }
  if (has.details) out.rows = Math.min(3, Math.max(1, Math.floor(fit / has.details)))
  if (w < line * aside) return out
  // Beside them: the goal under its heading, then the points under theirs.
  let rest = Math.floor(body / line)
  if (has.goal) {
    if (rest < 3) return out
    out.goal = Math.min(has.points ? 3 : 6, rest - 1)
    rest -= out.goal + 1
  }
  // A heading, two lines each, and one for how many more there are.
  out.points = Math.max(0, Math.min(has.points, Math.floor((rest - 2.5) / 2.2)))
  return out
}

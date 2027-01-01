// The five steps of an issue on the live map, on its large card and on its page:
// which one it is at, and what each says in a line (docs/specs/desk-live-map.spec.md,
// "L1. Pages at the end of the zoom" and "L2. The large card"). Everything may be
// missing: an issue that ran before the facts were stored, one without a task, one of
// a milestone that is not planned yet. No DOM here: node tests it.
import type { CIJobs, ReviewFinding, ReviewRound } from '../generated/api'
import type { MapCard, ReleaseView, Task } from '../generated/views'
import type { CIState } from '../types'
import { ciLabel, plural, relTime, stageInfo } from '../format.ts'
import { ciRuns } from './describe.ts'
import { jobsLine, jobsTogether } from './jobs.ts'
import { versionOf } from './pages.ts'
import { capital, shownState, stepWords, workLine } from '../workState.ts'

export type StepKey = 'write' | 'review' | 'ci' | 'merge' | 'release'

export interface IssueStep {
  key: StepKey
  title: string
  // done, the one it is at (now), or still to come. unknown: it is behind us, and
  // nothing says how it went. none: it does not come.
  state: 'done' | 'now' | 'next' | 'unknown' | 'none'
  line: string
}

// RunFacts are what is stored of an issue's runs, from its task (ofTask) or from its
// card in the stream (ofCard).
export interface RunFacts {
  runs: number
  // begun: a run has at least started, also a first one that waits for a limit now and is
  // not counted. A card has facts from then on.
  begun: boolean
  // rounds is the number of review rounds, and round the last of them.
  rounds: number
  round?: ReviewRound
  blocking: number
  // ci is that of what was pushed last, lastCI the last one known.
  ci?: CIState
  lastCI?: CIState
  mergeRequestIID?: number
}

export interface StepFacts {
  card: Pick<MapCard, 'state' | 'issueInfo' | 'iid'>
  run?: RunFacts
  // jobs are those of its pipelines, together.
  jobs?: CIJobs
  // releaseJobs are those of the pipeline of its release.
  releaseJobs?: CIJobs
  // version is that of the release it is in.
  version?: string
  mergeRequestIID?: number
  release?: Pick<ReleaseView, 'state' | 'afterIssue' | 'reason'>
  // releasesKnown: without it nobody knows whether a release comes, as for a loose
  // issue or while the milestone loads.
  releasesKnown?: boolean
  now: number
}

const titles: Record<StepKey, string> = { write: 'Write', review: 'Review', ci: 'CI', merge: 'Merge', release: 'Release' }
const keys: StepKey[] = ['write', 'review', 'ci', 'merge', 'release']

// ofTask are the facts of an issue's task, as its page has them.
export function ofTask(task?: Pick<Task, 'status'>): RunFacts | undefined {
  if (!task) return undefined
  const { ci, run } = task.status
  const rounds = roundsOf(run?.reviewRounds)
  // The pipeline counts only for what was pushed last.
  const current = ci && (!run?.pushedSHA || run.pushedSHA === ci.sha)
  return { runs: run?.runCount ?? 0, begun: !!(run?.runCount || run?.lastActivityTime || run?.currentStep), rounds: rounds.length, round: rounds.at(-1), blocking: run?.blockingFindings ?? 0, ci: current ? ci.state : undefined, lastCI: ci?.state, mergeRequestIID: run?.mergeRequestIID }
}

// ofCard are the facts of an issue's card in the stream, for its large card. release
// is the card of its release, which has its reason and its jobs.
export function ofCard(card: MapCard, now: number, release?: MapCard): StepFacts {
  const f = card.issueInfo?.facts
  return {
    card,
    run: f && { runs: f.runs ?? 0, begun: true, rounds: f.rounds ?? 0, round: f.review, blocking: f.blocking ?? 0, ci: f.ci, lastCI: f.ci, mergeRequestIID: f.mergeRequest?.iid },
    jobs: jobsTogether(card.pipelines),
    releaseJobs: release?.pipelines?.[0]?.jobs,
    version: versionOf(f?.release),
    release: f?.release && { ...f.release, reason: f.release.reason ?? release?.releaseInfo?.reason },
    // Nobody knows with which release a loose issue goes out.
    releasesKnown: !!f && !!card.milestoneIID,
    now,
  }
}

// stepAt is the step an issue is at: 'over' once nothing is left to do, null while
// it has not begun or when it was left out.
export function stepAt({ card, run, version, release, now }: StepFacts): StepKey | 'over' | null {
  const i = card.issueInfo
  if (version) return 'over'
  if (i?.state === 'merged') return release ? 'release' : 'over'
  if (card.state === 'done') return null
  const work = i?.work && shownState(i.work, now)
  // A run says itself what it does.
  if (work?.run) {
    const step = stepWords(work.run.step)
    if (/^(reviewing|fixing review)/.test(step)) return 'review'
    if (step === 'fixing CI' || step === 'starting CI') return 'ci'
    // It also merges: the default branch into its own.
    return 'write'
  }
  if (work?.state === 'inCI') return 'ci'
  if (work?.wait?.kind === 'merge' || work?.wait?.kind === 'review') return 'merge'
  // Between two runs, held or failed: where it stopped.
  const current = run?.ci
  if (run?.blocking) return 'review'
  if (current === 'Success' || current === 'None') return 'merge'
  if (current) return 'ci'
  if (i?.stage === 'ci') return 'ci'
  if (i?.stage === 'review') return 'merge'
  if (run?.begun || work?.failed || (i?.stage && i.stage !== 'pending')) return 'write'
  return null
}

const count = (n: number, one: string, many?: string) => `${n} ${plural(n, one, many)}`

const inTime = (a: { run: number; round: number }, b: { run: number; round: number }) => a.run - b.run || a.round - b.round

// roundsOf are the review rounds, oldest first.
export const roundsOf = (rounds?: ReviewRound[]) => [...(rounds ?? [])].sort(inTime)

// roundLine is what one round said. It is clean only when nothing was found and
// everyone who was asked answered.
export function roundLine(r: ReviewRound): string {
  const { blocking = 0, other = 0, reviewers = 0, errors = 0 } = r
  if (errors && errors >= reviewers) return 'Nobody could review it'
  const found = [blocking ? `${blocking} to fix` : '', other ? count(other, 'remark') : ''].filter(Boolean).join(', ')
  const missing = errors ? `${errors} of ${reviewers} reviewers failed` : ''
  return [found || (missing ? 'nothing found' : 'nothing to fix'), missing].filter(Boolean).map((s, n) => (n ? s : capital(s))).join(', ')
}

export interface RoundFinding extends ReviewFinding {
  // gone: a later round, which somebody did, does not have it again. It is not
  // known to be fixed.
  gone: boolean
}

const same = (a: ReviewFinding, b: ReviewFinding) => a.title === b.title && (a.file ?? '') === (b.file ?? '')

// findingsOf are the stored findings of a round, by its run and its number. missing
// is how many more it had: only the last ones are kept.
export function findingsOf(r: ReviewRound, rounds: ReviewRound[], findings: ReviewFinding[] = []): { findings: RoundFinding[]; missing: number } {
  const of = (x: ReviewRound) => findings.filter((f) => f.run === x.run && f.round === x.round)
  const total = (x: ReviewRound) => (x.blocking ?? 0) + (x.other ?? 0)
  const mine = of(r)
  // Only a round whose own findings are all known tells that one is gone.
  const later = rounds.filter((x) => inTime(x, r) > 0 && (x.errors ?? 0) === 0 && of(x).length >= total(x))
  const last = later.at(-1)
  return {
    findings: mine.map((f) => ({ ...f, gone: !!last && !of(last).some((x) => same(x, f)) })),
    missing: Math.max(0, total(r) - mine.length),
  }
}

export function reviewLine({ rounds, round }: RunFacts): string {
  if (!round) return ''
  const said = roundLine(round)
  return `${count(rounds, 'round')} · ${rounds > 1 ? 'the last one: ' : ''}${said.charAt(0).toLowerCase()}${said.slice(1)}`
}

// ciText is how the pipeline stands: its jobs, and its state where they do not say it.
function ciText(state: CIState | undefined, jobs?: CIJobs): string {
  const line = jobsLine(jobs)
  const label = state ? ciLabel[state] : ''
  if (!line || !state) return line || label
  const told = state === 'Running' || state === 'Pending' || (state === 'Failed' && jobs!.failed) || (state === 'Success' && line.startsWith(`${jobs!.passed} of ${jobs!.passed} `))
  return told ? line : `${label} · ${line}`
}

// releaseText says how the release of an issue stands, '' while nobody knows it.
export function releaseText({ card, version, release, releasesKnown, releaseJobs }: StepFacts): string {
  if (version) return version
  if (!release) return releasesKnown ? 'Not planned' : ''
  const jobs = jobsLine(releaseJobs)
  if (release.state === 'Running') return ['Is being released now', jobs].filter(Boolean).join(' · ')
  if (release.state === 'Failed') return [`The release failed${release.reason ? `: ${release.reason}` : ''}`, jobs].filter(Boolean).join(' · ')
  if (release.afterIssue && release.afterIssue === card.iid) return 'With the release right after it'
  return `With the next release${release.afterIssue ? `, after #${release.afterIssue}` : ''}`
}

// stepsOf are the five steps with what each says.
export function stepsOf(f: StepFacts): IssueStep[] {
  const { card, run, now } = f
  const i = card.issueInfo
  const at = stepAt(f)
  const { ci, lastCI, rounds = 0 } = run ?? {}
  const work = i?.work && shownState(i.work, now)
  // What it does or waits for stands at the step it is at.
  // In CI is also the moment between a red pipeline and what fixes it.
  const runs = work?.state === 'inCI' && (!ci || ci === 'Pending' || ci === 'Running')
  const doing = work ? (runs ? ciRuns(workLine(work, now), jobsLine(f.jobs)) : workLine(work, now)) : i?.hold ? `Held: ${i.hold}` : i?.stage && at ? stageInfo[i.stage].hint : ''
  const merged = i?.state === 'merged'
  const mr = f.mergeRequestIID ?? i?.mergeRequestIID ?? run?.mergeRequestIID
  const where = at === 'over' ? keys.length : at ? keys.indexOf(at) : -1
  const said: Record<StepKey, string> = {
    write: run?.runs ? count(run.runs, 'run') : '',
    review: run ? reviewLine(run) : '',
    ci: ciText(ci, f.jobs),
    merge: merged ? [mr ? `!${mr}` : '', i?.mergedAt ? relTime(i.mergedAt, now) : ''].filter(Boolean).join(' · ') : mr ? `!${mr} is open` : '',
    release: releaseText(f),
  }
  return keys.map((key, n) => {
    const step = { key, title: titles[key] }
    if (n > where) {
      if (at === null && card.state === 'done') return { ...step, state: 'none', line: '' }
      if (key === 'release' && !f.version && !f.release && !f.releasesKnown) return { ...step, state: 'unknown', line: 'Not known' }
      // A later run goes through them again.
      const before = key === 'review' && rounds ? `${count(rounds, 'round')} so far` : key === 'ci' && lastCI && lastCI !== 'None' ? `The last one: ${ciLabel[lastCI].toLowerCase()}` : ''
      const line = key === 'write' ? waits(card) : key === 'release' || (key === 'merge' && at !== null) ? said[key] : before
      return { ...step, state: key === 'release' && !f.release && f.releasesKnown ? 'none' : 'next', line }
    }
    if (n === where) return { ...step, state: 'now', line: [doing, (key === 'write' && work?.run) || runs || (key === 'ci' && work?.run && stepWords(work.run.step) === 'starting CI') ? '' : said[key]].filter(Boolean).join(' · ') }
    if (key === 'release' && !f.version) return f.releasesKnown ? { ...step, state: 'none', line: said.release } : { ...step, state: 'unknown', line: 'Not known' }
    if (key === 'review' && !rounds) return { ...step, state: 'unknown', line: 'Not known' }
    if (key === 'ci' && !said.ci) return { ...step, state: 'unknown', line: 'Not known' }
    return { ...step, state: 'done', line: said[key] }
  })
}

const waits = ({ issueInfo: i }: StepFacts['card']) => (i?.hold ? `Held: ${i.hold}` : i?.waitsFor?.length ? `Starts after ${i.waitsFor.map((n) => `#${n}`).join(', ')}` : 'Not started')

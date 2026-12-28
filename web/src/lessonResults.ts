import { plural, type Tone } from './format.ts'
import type { LessonCounts, LessonProject, LessonRow, LessonTally } from './generated/views'
import { visible } from './lessons.ts'

// The rows of Results on the Lessons page: a lesson's badge, what was counted
// for it, its two shares, and the line above the list. A lesson with job names
// is counted in issues, by its CI jobs; any other in milestones, by the weekly
// runs. The operator judges (Judge in internal/lessons), this only words it.
// Pure, for node --test.

type Verdict = NonNullable<LessonRow['verdict']>

const verdictBadges: Record<Verdict, { label: string; tone: Tone }> = {
  gotWorse: { label: 'Got worse', tone: 'danger' },
  helped: { label: 'Helped', tone: 'success' },
  noChange: { label: 'No clear change', tone: 'neutral' },
  tooEarly: { label: 'Too early', tone: 'neutral' },
  notLive: { label: 'Not live yet', tone: 'neutral' },
}

const verdictOf = (r: Pick<LessonRow, 'state' | 'verdict'>): Verdict | null => (r.state === 'accepted' ? (r.verdict ?? 'notLive') : null)

export function resultBadge(r: Pick<LessonRow, 'state' | 'verdict'>): { label: string; tone: Tone } {
  const verdict = verdictOf(r)
  return verdict ? verdictBadges[verdict] : { label: r.state === 'expired' ? 'Expired' : 'Dismissed', tone: 'neutral' }
}

// day is the local day of a time ("27 Dec"), with the year when it is not
// now's.
function day(iso: string, now: number): string {
  const t = new Date(iso)
  const year = t.getFullYear() === new Date(now).getFullYear() ? undefined : 'numeric'
  return t.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year })
}

type Row = Pick<LessonRow, 'state' | 'verdict' | 'project' | 'jobs' | 'counts' | 'landedAt' | 'liveAt' | 'final' | 'issue' | 'decidedBy' | 'decidedAt' | 'reason'>
type Runs = Pick<LessonProject, 'enabled' | 'nextRun'>

// resultLine is the project and what was counted. runs are the project's
// weekly runs. The reason of a dismissed proposal is untrusted.
export function resultLine(r: Row, runs: Runs | undefined, now: number): string {
  return `${r.project} · ${what(r, runs, now)}`
}

function what(r: Row, runs: Runs | undefined, now: number): string {
  if (r.state === 'expired') return 'nobody decided within 30 days'
  if (r.state !== 'accepted') {
    const by = r.decidedBy ? ` by ${r.decidedBy}` : ''
    const on = r.decidedAt ? ` on ${day(r.decidedAt, now)}` : ''
    return `dismissed${by}${on}${r.reason ? `: ${visible(r.reason)}` : ''}`
  }
  if (verdictOf(r) === 'notLive') {
    if (r.landedAt) return `merged on ${day(r.landedAt, now)}, starts with the next operator release`
    return r.issue ? `its issue #${r.issue.iid} is open` : 'its issue is not recorded yet'
  }
  const unit = r.counts?.unit ?? (r.jobs?.length ? 'issues' : 'milestones')
  return unit === 'issues' ? byJobs(r, now) : byRuns(r, runs, now)
}

function byJobs(r: Row, now: number): string {
  const c = r.counts
  if (!c?.after.total) {
    const since = r.liveAt ? ` since ${day(r.liveAt, now)}` : ' since'
    return r.final ? `no issue started in time to count${since}` : `no issue has started${since}`
  }
  const { cases, total } = c.after
  const issues = `${total} ${plural(total, 'issue')}`
  return (cases ? `came back in ${cases} of ${issues}` : `not seen again in ${issues}`) + compared(r, c)
}

function byRuns(r: Row, runs: Runs | undefined, now: number): string {
  const c = r.counts
  // A due run has no day to name.
  const next = runs?.nextRun && Date.parse(runs.nextRun) > now ? day(runs.nextRun, now) : ''
  if (!c?.after.total) {
    if (r.final) return 'no milestone was checked in time to count'
    if (runs && !runs.enabled) return 'not checked yet, lessons are off'
    return next ? `first check in the run on ${next}` : 'first check in the next run'
  }
  const { cases, total } = c.after
  const found = `found in ${cases} of ${total} ${plural(total, 'milestone')} by the weekly runs${compared(r, c)}`
  if (r.verdict !== 'tooEarly' || r.final) return found
  if (runs && !runs.enabled) return `${found}, lessons are off`
  return next ? `${found}, next check on ${next}` : `${found}, next check in the next run`
}

// compared is what the count after a lesson is held against: how many cases
// were expected or, while it is too early, how many more issues or milestones
// a verdict takes. A final result waits for no more.
function compared(r: Row, c: LessonCounts): string {
  if (!c.before.cases || c.expected == null) {
    const before = `in the ${c.before.days} days before`
    return c.before.total ? `, none ${before}` : `, nothing to compare with ${before}`
  }
  if (r.verdict === 'tooEarly' && !r.final && c.needed) return `, about ${c.needed} more needed`
  const expected = Math.round(c.expected)
  const about = expected ? `, about ${expected} expected` : ', fewer than 1 expected'
  return r.verdict === 'tooEarly' ? `${about}, too few to tell` : about
}

// share is a tally in percent, null when there is nothing to divide by.
function share({ cases, total }: LessonTally): string | null {
  if (!total) return null
  if (!cases) return '0%'
  return cases === total ? '100%' : `${((100 * cases) / total).toFixed(1)}%`
}

// resultShares is how often the problem came up before and after ("7.8% →
// 4.1%"), with … while nothing was counted after. Null for a proposal that
// was not accepted, and before the first count.
export function resultShares(r: Pick<LessonRow, 'state' | 'counts'>): string | null {
  if (r.state !== 'accepted' || !r.counts) return null
  return `${share(r.counts.before) ?? 'no data'} → ${share(r.counts.after) ?? '…'}`
}

// resultSummary is the line above the list. rows are the loaded ones, more
// says that the list goes on. The server puts those that got worse first, then
// those that helped, then the other accepted ones: only when the loaded rows
// end within the first two are there more of them.
export function resultSummary(rows: readonly Pick<LessonRow, 'state' | 'verdict'>[], more: boolean): string {
  const verdicts = rows.map(verdictOf)
  if (!verdicts.some(Boolean)) return 'No lesson here is proven to help yet: none was accepted.'
  const worse = verdicts.filter((v) => v === 'gotWorse').length
  const helped = verdicts.filter((v) => v === 'helped').length
  const last = more ? verdicts.at(-1) : null
  const lessons = (n: number, atLeast: boolean) => `${atLeast ? `At least ${n}` : n} ${plural(n, 'lesson')}`
  const how = 'Each row counts how often its problem came back.'
  if (helped) return `${lessons(helped, last === 'helped')} helped${worse ? `, ${worse} got worse` : ''}. ${how}`
  if (last === 'gotWorse') return `${lessons(worse, true)} got worse. ${how}`
  if (worse) return `${lessons(worse, false)} got worse, none is proven to help yet. ${how}`
  return `No lesson here is proven to help yet. ${how}`
}

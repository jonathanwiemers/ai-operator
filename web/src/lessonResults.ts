import { plural, type Tone } from './format.ts'
import type { LessonChanged, LessonCounts, LessonProject, LessonRow, LessonTally, LessonWeek } from './generated/views'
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
export function day(iso: string, now: number): string {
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
export function share({ cases, total }: LessonTally): string | null {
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

// The open row of a lesson. What an agent wrote (problem, titles, job names)
// goes through visible.

// countedText is what is counted for a lesson, in pieces: code ones are CI
// job names.
export function countedText(r: Pick<LessonRow, 'jobs' | 'problem' | 'title'>): { text: string; code?: boolean }[] {
  const jobs = r.jobs ?? []
  if (!jobs.length) return [{ text: `Counts milestones in which the weekly run found the same problem again: ${visible(r.problem || r.title)}` }]
  const parts = jobs.flatMap((job, i) => [{ text: i === 0 ? 'Counts issues where ' : i === jobs.length - 1 ? ' or ' : ', ' }, { text: visible(job), code: true }])
  return [...parts, { text: ' went red.' }]
}

// resultFigures are the two lines before and after, none before the first
// count.
export function resultFigures(r: Pick<LessonRow, 'counts'>): { label: string; share: string; text: string }[] {
  const c = r.counts
  if (!c) return []
  const of = ({ cases, total }: LessonTally) => `${cases} of ${total} ${plural(total, c.unit === 'issues' ? 'issue' : 'milestone')}`
  return [
    { label: 'Before', share: share(c.before) ?? 'no data', text: `${of(c.before)}, ${c.before.days} days` },
    { label: 'After', share: share(c.after) ?? '…', text: c.after.total ? of(c.after) : 'nothing counted yet' },
  ]
}

// chanceText says what the count can show so far, for every verdict.
export function chanceText(r: Pick<LessonRow, 'state' | 'verdict' | 'counts' | 'final'>): string {
  const c = r.counts
  const verdict = verdictOf(r)
  if (verdict === 'notLive') return 'The count after the lesson starts once it is live.'
  if (!c) return 'Nothing is counted yet.'
  if (verdict === 'tooEarly') {
    if (!c.before.total) return `Nothing was counted in the ${c.before.days} days before, so there is nothing to compare with.`
    if (!c.before.cases) return `The problem did not come up in the ${c.before.days} days before, so only a clear rise can show.`
    if (r.final) return `${expectedText(c)} That is too few to tell.`
    const needed = c.needed ?? 0
    return `${expectedText(c)} About ${needed} more ${plural(needed, c.unit === 'issues' ? 'issue is' : 'milestone is', c.unit === 'issues' ? 'issues are' : 'milestones are')} needed for a verdict.`
  }
  const seen = c.after.cases || 'None since'
  return `${expectedText(c)} ${seen} ${verdict === 'noChange' ? 'can still be chance' : 'is very unlikely to be chance'}.`
}

function expectedText(c: LessonCounts): string {
  const n = Math.round(c.expected ?? 0)
  if (!c.before.cases) return 'None were expected without the lesson.'
  return n ? `About ${n} ${plural(n, 'was', 'were')} expected without the lesson.` : 'Fewer than 1 was expected without the lesson.'
}

// untilText is how long the count goes on, '' until the lesson is live. An
// undo ends it early.
export function untilText(r: Pick<LessonRow, 'until' | 'final'>, now: number): string {
  if (r.final) return 'The count has ended: this result stays.'
  if (!r.until) return ''
  return Date.parse(r.until) > now ? `The count goes on until ${day(r.until, now)}.` : 'The count has ended.'
}

// changedTexts are what else started around the time the lesson was live.
export function changedTexts(changed: LessonChanged, now: number): string[] {
  const texts = changed.items.map((c) => {
    const at = day(c.at, now)
    if (c.kind === 'lesson') return `Lesson “${visible(c.title ?? '')}” went live on ${at}`
    return c.kind === 'prompt' ? `The built-in prompt of ${c.role} changed on ${at}` : `${c.role} first ran with ${c.model} on ${at}`
  })
  return changed.more ? [...texts, `${changed.more} more`] : texts
}

const week = 7 * 24 * 60 * 60 * 1000
// weekDay is the day of a week's Monday, which the server takes in UTC.
const weekDay = (monday: string) => new Date(monday).toLocaleDateString(undefined, { day: 'numeric', month: 'short', timeZone: 'UTC' })

// The size of the chart by week, in its own units.
export const weeksBox = { width: 396, height: 104, base: 84, top: 26 }

// weeksChart is the chart of the weeks (LessonWeeks.vue): a bar for the share
// of each, null for a week without issues, and x of the line where the lesson
// went live. text says a week in words, for a screen reader.
export function weeksChart(weeks: readonly LessonWeek[], liveAt?: string) {
  const slot = weeksBox.width / Math.max(1, weeks.length)
  const top = Math.max(...weeks.map((w) => (w.total ? w.cases / w.total : 0)))
  const live = liveAt ? Date.parse(liveAt) : Infinity
  // Many weeks leave no room for a number on each: only the highest has one.
  const roomy = weeks.length <= 12
  let line: number | null = null
  let marked = false
  const bars = weeks.map((w, i) => {
    const start = Date.parse(w.week)
    const inWeek = live >= start && live < start + week
    if (inWeek) line = (i + (live - start) / week) * slot
    const part = w.total ? w.cases / w.total : null
    const highest = !marked && part === top
    marked ||= highest
    const percent = part === null ? '–' : `${Math.round(100 * part)}%`
    const height = part === null ? null : Math.max(2, top ? (part / top) * (weeksBox.base - weeksBox.top) : 0)
    const said = part === null ? '–, no issue finished' : `${w.cases} of ${w.total} ${plural(w.total, 'issue')} (${percent})`
    return {
      week: w.week,
      x: i * slot + slot * 0.14,
      width: slot * 0.72,
      height,
      after: start + week / 2 >= live,
      label: roomy || highest || part === null ? percent : '',
      text: `Week of ${weekDay(w.week)}: ${said}${inWeek ? '. The lesson went live in this week' : ''}`,
    }
  })
  return { bars, line, first: weeks[0] ? weekDay(weeks[0].week) : '', last: weeks.length > 1 ? weekDay(weeks.at(-1)!.week) : '' }
}

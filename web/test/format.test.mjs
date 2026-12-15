// Tests of src/format.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { test } from 'node:test'
import { absTime, cost, costChip, dateLabel, costTooltip, deferringEngine, deskTitle, doneTime, durationShort, errorMessage, plural, fullTime, loginLasts, milestoneIssueURL, relTime, researchRoute, resetLabel, tokenCount } from '../src/format.ts'
import { cronText } from '../src/cron.ts'
import { localMinute, nextRunTitle } from '../src/localTime.ts'

// inBerlin runs fn with the process in Europe/Berlin, as a Desk there.
function inBerlin(fn) {
  const saved = process.env.TZ
  process.env.TZ = 'Europe/Berlin'
  try {
    fn()
  } finally {
    if (saved === undefined) delete process.env.TZ
    else process.env.TZ = saved
  }
}

// absTimeIn is absTime of each iso in a fresh node with the given locale,
// in Europe/Berlin: ICU takes the locale from the environment at start.
function absTimeIn(lang, isos) {
  const mod = new URL('../src/format.ts', import.meta.url).href
  const code = `import { absTime } from ${JSON.stringify(mod)}; console.log(JSON.stringify(${JSON.stringify(isos)}.map(absTime)))`
  const out = execFileSync(process.execPath, ['--input-type=module', '-e', code], {
    env: { ...process.env, TZ: 'Europe/Berlin', LANG: lang, LC_ALL: lang },
    encoding: 'utf8',
  })
  return JSON.parse(out)
}

test('absTime names the zone and has seconds: CET in winter, CEST in summer', () => {
  assert.deepEqual(absTimeIn('en_GB.UTF-8', ['2026-01-21T14:05:12Z', '2026-07-21T14:05:12Z']), [
    '21 Jan 2026, 15:05:12 CET',
    '21 Jul 2026, 16:05:12 CEST',
  ])
})

test('absTime is empty for a missing or invalid time', () => {
  assert.equal(absTime(undefined), '')
  assert.equal(absTime(null), '')
  assert.equal(absTime(''), '')
  assert.equal(absTime('not a time'), '')
})

test('next run: the local clock time, with the full time and how far off in the title', () => {
  inBerlin(() => {
    // Schedule 15 7 * * * in UTC: in Berlin in winter it runs at 08:15.
    const nextRun = '2026-11-24T07:15:00Z'
    const now = Date.parse('2026-11-24T04:15:00Z')
    const clock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' }).format(new Date(nextRun))
    assert.match(clock, /08.15/)
    assert.equal(localMinute(nextRun, now), clock)
    assert.equal(nextRunTitle(nextRun, now), `${fullTime(nextRun)} · ${relTime(nextRun, now)}`)
  })
})

test('fullTime shows the date, time and time zone', () => {
  const s = fullTime('2026-11-02T13:59:00Z')
  assert.match(s, /2026/)
  assert.match(s, /\d{1,2}:59/)
  assert.ok(s.length > 'Nov 2, 2026, 13:59'.length, s)
})

test('fullTime is empty for a missing or invalid time', () => {
  assert.equal(fullTime(undefined), '')
  assert.equal(fullTime('not a time'), '')
})

test('deskTitle puts the page title before Desk, the Inbox count in front', () => {
  assert.equal(deskTitle(3, 'Milestone 14'), '(3) Milestone 14 · Desk')
  assert.equal(deskTitle(0, 'Milestone 14'), 'Milestone 14 · Desk')
  assert.equal(deskTitle(0, '\n  Milestone\n  14 '), 'Milestone 14 · Desk')
})

test('deskTitle is Desk on a page without a title', () => {
  for (const page of [undefined, null, '', '  ']) {
    assert.equal(deskTitle(0, page), 'Desk')
    assert.equal(deskTitle(2, page), '(2) Desk')
  }
})

test('tokenCount abbreviates with k, M and B', () => {
  assert.equal(tokenCount(0), '0')
  assert.equal(tokenCount(950), '950')
  assert.equal(tokenCount(1000), '1k')
  assert.equal(tokenCount(1234), '1.2k')
  assert.equal(tokenCount(12_345), '12k')
  assert.equal(tokenCount(999_950), '1M')
  assert.equal(tokenCount(1_234_567), '1.2M')
  assert.equal(tokenCount(45_600_000), '46M')
  assert.equal(tokenCount(2_500_000_000), '2.5B')
})

const spend = {
  costUSD: '12.34',
  costKnown: true,
  unknownCalls: 0,
  inputTokens: 1000,
  outputTokens: 200,
  cacheReadTokens: 1_200_000,
  cacheWriteTokens: 0,
  calls: 3,
  subagentCalls: 0,
  durationMS: 1000,
}

test('costChip shows USD and tokens, n/a when the cost is unknown, never $0', () => {
  assert.equal(costChip({ costUSD: '12.34', costKnown: true, tokens: 1_201_200 }), '$12.34 · 1.2M tok')
  assert.equal(costChip({ costUSD: '', costKnown: false, tokens: 1500 }), 'n/a · 1.5k tok')
  assert.equal(costChip({ costUSD: '', costKnown: false, tokens: 0 }), 'n/a')
  // Summed over tasks, or legacy runs only: no tokens to show.
  assert.equal(costChip({ costUSD: '1.75', costKnown: true, tokens: 0 }), '$1.75')
  assert.equal(costChip(undefined), '')
})

test('cost groups thousands in the browser locale, keeps <$0.01 and $0', () => {
  const usd = (v) => new Intl.NumberFormat(undefined, { style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(v)
  assert.equal(cost('2614.69'), usd(2614.69))
  // Under en-US (node's locale without LANG, as in CI) that is $2,614.69.
  if (new Intl.NumberFormat().resolvedOptions().locale === 'en-US') assert.equal(cost('2614.69'), '$2,614.69')
  assert.equal(cost('12.3'), usd(12.3))
  assert.equal(cost('0.004'), '<$0.01')
  assert.equal(cost('0'), '$0')
  assert.equal(cost(''), '$0')
  assert.equal(cost(undefined), '$0')
})

test('cronText: a fixed time daily, on weekdays, weekends or listed days, with the zone', () => {
  assert.equal(cronText('15 7 * * *', 'Europe/Berlin'), 'daily at 07:15 Europe/Berlin')
  assert.equal(cronText('15 7 * * *'), 'daily at 07:15 UTC')
  assert.equal(cronText('0 9 * * 1-5', ''), 'weekdays at 09:00 UTC')
  assert.equal(cronText('0 9 * * MON-FRI'), 'weekdays at 09:00 UTC')
  assert.equal(cronText('30 18 * * 0,6'), 'weekends at 18:30 UTC')
  assert.equal(cronText('30 18 * * 6,7'), 'weekends at 18:30 UTC', '7 is Sunday')
  assert.equal(cronText('0 9 * * 1,3'), 'Mon, Wed at 09:00 UTC')
  assert.equal(cronText('0 9 * * 1-4'), 'Mon–Thu at 09:00 UTC')
  assert.equal(cronText('0 9 * * 1-3,5'), 'Mon–Wed, Fri at 09:00 UTC')
  assert.equal(cronText('0 9 * * 0-6'), 'daily at 09:00 UTC')
  assert.equal(cronText('  5  23 * * 2 '), 'Tue at 23:05 UTC')
})

test('cronText: intervals of minutes and hours, without a zone', () => {
  assert.equal(cronText('*/15 * * * *', 'Europe/Berlin'), 'every 15 minutes')
  assert.equal(cronText('*/1 * * * *'), 'every minute')
  assert.equal(cronText('* * * * *'), 'every minute')
  assert.equal(cronText('0 */2 * * *'), 'every 2 hours')
  assert.equal(cronText('0 * * * *'), 'every hour')
})

test('cronText: other forms are null, so the caller shows the raw cron', () => {
  for (const expr of [
    '0 0 1 * *',
    '0 9 * 1 *',
    '0 9,17 * * *',
    '0 9-17 * * *',
    '*/15 9 * * *',
    '15 */2 * * *',
    '0 9 * * */2',
    '0 9 * * 5-1',
    '0 9 * * 8',
    '60 9 * * *',
    '0 24 * * *',
    '*/0 * * * *',
    '@daily',
    '0 9 * *',
    '',
    undefined,
  ]) {
    assert.equal(cronText(expr), null, String(expr))
  }
})

test('costTooltip breaks down what is known', () => {
  const tip = costTooltip({ costUSD: '12.34', costKnown: true, tokens: 1_201_200, costFrom: 'calls', spend })
  assert.match(tip, /Input 1,000 · output 200 tokens/)
  assert.match(tip, /Cache read 1,200,000 · cache write 0 tokens/)
  assert.match(tip, /3 calls/)
  assert.doesNotMatch(tip, /without a known cost|before calls/)

  const partial = costTooltip({
    costUSD: '2.00',
    costKnown: true,
    tokens: 10,
    costFrom: 'calls',
    spend: { ...spend, calls: 1, unknownCalls: 1, legacyCostUSD: '2.00' },
  })
  assert.match(partial, /1 call without a known cost/)
  assert.match(partial, /\$2\.00 from runs before calls were recorded/)

  assert.match(costTooltip({ costUSD: '1.75', costKnown: true, tokens: 0, costFrom: 'tasks' }), /current tasks.*could not be read/)
  // The project list's copy is from calls, without the breakdown.
  assert.equal(costTooltip({ costUSD: '1.75', costKnown: true, tokens: 9, costFrom: 'calls' }), 'Summed from the agent calls.')
})

test('deferringEngine reads the usage limit marked deferred', () => {
  const until = '2026-11-05T15:00:00Z'
  const routed = { engine: 'claude', until }
  assert.equal(deferringEngine({ usageLimits: [routed, { engine: 'cursor', until, deferred: true }] }), 'cursor')
  assert.equal(deferringEngine({ usageLimits: [routed] }), undefined, 'a routed limit defers nothing')
  assert.equal(deferringEngine({}), undefined, 'a task an older release deferred names no engine')
})

test('durationShort: minutes, hours and days in at most two units', () => {
  assert.equal(durationShort(0), '0m')
  assert.equal(durationShort(59), '<1m')
  assert.equal(durationShort(60), '1m')
  assert.equal(durationShort(45 * 60 + 59), '45m')
  assert.equal(durationShort(3600), '1h')
  assert.equal(durationShort(3 * 3600 + 5 * 60), '3h 5m')
  assert.equal(durationShort(86400), '1d')
  assert.equal(durationShort(2 * 86400 + 4 * 3600 + 59 * 60), '2d 4h')
})

test('durationShort: a negative or invalid span is a dash', () => {
  assert.equal(durationShort(-1), '—')
  assert.equal(durationShort(Number.NaN), '—')
  assert.equal(durationShort(Number.POSITIVE_INFINITY), '—')
})

test('loginLasts: renewing names the date, fixed the time', () => {
  const now = new Date('2026-11-12T10:00:00').getTime()
  const day = (s) => new Date(s).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
  const renewing = loginLasts({ renewing: true, idleUntil: '2026-11-19T10:00:00' }, now)
  assert.equal(renewing, `Signed in until ${day('2026-11-19T10:00:00')} unless you are away longer`)
  const today = loginLasts({ renewing: false, idleUntil: '2026-11-12T22:30:00' }, now)
  assert.match(today, /^Signed in until \d{1,2}:30/)
  assert.ok(!today.includes(day('2026-11-12T22:30:00')), today)
  const other = loginLasts({ renewing: false, idleUntil: '2026-11-13T08:00:00' }, now)
  assert.ok(other.startsWith(`Signed in until ${day('2026-11-13T08:00:00')}, `), other)
  assert.equal(loginLasts({ renewing: true, idleUntil: null }, now), null)
  assert.equal(loginLasts({ renewing: false }, now), null)
})

test('resetLabel: the reset time while ahead, "reset <time>" once past, null without a time', () => {
  const now = new Date('2026-11-12T10:00:00').getTime()
  const hm = (s) => new Date(s).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  const wd = (s) => new Date(s).toLocaleDateString(undefined, { weekday: 'short' })
  assert.deepEqual(resetLabel('2026-11-12T14:05:00', now), { text: `resets ${hm('2026-11-12T14:05:00')}`, past: false })
  assert.deepEqual(resetLabel('2026-11-17T09:00:00', now), { text: `resets ${wd('2026-11-17T09:00:00')} ${hm('2026-11-17T09:00:00')}`, past: false })
  assert.deepEqual(resetLabel('2026-11-12T09:59:00', now), { text: `reset ${hm('2026-11-12T09:59:00')}`, past: true })
  assert.deepEqual(resetLabel('2026-11-12T10:00:00', now), { text: `reset ${hm('2026-11-12T10:00:00')}`, past: true })
  for (const none of [undefined, null, '', 'not a time']) assert.equal(resetLabel(none, now), null)
})

test('errorMessage is the message of an Error and the string of anything else', () => {
  assert.equal(errorMessage(new Error('boom')), 'boom')
  assert.equal(errorMessage('plain'), 'plain')
  assert.equal(errorMessage(404), '404')
})

test('plural takes the one form for 1 and the many form otherwise', () => {
  assert.equal(plural(1, 'call'), 'call')
  assert.equal(plural(0, 'call'), 'calls')
  assert.equal(plural(2, 'entry', 'entries'), 'entries')
})

test('researchRoute encodes the namespace and the name', () => {
  assert.equal(researchRoute('team a', 'r/1'), '/research/team%20a/r%2F1')
})

test('milestoneIssueURL swaps the milestone for the issue', () => {
  assert.equal(milestoneIssueURL('https://gitlab.example/g/p/-/milestones/4', 12), 'https://gitlab.example/g/p/-/issues/12')
})

test('dateLabel is the local date, empty for a missing or invalid time', () => {
  assert.equal(dateLabel('2026-11-02T13:59:00Z'), new Date('2026-11-02T13:59:00Z').toLocaleDateString())
  assert.equal(dateLabel(undefined), '')
  assert.equal(dateLabel('not a time'), '')
})

test('doneTime: just now, minutes and hours rounded down, then the date', () => {
  inBerlin(() => {
    const now = Date.parse('2026-12-10T12:00:00Z')
    const ago = (s) => doneTime(new Date(now - s * 1000).toISOString(), now)
    assert.equal(ago(30), 'just now')
    assert.equal(ago(-120), 'just now')
    assert.equal(ago(59), 'just now')
    assert.equal(ago(60), '1m ago')
    assert.equal(ago(10 * 60), '10m ago')
    assert.equal(ago(59 * 60 + 59), '59m ago')
    assert.equal(ago(3600), '1h ago')
    assert.equal(ago(95 * 60), '1h ago')
    assert.equal(ago(23 * 3600 + 59 * 60), '23h ago')
    const day = new Date(now - 86400 * 1000)
    assert.equal(ago(86400), day.toLocaleDateString(undefined, { day: 'numeric', month: 'short' }))
  })
})

test('doneTime: the year only when it is not now\'s local year', () => {
  inBerlin(() => {
    const now = Date.parse('2026-12-10T12:00:00Z')
    const same = '2026-12-08T10:00:00Z'
    const earlier = '2025-12-08T10:00:00Z'
    assert.equal(doneTime(same, now), new Date(same).toLocaleDateString(undefined, { day: 'numeric', month: 'short' }))
    assert.equal(doneTime(earlier, now), new Date(earlier).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }))
    assert.match(doneTime(earlier, now), /2025/)
    assert.doesNotMatch(doneTime(same, now), /2026/)
    // 23:30 UTC on 31 Dec is already 1 Jan in Berlin: local years differ.
    const newYear = Date.parse('2025-12-31T23:30:00Z')
    assert.match(doneTime('2025-12-29T12:00:00Z', newYear), /2025/)
  })
})

test('doneTime is empty for a missing or invalid time', () => {
  for (const none of [undefined, null, '', 'not a time']) assert.equal(doneTime(none, Date.now()), '')
})

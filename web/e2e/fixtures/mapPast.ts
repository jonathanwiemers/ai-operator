import type { MapCard, MapSnapshot, MilestoneView, PastMilestones } from '../../src/generated/views'
import { ago, cost } from './clock'
import { map } from './map'
import { milestone14 } from './mapPages'
import { shopURL } from './task'

// The finished milestones of a project: on its own map of the live map they stand by
// month below what runs. Their numbers begin far above those of the fixture map.
export const shop = 'team-a/shop'
export const past = (iid: number) => `${shop}/m${iid}`
export const month = (name: string) => `${shop}/past/${name}`
const titles = ['Gift cards', 'Faster checkout', 'A shop page for every brand, with its own pictures, opening hours and a way to follow what is new there', 'Refunds', 'Stock in two warehouses']

// pastOf are n milestones, newest first, perMonth of them in each month from November
// 2026 back. The first is %<first>.
export function pastOf(n: number, perMonth = 14, first = 1000): PastMilestones {
  const milestones = Array.from({ length: n }, (_, i) => ({
    iid: first - i,
    title: titles[i % titles.length]!,
    webURL: `${shopURL}/-/milestones/${first - i}`,
    startedAt: new Date(Date.UTC(2026, 10 - Math.floor(i / perMonth), 3)).toISOString(),
    doneAt: new Date(Date.UTC(2026, 10 - Math.floor(i / perMonth), 8, 12, 0, -i)).toISOString(),
    merged: 8,
    total: 9,
    version: `2026.${11 - (Math.floor(i / perMonth) % 11)}.${i}`,
  }))
  return { milestones, history: true, more: false }
}

// withDone is a map where the shop has so many, more changes its cards.
export const withDone = (done: number, more: (c: MapCard) => MapCard | null = (c) => c, from: MapSnapshot = map): MapSnapshot => {
  const cards = from.cards.flatMap((c) => more(c.id === shop ? { ...c, projectInfo: { ...c.projectInfo!, done } } : c) ?? [])
  const has = new Set(cards.map((c) => c.id))
  return { ...from, cards, links: from.links.filter((l) => has.has(l.from) && has.has(l.to)) }
}
// idle is one where nothing runs in the shop.
export const idle = (done: number) => withDone(done, (c) => (c.id === shop ? { ...c, state: 'idle', projectInfo: { path: shop, state: { state: 'idle' }, done } } : c.project === 'shop' ? null : c))

// finished is the page's answer for one of them, as the history has it.
const { figures: _, ...row } = milestone14.issues[0]!
export const finished = (iid: number): MilestoneView => ({
  ...milestone14,
  ...cost('41.20', 9_300_000),
  iid,
  title: titles[0]!,
  webURL: `${shopURL}/-/milestones/${iid}`,
  state: 'done',
  stored: true,
  startedAt: ago(60 * 24 * 40),
  doneAt: ago(60 * 24 * 37),
  tasks: [],
  issues: [
    ...Array.from({ length: 12 }, (_, i) => ({ ...row, iid: 500 + i, title: `Gift card, part ${i + 1}`, mergeRequestIID: 700 + i, mergedAt: ago(60 * 24 * 38 - i), version: '2026.10.4', figures: { ...milestone14.issues[0]!.figures!, ...cost('2.10', 400_000) } })),
    { iid: 520, title: 'Print gift cards', state: 'skipped' },
  ],
  releases: [{ ...milestone14.releases[0]!, version: '2026.10.4', issues: [511] }],
  retrospective: {
    text: '# What went well\n\nThe **first** part was small. <img src=x onerror="document.title=1">',
    postedAt: ago(60 * 24 * 37),
    followUps: [
      { number: 1, title: 'Gift cards by post', state: 'issue', targetIID: 531, targetURL: `${shopURL}/-/issues/531` },
      { number: 2, title: 'A nicer picture', state: 'dismissed' },
    ],
  },
})
// bare is one of which little is stored.
export const bare = (iid: number): MilestoneView => ({
  ...finished(iid),
  costUSD: '',
  costKnown: false,
  tokens: 0,
  startedAt: undefined,
  issues: [{ iid: 500, title: 'Gift card, part 1', state: 'merged' }],
  releases: [],
  retrospective: undefined,
})

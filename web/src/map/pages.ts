// Which card of the live map opens which page, and when a push of the wheel or
// two fingers opens or closes one (docs/specs/desk-live-map.spec.md, "L1. Pages
// at the end of the zoom"). No DOM here: node tests it.
import type { LocationQueryValue } from 'vue-router'
import type { MapCard, MapLink, ReleaseView } from '../generated/views'

type Get = (id: string) => MapCard | undefined

// planIdOf is the plan that a draft or a requirement is in, null for other cards. Their
// ids are paths: <plan>/d2/r3.
export const planIdOf = ({ id, kind }: Pick<MapCard, 'id' | 'kind'>): string | null => (kind === 'draft' || kind === 'requirement' ? id.replace(/\/d\d+(\/r\d+)?$/, '') : null)

// pageFor is the card whose page a card opens: its own, or that of the issue, the
// milestone or the plan it belongs to. null: it has none, and the zoom ends there.
export function pageFor(card: MapCard, get: Get, links: MapLink[]): string | null {
  if (['milestone', 'queue', 'issue', 'plan'].includes(card.kind)) return card.id
  if (card.kind === 'release') return card.parent ?? null
  const plan = planIdOf(card)
  if (plan) return plan
  // A pipeline tests a merge request, which belongs to an issue.
  let at: MapCard | undefined = card
  for (let i = 0; at && at.kind !== 'issue' && at.kind !== 'milestone' && i < 3; i++) {
    const from = links.filter((l) => l.from === at!.id)
    const next = (from.find((l) => l.kind === 'belongs') ?? from.find((l) => l.kind === 'on'))?.to
    at = next ? get(next) : undefined
  }
  return at?.kind === 'issue' ? at.id : null
}

// pageAt is the address of a card's page, over the map or its list (view). state says
// where it was opened from, so that Back to the map is a step back when it was the
// map.
export const pageAt = (id: string, from: 'map' | 'page' = 'map', view?: LocationQueryValue | LocationQueryValue[]) => ({ name: 'map' as const, query: { view, at: id, page: '1' }, state: { mapPage: from } })

// The wheel's events come in pushes: one is new after a short time without any.
// A push that opened or closed a page is spent: what is left of it, a trackpad
// goes on for a second, does nothing more.
const gap = 160
let last = -Infinity
let spent = false
export function pushed(at: number): 'new' | 'same' | 'spent' {
  const fresh = at - last > gap
  last = at
  if (fresh) spent = false
  return fresh ? 'new' : spent ? 'spent' : 'same'
}
export function spend() {
  spent = true
}

// Groups are the issues of a milestone as its page lists them.
export interface Groups {
  now: MapCard[]
  next: MapCard[]
  done: MapCard[]
}

const urgency = (c: MapCard) => (c.needs?.length ? 0 : ['failed', 'overdue'].includes(c.state) ? 1 : ['running', 'slow'].includes(c.state) ? 2 : 3)

// groupsOf: what has begun, what needs its owner or failed first; what has not,
// in the order of the build; and what is done, the newest first.
export function groupsOf(issues: MapCard[]): Groups {
  const place = (c: MapCard) => c.issueInfo?.position ?? Infinity
  const inOrder = [...issues].sort((a, b) => place(a) - place(b))
  const begun = (c: MapCard) => urgency(c) < 3 || c.issueInfo?.state === 'active'
  const left = inOrder.filter((c) => c.state !== 'done')
  const time = (c: MapCard) => Date.parse(c.issueInfo?.mergedAt ?? '') || 0
  return {
    now: left.filter(begun).sort((a, b) => urgency(a) - urgency(b)),
    next: left.filter((c) => !begun(c)),
    done: inOrder.filter((c) => c.state === 'done').reverse().sort((a, b) => time(b) - time(a)),
  }
}

const isOut = (r: Pick<ReleaseView, 'state'>) => r.state === 'Released' || r.state === 'AlreadyReleased'
const isOpen = (r: Pick<ReleaseView, 'state'>) => !isOut(r) && !['NotNeeded', 'NotApplicable', 'Dropped'].includes(r.state)

// releaseOf is the release an issue goes out with: the one that names it, one that is
// out before one that failed or is to come, else one that had it already, else the
// first that is still to come and runs after it or after one behind it. One that was
// out before its turn names no issue: it has the merge of the issue it runs after, and
// what was merged before that. mergedAt says when an issue was merged. The server has
// the same rule (internal/ui/map_facts.go).
export function releaseOf(iid: number, releases: ReleaseView[], order: number[], mergedAt: (iid: number) => string | undefined): ReleaseView | undefined {
  const names = releases.filter((r) => r.issues?.includes(iid))
  const named = names.find(isOut) ?? names.find(isOpen)
  if (named) return named
  const time = (n: number) => Date.parse(mergedAt(n) ?? '')
  const inTime = (rs: ReleaseView[]) => rs.sort((a, b) => order.indexOf(a.afterIssue!) - order.indexOf(b.afterIssue!))[0]
  const had = inTime(releases.filter((r) => r.state === 'AlreadyReleased' && !r.issues?.length && r.afterIssue && time(iid) <= time(r.afterIssue)))
  if (had) return had
  const at = order.indexOf(iid)
  return inTime(releases.filter((r) => isOpen(r) && r.afterIssue && order.indexOf(r.afterIssue) >= at))
}
// versionOf is the version an issue is in, once it is out.
export const versionOf = (r?: Pick<ReleaseView, 'state' | 'version'>) => (r && isOut(r) ? r.version : undefined)

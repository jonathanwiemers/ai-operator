// A milestone's Inbox items, which the server sends with its view: they say
// which of its problems need an owner. The fixtures and the specs change a
// milestone's pause, holds and prompts by hand, so the items are worked out
// from them when the milestone is served. A problem the operator works on
// (report.progress), one whose fix is in CI and a question with a time to answer itself have none.
import { pausedInCI } from '../../src/projectState'
import type { InboxItem, MilestoneView } from '../../src/types'

const project = { namespace: 'team-a', project: 'shop' }

// served is the milestone with its Inbox items; its own ones stay.
export function served(m: MilestoneView): MilestoneView {
  if (m.stored || m.inbox?.length) return m
  const item = (key: string, it: Pick<InboxItem, 'kind' | 'title' | 'reason'> & Partial<InboxItem>): InboxItem => ({
    ...project, milestoneIID: m.iid, key: `team-a/shop/${it.kind}/${m.iid}/${key}`, ...it,
  })
  const ap = m.autopilot
  const fixed = new Set(ap?.items.filter((i) => i.work?.held).map((i) => i.iid))
  const holds = ap?.holds?.filter((h) => !h.report?.progress && !fixed.has(h.iid)) ?? []
  const paused = ap?.phase === 'Paused' && !ap.report?.progress && ap.pauseKind !== 'owner' && !pausedInCI(m.state, m.work)
  const pauseIID = ap?.pauseIssue ?? ap?.pausedFor ?? 0
  const prompts = m.prompts?.filter((p) => (p.state === 'open' && !p.answerAt) || p.toDo) ?? []
  return {
    ...m,
    inbox: [
      ...(paused ? [item(`${ap.pauseKind}`, { kind: 'pause', issueIID: pauseIID || undefined, pauseKind: ap.pauseKind, title: m.title, reason: ap.pausedReason ?? '' })] : []),
      ...holds.map((h) => item(`hold-${h.iid}`, { kind: 'pause', hold: true, issueIID: h.iid, title: h.title ?? '', reason: h.reason, at: h.since })),
      ...prompts.map((p) => item(p.id, { kind: 'prompt', promptID: p.id, issueIID: p.issueIID, title: m.title, reason: 'question', question: p.question, at: p.postedAt })),
      ...(m.pilot?.proposals ?? []).map((p) => item(`P${p.id}`, { kind: 'proposal', title: m.title, reason: p.summary, at: p.postedAt })),
    ],
  }
}

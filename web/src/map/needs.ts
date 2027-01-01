// What a card of the live map needs from an owner, as the panel shows it
// (docs/specs/desk-live-map.spec.md, "A. Act on the map"): each Inbox item of
// the card becomes the block of the other pages that answers it. No DOM here:
// node tests it.
import type { InboxItem, LooseIssues, MilestoneView, PromptView, ProposalView } from '../generated/views'
import { opens, queueRows, type QueueRow } from '../looseIssues.ts'
import { pausePrompt } from '../pauseCard.ts'
import { promptWaits } from '../promptCard.ts'
import { whereItStands, type Need } from '../whereItStands.ts'

// Block is one thing to answer; items are the keys of what it answers. question
// is an agent's: its task has it (promptID, else each open one but those of
// skip). since is when a milestone's pause began. link leads to a page, for what has no buttons in the panel.
export type Block = { key: string; items: string[] } & (
  | { kind: 'milestone'; need: Need & { kind: 'problem' }; since?: string }
  | { kind: 'prompt'; prompt: PromptView }
  | { kind: 'proposal'; proposal: ProposalView; queue: boolean }
  | { kind: 'queue'; row: QueueRow }
  | { kind: 'question'; item: InboxItem; task: string; promptID?: string; skip: string[] }
  | { kind: 'dependency' | 'plan' | 'link'; item: InboxItem }
)

const time = (it: InboxItem) => Date.parse(it.at ?? '') || Infinity
// asks: a milestone or the queue has the buttons for it.
const asks = (it: InboxItem) => ['prompt', 'proposal', 'pause', 'problem'].includes(it.kind)
const agents = (it: InboxItem) => it.kind === 'prompt' && it.reason === 'needsInput' && !!it.task

// loads says which pages the blocks of these items come from.
export function loads(items: InboxItem[]): { milestone: number; queue: boolean } {
  const own = items.filter((it) => asks(it) && !agents(it))
  return { milestone: own.find((it) => !it.queue && it.milestoneIID)?.milestoneIID ?? 0, queue: own.some((it) => it.queue) }
}

// promptsOf are all the questions the block of a milestone's problem shows.
function promptsOf(m: MilestoneView, need: Need): string[] {
  if (need.kind !== 'problem') return []
  const kind = need.problem.paused ? m.autopilot?.pauseKind : need.problem.hold?.kind
  return [...need.problem.prompts, pausePrompt(kind, m.prompts) ?? []].flat().map((p) => p.id)
}

// needBlocks are the blocks of a card's items, the oldest first. Two items one
// block answers are one. An item whose page has not loaded yet is left out; one
// its page does not have is a link, unless seen: it was a block before, so it
// was answered and the map does not know yet.
export function needBlocks(items: InboxItem[], v: { milestone: MilestoneView | null; loose: LooseIssues | null; now: number }, seen: (key: string) => boolean): Block[] {
  const sorted = [...items].sort((a, b) => time(a) - time(b) || 0)
  const m = v.milestone
  const stands = m ? whereItStands(m, v.now) : null
  const needs = stands ? [stands.top, ...stands.rest].flatMap((n) => n ?? []) : []
  // One without a pause, a hold or a question has nothing to answer here.
  const problems = needs.filter((n): n is Need & { kind: 'problem' } => n.kind === 'problem' && (n.problem.paused || !!n.problem.hold || n.problem.prompts.length > 0))
  const rows = v.loose ? queueRows(v.loose) : []
  // The milestone does not say when its pause began, its item does.
  const problemBlock = (it: InboxItem, need: Need & { kind: 'problem' }): Block => ({
    key: need.key,
    items: [it.key],
    kind: 'milestone',
    need,
    since: sorted.find((o) => o.pausedSince && !o.queue && problemOf(o) === need)?.pausedSince,
  })
  const blockOf = (it: InboxItem): Block[] => {
    const at = { key: it.key, items: [it.key] }
    const link: Block[] = seen(it.key) ? [] : [{ ...at, kind: 'link', item: it }]
    // question is what the agent asks when that is why the issue stands still.
    const question = (task: string | undefined, shown: PromptView[]): Block[] =>
      it.pauseKind === 'needsInput' && task ? [{ ...at, key: `question-${task}`, kind: 'question', item: it, task, skip: shown.map((p) => p.id) }] : []
    if (it.kind === 'dependency' || it.kind === 'plan') return [{ ...at, kind: it.kind, item: it }]
    if (agents(it)) return [{ ...at, key: `question-${it.task}-${it.promptID}`, kind: 'question', item: it, task: it.task!, promptID: it.promptID, skip: [] }]
    if (!asks(it)) return link
    if (it.queue) {
      if (!v.loose) return []
      if (it.kind === 'proposal') {
        const proposal = v.loose.proposals.find((p) => p.id === it.proposalID)
        return proposal ? [{ ...at, key: `P${proposal.id}`, kind: 'proposal', proposal, queue: true }] : link
      }
      const row = rows.find((r) => (it.promptID ? r.prompts.some((p) => p.id === it.promptID) : !r.proposal && r.iid === (it.issueIID ?? 0) && (opens(r) || r.paused)))
      return row ? [{ ...at, key: `queue-${row.key}`, kind: 'queue', row }, ...question(row.item?.task, row.prompts)] : link
    }
    if (!m) return []
    if (it.kind === 'proposal') {
      const proposal = m.pilot?.proposals?.find((p) => p.id === it.proposalID)
      return proposal ? [{ ...at, key: `P${proposal.id}`, kind: 'proposal', proposal, queue: false }] : link
    }
    if (it.promptID) {
      // A problem that is an item of its own shows its questions itself.
      const own = problems.find((n) => promptsOf(m, n).includes(it.promptID!) && sorted.some((o) => (o.kind === 'pause' || o.kind === 'problem') && !o.queue && problemOf(o) === n))
      if (own) return [problemBlock(it, own)]
      const prompt = m.prompts.find((p) => p.id === it.promptID && promptWaits(p))
      return prompt ? [{ ...at, key: prompt.id, kind: 'prompt', prompt }] : link
    }
    const need = problemOf(it)
    if (!need) return link
    const iid = need.problem.iid
    return [problemBlock(it, need), ...question(m.autopilot?.items.find((i) => i.iid === iid)?.task, need.problem.prompts)]
  }
  // A milestone's pause is the problem of the issue it waits for.
  function problemOf(it: InboxItem) {
    return problems.find((n) => n.key === `issue-${it.issueIID ?? 0}`) ?? (it.kind === 'pause' && !it.hold ? problems.find((n) => n.problem.paused) : undefined)
  }
  const out = new Map<string, Block>()
  for (const b of sorted.flatMap(blockOf)) {
    const had = out.get(b.key)
    if (had) had.items.push(...b.items)
    else out.set(b.key, b)
  }
  return [...out.values()]
}

// What an item that waits for an owner says, the same in the Inbox, on the
// live map and on the milestone's page: first what to decide, then what it
// blocks, then how long it waits. Questions, reasons and titles are untrusted:
// plain text, without the marks of bold and code.
import { firstSentence } from './chatView.ts'
import { plural } from './format.ts'
import { inboxReason } from './inboxRoute.ts'
import type { InboxItem } from './types'

type Asks = Pick<InboxItem, 'kind' | 'title' | 'reason' | 'toDo' | 'question'>

export const unmarked = (s?: string): string => (s ?? '').replace(/\*\*|`/g, '').trim()

// asksLine is what to decide: what an owner chose to do by hand, else the
// question, else what is wrong in one sentence. Of other kinds the title says
// it, unless it is the one shown already (shown).
export function asksLine(n: Asks, shown?: string): string {
  if (n.toDo) return unmarked(inboxReason(n))
  if (n.question) return unmarked(n.question)
  const wrong = n.kind === 'problem' || n.kind === 'pause' ? firstSentence(unmarked(n.reason), Infinity) : ''
  return wrong || unmarked(n.title && n.title !== shown ? n.title : inboxReason(n))
}

// blocksLine names the open issues that wait for it: "Blocks #1384 and #1385".
// Of more than most the rest is a number.
export function blocksLine(n: Pick<InboxItem, 'blocks'>, most = Infinity): string {
  const all = n.blocks ?? []
  const named = all.slice(0, most).map((iid) => `#${iid}`)
  const last = all.length > most ? `${all.length - most} more` : named.pop()
  return last ? `Blocks ${named.length ? `${named.join(', ')} and ` : ''}${last}` : ''
}

// restLine is what stands below what to decide.
export const restLine = (n: InboxItem, now: number, most?: number): string => [blocksLine(n, most), waitsLine(n, now)].filter(Boolean).join(' · ')

// needName is all of it in one line, for a screen reader.
export function needName(n: InboxItem, now: number, shown?: string): string {
  const asks = asksLine(n, shown)
  return [/[.!?…]$/.test(asks) ? asks : asks && `${asks}.`, blocksLine(n) && `${blocksLine(n)}.`, waitsLine(n, now)].filter(Boolean).join(' ')
}

// waitsLine is how long it waits at now: "Waiting for you for 2 h". Empty for
// what only tells something, and without a time.
export function waitsLine(n: Pick<InboxItem, 'kind' | 'at'>, now: number): string {
  const ms = now - Date.parse(n.at ?? '')
  if (Number.isNaN(ms) || n.kind === 'budgetWarning' || n.kind === 'pilotError') return ''
  const min = Math.floor(ms / 60_000)
  if (min < 1) return 'Waiting for you since just now'
  const [h, d] = [Math.floor(min / 60), Math.floor(min / 1440)]
  return `Waiting for you for ${h < 1 ? `${min} min` : h < 48 ? `${h} h` : `${d} ${plural(d, 'day')}`}`
}

import type { RouteLocationRaw } from 'vue-router'
import { dayLabel, sameLocalDay, type StreamItem } from './stream.ts'
import { promptAnsweredSummary } from './promptCard.ts'
import type { ChatMessage, ChatState, StreamEvent } from './types'

// The pure part of DeskChat (web/src/ui/DeskChat.vue): Desk events and chat
// turns as Nuxt UI chat messages, the problem prefix, the entries newest
// first (an owner message with its answers), the state line and the scroll
// anchor rule.

// DeskChatRole: user = an owner, assistant = the pilot or an agent,
// system = an operator event (shown compact).
export type DeskChatRole = 'user' | 'assistant' | 'system'

// DeskChatSend is a message of the owner on its way: sending until the API
// answers, sent after, failed with the error.
export type DeskChatSend = 'sending' | 'sent' | 'failed'

// DeskChatMeta is what DeskChat shows around the text.
interface DeskChatMeta {
  at?: string
  author?: string
  kind?: string
  send?: DeskChatSend
  error?: string
  // state: the server's state of an owner's message (queued, delivered,
  // answered), for the state line (stateLine).
  state?: ChatState
  // event: the stream event the message came from (the caller's slots
  // render it).
  event?: StreamEvent
  // chat: the Desk chat message it came from (TaskChat, PlanChat render it
  // with ChatTurn).
  chat?: ChatMessage
  // card: shown as the caller's card (content slot) without a bubble or
  // muted text; notes: a stream thread's notes; day: the day label above it
  // when it starts a new day (streamMessages).
  card?: boolean
  notes?: StreamEvent[]
  day?: string
  // link: a Desk link after the text (a note's "Task logs").
  link?: { label: string; to: RouteLocationRaw }
}

// DeskChatMessage is Nuxt UI's message shape (UIMessage of the `ai` package,
// which the Desk does not depend on).
export interface DeskChatMessage {
  id: string
  role: DeskChatRole
  parts: { type: 'text'; text: string }[]
  metadata: DeskChatMeta
}

// stripPrefix hides a composer prefix ("problem: #42") at the start of a
// body, with the blank line after it; a longer token ("problem: #421") is
// not the prefix and stays.
export function stripPrefix(body: string, prefix?: string): string {
  if (!prefix) return body
  const t = body.trimStart()
  if (!t.startsWith(prefix)) return body
  const rest = t.slice(prefix.length)
  if (/^[\p{L}\p{N}]/u.test(rest)) return body
  return rest.trimStart()
}

// eventRole is the side of a stream event in a chat.
export function eventRole(e: Pick<StreamEvent, 'kind'>): DeskChatRole {
  switch (e.kind) {
    case 'chat.user':
      return 'user'
    case 'chat.agent':
    case 'pilot.acted':
      return 'assistant'
    default:
      return 'system'
  }
}

// eventMessage is one stream event as a message: a chat turn's body (the
// prefix hidden), else the event's one-line summary.
export function eventMessage(e: StreamEvent, prefix?: string): DeskChatMessage {
  const role = eventRole(e)
  const body = typeof e.data?.body === 'string' && e.data.body ? e.data.body : ''
  const summary = e.kind === 'prompt.answered' ? promptAnsweredSummary(e) : e.summary
  const text = role === 'system' || !body ? summary : stripPrefix(body, prefix)
  return {
    id: `${e.kind}:${e.id}`,
    role,
    parts: [{ type: 'text', text: text || e.kind }],
    metadata: {
      at: e.at,
      author: e.actor,
      kind: e.kind,
      event: e,
      state: e.kind === 'chat.user' && e.data?.state ? (e.data.state as ChatState) : undefined,
    },
  }
}

// eventMessages turns a page of events, newest first as the API returns
// them, into messages oldest first, as a chat shows them.
export function eventMessages(events: StreamEvent[], prefix?: string): DeskChatMessage[] {
  return events.map((e) => eventMessage(e, prefix)).reverse()
}

// chatMessages turns a task's or plan's chat, oldest first (chatTurns'
// chronological), into messages: an owner's on the right, the agent's on the
// left, the operator's errors as compact lines. A reply follows the message
// it answers.
export function chatMessages(chronological: ChatMessage[]): DeskChatMessage[] {
  return chronological.map((m) => ({
    id: `chat:${m.id}`,
    role: m.role === 'user' ? 'user' : m.role === 'agent' ? 'assistant' : 'system',
    parts: [{ type: 'text', text: m.body ?? '' }],
    metadata: { at: m.at, kind: m.kind, chat: m, state: m.state },
  }))
}

// streamMessages turns stream items, newest first as groupThreads returns
// them, into cards oldest first, each new day's first with its label.
export function streamMessages(items: StreamItem[], now = Date.now()): DeskChatMessage[] {
  const out: DeskChatMessage[] = []
  let prev: string | undefined
  for (const it of [...items].reverse()) {
    const at = it.kind === 'thread' ? it.at : it.event.at
    const day = prev !== undefined && sameLocalDay(at, prev) ? undefined : dayLabel(at, now)
    prev = at
    out.push(
      it.kind === 'thread'
        ? { id: `thread:${it.key}`, role: 'system', parts: [{ type: 'text', text: '' }], metadata: { at, card: true, notes: it.notes, day } }
        : {
            id: `${it.event.kind}:${it.event.id}`,
            role: 'system',
            parts: [{ type: 'text', text: it.event.summary }],
            metadata: { at, card: true, event: it.event, kind: it.event.kind, day },
          },
    )
  }
  return out
}

// localMessage is the owner's message shown before the operator records it.
export function localMessage(id: string, text: string, at: string, send: DeskChatSend = 'sending'): DeskChatMessage {
  return { id: `local:${id}`, role: 'user', parts: [{ type: 'text', text }], metadata: { at, send } }
}

// ChatSnapshot is what DeskChat shows at one time: its messages and whether
// an answer is still expected.
export interface ChatSnapshot {
  messages: DeskChatMessage[]
  waiting: boolean
}

// firstSentence is a text's first sentence, cut at about max characters.
export function firstSentence(text: string, max = 140): string {
  const t = text.replace(/\s+/g, ' ').trim()
  const end = t.search(/[.!?…](\s|$)/)
  const s = end >= 0 ? t.slice(0, end + 1) : t
  if (s.length <= max) return s
  const cut = s.slice(0, max)
  const space = cut.lastIndexOf(' ')
  return `${(space > max / 2 ? cut.slice(0, space) : cut).trimEnd()}…`
}

// replyAnnouncement is what the announcer says when a reply is complete
// (Decision 7 of docs/specs/desk-accessible.spec.md): "<author> replied:
// <first sentence>", once, never while it is written. A reply is complete
// when nothing is expected any more (waiting is false). It is the newest
// message that is not an operator event, by the pilot or an agent, and new
// since prev or prev was still waiting. A first load (prev empty) says
// nothing. The author is the message's, else replier, else "Reply".
export function replyAnnouncement(prev: ChatSnapshot, next: ChatSnapshot, replier?: string): string {
  if (next.waiting || !prev.messages.length) return ''
  const m = [...next.messages].reverse().find((x) => x.role !== 'system')
  if (!m || m.role !== 'assistant') return ''
  if (!prev.waiting && prev.messages.some((x) => x.id === m.id)) return ''
  const s = firstSentence(m.parts.map((p) => p.text).join(' '))
  if (!s) return ''
  const author = m.metadata.author || replier
  return author ? `${author} replied: ${s}` : `Reply: ${s}`
}

// ChatEntry is one message of a chat read newest first (an owner message,
// an answer, an operator line, a card). at is its time, by which entries
// sort. answered: an owner message has an answer (its state line says
// "Answered"). quote: on an answer that does not sit directly above the
// owner message it answers, that message's first sentence.
export interface ChatEntry {
  key: string
  message: DeskChatMessage
  at: number
  answered: boolean
  quote?: string
}

// serverId is the chat id of a message, which an answer's replyTo names.
function serverId(m: DeskChatMessage): number | undefined {
  if (m.metadata.chat) return m.metadata.chat.id
  const e = m.metadata.event
  return e?.kind === 'chat.user' ? e.id : undefined
}

function replyTo(m: DeskChatMessage): number | undefined {
  const r = m.metadata.chat?.replyTo || m.metadata.event?.data?.replyTo
  return typeof r === 'number' && r > 0 ? r : undefined
}

function timeOf(m: DeskChatMessage): number {
  const t = Date.parse(m.metadata.at ?? '')
  return Number.isNaN(t) ? 0 : t
}

// chatEntries turns messages, oldest first, into entries newest first, one
// per message (Decision 1 of the milestone "Desk: the newest chat message
// sits right under the text box"; it replaces the pairs of Decision 7 of the
// "Desk: one scroll" milestone). An
// answer marks the owner message its replyTo names as answered, without one
// the nearest earlier owner message; an answer to a message that is not
// loaded, an operator line and a card mark nothing. An answer whose replyTo
// names a loaded owner message that is not the entry directly below it
// quotes that message's first sentence (Decision 5).
export function chatEntries(messages: DeskChatMessage[]): ChatEntry[] {
  const out: ChatEntry[] = []
  const byId = new Map<number, ChatEntry>()
  const ownerOf = new Map<ChatEntry, ChatEntry>()
  let last: ChatEntry | undefined
  for (const m of messages) {
    const entry: ChatEntry = { key: m.id, message: m, at: timeOf(m), answered: false }
    out.push(entry)
    if (m.role === 'assistant' && !m.metadata.card) {
      const r = replyTo(m)
      const owner = r === undefined ? last : byId.get(r)
      if (owner) owner.answered = true
      if (owner && r !== undefined) ownerOf.set(entry, owner)
    }
    if (m.role !== 'user') continue
    last = entry
    const id = serverId(m)
    if (id !== undefined) byId.set(id, entry)
  }
  // Newest first; of the same time, the later one first.
  const sorted = out
    .map((e, i) => ({ e, i }))
    .sort((a, b) => b.e.at - a.e.at || b.i - a.i)
    .map((x) => x.e)
  sorted.forEach((e, i) => {
    const owner = ownerOf.get(e)
    if (owner && sorted[i + 1] !== owner) e.quote = firstSentence(owner.message.parts.map((p) => p.text).join(' '), 80)
  })
  return sorted
}

// elapsed is the time from at to now as m:ss.
function elapsed(at: string | undefined, now: number): string {
  const t = Date.parse(at ?? '')
  const s = Number.isNaN(t) ? 0 : Math.max(0, Math.floor((now - t) / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

type MessagePhase = 'sending' | 'notSent' | 'answered' | 'failed' | 'deferred' | 'pickedUp' | 'sent'

// messagePhase is the state of an owner message behind its state line and
// its Cockpit badge. answered: the message has an answer.
export function messagePhase(m: DeskChatMessage, answered: boolean): MessagePhase {
  const { send, state } = m.metadata
  if (send === 'sending') return 'sending'
  if (send === 'failed') return 'notSent'
  if (answered || state === 'answered') return 'answered'
  if (state === 'failed') return 'failed'
  if (state === 'deferred') return 'deferred'
  if (state === 'delivered') return 'pickedUp'
  return 'sent'
}

// stateLine is the line under an owner message (Decision 7): on its way,
// not sent, sent, picked up by the replier, answered; with the time since
// sending while it is not answered. answered: the message has an answer.
export function stateLine(m: DeskChatMessage, answered: boolean, now: number, replier = 'Pilot'): string {
  const { error, at } = m.metadata
  switch (messagePhase(m, answered)) {
    case 'sending':
      return 'Sending…'
    case 'notSent':
      return error ? `Not sent: ${error}` : 'Not sent'
    case 'answered':
      return 'Answered'
    case 'failed':
      return 'Failed'
    case 'deferred':
      return `Deferred · ${elapsed(at, now)}`
    case 'pickedUp':
      return `${replier} picked it up · ${elapsed(at, now)}`
    case 'sent':
      return `Sent · ${elapsed(at, now)}`
  }
}

// keepOffset is how far to scroll the page so the entry the reader is on
// stays in place after entries were inserted above it: its top (relative to
// the viewport) after the change minus before.
export function keepOffset(before: number, after: number): number {
  return after - before
}

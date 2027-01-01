import type { AgentPlanPhase } from './generated/api'
import type { AutopilotItem, ChatKind, ChatMessage, ChatState, TaskPhase } from './types'

type ChatWaitingKind = 'capacity' | 'starting' | 'answering'

export interface ChatWaitingInput {
  // Unanswered user message that waits for the agent (not a command).
  pending: boolean
  // Delivered to the task (Interrupt only applies then).
  delivered: boolean
  phase?: TaskPhase
  message?: string
  podName?: string
}

export interface ChatWaiting {
  kind: ChatWaitingKind
  label: string
  canInterrupt: boolean
}

// chatWaiting describes the honest status chip while a user turn is open.
// Queued/Pending/Blocked use the task's status message (capacity, blocked, …);
// a Running task without a pod that waits for room on a node shows that
// message; any other cold start without a pod says "starting the agent…";
// only Running/Idle with a pod is "the agent is answering…" (and Interrupt).
export function chatWaiting(input: ChatWaitingInput): ChatWaiting | null {
  if (!input.pending) return null
  const phase = input.phase
  const msg = (input.message || '').trim()
  const pod = !!(input.podName && input.podName.trim())

  if (phase === 'Queued' || phase === 'Pending' || phase === 'Blocked') {
    return {
      kind: 'capacity',
      label: msg || (phase === 'Blocked' ? 'blocked' : 'waiting for capacity'),
      canInterrupt: false,
    }
  }

  // A task that keeps its run slot stays Running without a pod while its
  // node has no room; the operator says so in the message.
  if (!pod && phase === 'Running' && /^waiting for (room on |a node )/.test(msg)) {
    return { kind: 'capacity', label: msg, canInterrupt: false }
  }

  if (!pod) {
    return {
      kind: 'starting',
      label: 'starting the agent…',
      canInterrupt: false,
    }
  }

  if (phase === 'Running' || phase === 'Idle') {
    return {
      kind: 'answering',
      label: 'the agent is answering…',
      canInterrupt: input.delivered,
    }
  }

  // Waiting / Hibernated / Archived / unknown with a pod: still not a live turn.
  return {
    kind: 'starting',
    label: 'starting the agent…',
    canInterrupt: false,
  }
}

// ChatCommand is the JSON body of kind "command" (docs/contributing/web-ui.md, "Chat commands").
export type ChatCommand =
  | { cmd: 'retry' }
  | { cmd: 'review' }
  | { cmd: 'use'; engine: 'claude' | 'claude-api' | 'cursor'; model: string; effort?: string }
  | { cmd: 'use'; default: true }
  | { cmd: 'effort'; effort: string }
  | { cmd: 'pause' }
  | { cmd: 'resume'; issue?: number }
  | { cmd: 'start' }
  | { cmd: 'unstart' }
  | { cmd: 'move'; to: 'top' | 'bottom' }
  | { cmd: 'move'; before: number }
  | { cmd: 'move'; after: number }
  | { cmd: 'restart' }
  | { cmd: 'endmilestone' }
  | { cmd: 'skip'; issue: number }
  | { cmd: 'unskip'; issue: number }
  | { cmd: 'startanyway'; issue: number }
  | { cmd: 'retryjobs'; issue: number }
  | { cmd: 'merge'; issue: number; sha: string }
  | { cmd: 'accept'; proposal: number }
  | { cmd: 'reject'; proposal: number }
  | { cmd: 'answer'; prompt: string; option: string }
  | { cmd: 'done' | 'reopen'; prompt: string }
  | { cmd: 'answer'; prompt: string; text: string }
  | { cmd: 'revisit'; decision: string }
  | { cmd: 'revisit'; decision: string; text: string }
  | { cmd: 'draft'; followUps: number[] }
  | { cmd: 'parallel'; parallel: number }
  | { cmd: 'take'; issues: number[] }
  | { cmd: 'drop'; issue: number }

// commandLabel turns a command row's body into a short chip; unparsable
// bodies fall back to the raw text.
export function commandLabel(body: string | undefined): string {
  if (body === undefined || body === '') return ''
  let raw: unknown
  try {
    raw = JSON.parse(body)
  } catch {
    return body
  }
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return body
  const o = raw as Record<string, unknown>
  const cmd = typeof o.cmd === 'string' ? o.cmd.toLowerCase().trim() : ''
  switch (cmd) {
    case 'retry':
      return 'retry'
    case 'review':
      return 'review again'
    case 'pause':
      return 'pause'
    case 'resume':
      return typeof o.issue === 'number' && o.issue > 0 ? `resume #${o.issue}` : 'resume'
    case 'start':
      return 'move to top'
    case 'unstart':
      return 'clear mark'
    case 'move':
      if (o.to === 'top' || o.to === 'bottom') return `move to ${o.to}`
      for (const k of ['before', 'after'] as const) {
        const n = o[k]
        if (typeof n === 'number' && n > 0) return `move ${k} %${n}`
      }
      return body
    case 'endmilestone':
      return 'end milestone'
    case 'restart':
      return 'restart run'
    case 'use':
      if (o.default === true) return 'use default'
      {
        const parts = ['use']
        if (typeof o.engine === 'string' && o.engine) parts.push(o.engine)
        if (typeof o.model === 'string' && o.model) parts.push(o.model)
        if (typeof o.effort === 'string' && o.effort) parts.push(o.effort)
        return parts.length > 1 ? parts.join(' ') : body
      }
    case 'effort':
      return typeof o.effort === 'string' && o.effort ? `effort ${o.effort}` : body
    case 'skip':
      return typeof o.issue === 'number' && o.issue > 0 ? `skip #${o.issue}` : body
    case 'unskip':
      return typeof o.issue === 'number' && o.issue > 0 ? `unskip #${o.issue}` : body
    case 'startanyway':
      return typeof o.issue === 'number' && o.issue > 0 ? `startAnyway #${o.issue}` : body
    case 'drop':
      return typeof o.issue === 'number' && o.issue > 0 ? `drop #${o.issue}` : body
    case 'take':
      return Array.isArray(o.issues) && o.issues.length && o.issues.every((n) => typeof n === 'number' && n > 0)
        ? `take ${o.issues.map((n) => `#${n}`).join(' ')}`
        : body
    case 'merge':
      return typeof o.issue === 'number' && o.issue > 0 && typeof o.sha === 'string' && o.sha.trim()
        ? `merge #${o.issue} ${o.sha.trim().slice(0, 7)}`
        : body
    case 'accept':
      return typeof o.proposal === 'number' && o.proposal > 0 ? `accept P${o.proposal}` : body
    case 'reject':
      return typeof o.proposal === 'number' && o.proposal > 0 ? `reject P${o.proposal}` : body
    case 'done':
    case 'reopen':
      return typeof o.prompt === 'string' && o.prompt.trim() ? `${cmd} ${o.prompt.trim()}` : body
    case 'answer': {
      const prompt = typeof o.prompt === 'string' ? o.prompt.trim() : ''
      if (!prompt) return body
      if (typeof o.option === 'string' && o.option.trim()) return `answer ${prompt}: ${o.option.trim()}`
      const text = typeof o.text === 'string' ? o.text.trim().replace(/\s+/g, ' ') : ''
      if (!text) return body
      return `answer ${prompt}: "${text.length > 40 ? text.slice(0, 39) + '…' : text}"`
    }
    case 'parallel':
      return typeof o.parallel === 'number' && o.parallel > 0 ? `parallel ${o.parallel}` : body
    case 'draft':
      return Array.isArray(o.followUps) && o.followUps.length && o.followUps.every((n) => typeof n === 'number')
        ? `draft follow-ups ${o.followUps.join(', ')}`
        : body
    case 'revisit': {
      const decision = typeof o.decision === 'string' ? o.decision.trim().toUpperCase() : ''
      if (!decision) return body
      const text = typeof o.text === 'string' ? o.text.trim().replace(/\s+/g, ' ') : ''
      if (!text) return `revisit ${decision}`
      return `revisit ${decision}: "${text.length > 40 ? text.slice(0, 39) + '…' : text}"`
    }
    default:
      return body
  }
}

// agentTurnPending: a message/interrupt that still waits for an agent reply.
export function agentTurnPending(
  kind: ChatKind | undefined,
  state: ChatState | undefined,
  hasReply: boolean,
): boolean {
  if (kind === 'command') return false
  if (state !== 'queued' && state !== 'delivered') return false
  return !hasReply
}

// chatTurns groups a chat page (any order): user messages and orphan
// agent/system rows are turns, a reply nests under its parent, and the
// newest user message is the one the waiting chip is about.
export function chatTurns(messages: ChatMessage[]): {
  chronological: ChatMessage[]
  turns: ChatMessage[]
  repliesByParent: Map<number, ChatMessage>
  newestUser: ChatMessage | null
} {
  const chronological = [...messages].sort((a, b) => a.id - b.id)
  const repliesByParent = new Map<number, ChatMessage>()
  for (const m of chronological) if (m.replyTo) repliesByParent.set(m.replyTo, m)
  const ids = new Set(chronological.map((m) => m.id))
  const turns = chronological.filter((m) => m.role === 'user' || !m.replyTo || !ids.has(m.replyTo))
  let newestUser: ChatMessage | null = null
  for (const m of chronological) if (m.role === 'user') newestUser = m
  return { chronological, turns, repliesByParent, newestUser }
}

// chatStateLabel is a user message's state badge.
export function chatStateLabel(state: ChatState | undefined): {
  text: string
  tone: 'muted' | 'progress' | 'success' | 'danger' | 'warning'
} {
  switch (state) {
    case 'queued':
      return { text: 'waiting', tone: 'muted' }
    case 'delivered':
      return { text: 'sent to the agent', tone: 'progress' }
    case 'answered':
      return { text: 'answered', tone: 'success' }
    case 'failed':
      return { text: 'failed', tone: 'danger' }
    case 'deferred':
      return { text: 'deferred', tone: 'warning' }
    default:
      return { text: state || '', tone: 'muted' }
  }
}

export function chatAuthorLabel(m: ChatMessage): string {
  if (m.role === 'agent') return 'agent'
  if (m.role === 'system') return 'system'
  return m.authorName || m.author || 'you'
}

// planChatWaiting is chatWaiting for a plan: a delivered message (or a
// Working plan) is a live turn, a queued one waits for the plan's pod.
export function planChatWaiting(pending: boolean, delivered: boolean, phase?: AgentPlanPhase): ChatWaiting | null {
  if (!pending || phase === 'Failed' || phase === 'Created') return null
  const live = delivered || phase === 'Working'
  return chatWaiting({ pending, delivered, phase: 'Running', podName: live ? 'plan' : '' })
}

// planChatBlocked is why a plan takes no messages, or '' when it does.
export function planChatBlocked(phase?: AgentPlanPhase, spendUSD?: string, budgetUSD?: string): string {
  if (phase === 'Created') return 'The milestone is created; this plan takes no more messages.'
  const cap = Number(budgetUSD)
  if (cap > 0 && Number(spendUSD) >= cap) return `The plan used its budget ($${budgetUSD}); raise it to continue.`
  return ''
}

// The chat composer's draft (TaskChat): the typed body, the retry key and
// the kind stay in sessionStorage until a 2xx, so a retry or a reload sends
// the same clientKey (docs/contributing/web-ui.md, "Composer").
export interface ChatDraft {
  body: string
  clientKey: string
  kind: ChatKind
  // files names the message's attached files (a plan chat's).
  files?: string
}

// chatDraftKey: a composer with a prefix (a problem card's) keeps its own
// draft, apart from the task's own composer.
export function chatDraftKey(namespace: string, name: string, task: string, prefix?: string): string {
  return `desk-chat:${namespace}/${name}/${task}${prefix ? `#${prefix}` : ''}`
}

// problemChatRef is a problem card's chat prefix (R9): "problem: #558", or
// "problem: milestone" for the milestone's own problem (iid 0).
export function problemChatRef(iid: number): string {
  return iid ? `problem: #${iid}` : 'problem: milestone'
}

// chatWithPrefix is what a composer with a prefix sends: "<prefix>\n\n<body>".
export function chatWithPrefix(body: string, prefix?: string): string {
  return prefix ? `${prefix}\n\n${body}` : body
}

export function planChatDraftKey(namespace: string, name: string, plan: string): string {
  return `desk-plan-chat:${namespace}/${name}/${plan}`
}

// parseChatDraft reads a stored draft; anything else is no draft.
export function parseChatDraft(raw: string | null): ChatDraft | null {
  if (!raw) return null
  try {
    const d = JSON.parse(raw) as Partial<ChatDraft> | null
    if (
      typeof d?.body === 'string' &&
      typeof d.clientKey === 'string' &&
      d.clientKey &&
      (d.kind === 'message' || d.kind === 'interrupt' || d.kind === 'command')
    ) {
      return { body: d.body, clientKey: d.clientKey, kind: d.kind, ...(typeof d.files === 'string' ? { files: d.files } : {}) }
    }
  } catch {
    /* not JSON */
  }
  return null
}

export function readChatDraft(key: string): ChatDraft | null {
  try {
    return parseChatDraft(sessionStorage.getItem(key))
  } catch {
    return null // private mode
  }
}

// writeChatDraft takes the key: a post that outlives a task switch clears
// its own task's draft, not the one now shown.
export function writeChatDraft(key: string, d: ChatDraft | null): void {
  try {
    if (!d) sessionStorage.removeItem(key)
    else sessionStorage.setItem(key, JSON.stringify(d))
  } catch {
    /* private mode / quota */
  }
}

// repeatsDraft: this send is the failed one again, with the same text and files,
// so it takes its clientKey. The server drops a second message with a key it
// knows, and an edited text would be lost that way.
export function repeatsDraft(d: ChatDraft | null, kind: ChatKind, text: string, files = ''): d is ChatDraft {
  return !!d && d.kind === kind && chatPostBody(kind, d.body) === text && (d.files ?? '') === files
}

// forgetDeleted drops a failed message once its text was deleted, so it does not
// come back; true when it did. A command never was in the text box.
export function forgetDeleted(key: string, text: string): boolean {
  const d = readChatDraft(key)
  if (text.trim() || !d?.body.trim() || d.kind === 'command') return false
  writeChatDraft(key, null)
  return true
}

// chatPostBody is what a send posts: the trimmed text, "Stop." for an
// empty interrupt, and empty (nothing to send) for an empty message.
export function chatPostBody(kind: ChatKind, text: string): string {
  return text.trim() || (kind === 'interrupt' ? 'Stop.' : '')
}

// skipOptions are the autopilot's issues Skip… offers: those not merged.
export function skipOptions(items: AutopilotItem[] | undefined): AutopilotItem[] {
  return (items ?? []).filter((i) => i.state !== 'Merged')
}

import { chatMessages, firstSentence, type DeskChatMessage } from './chatView.ts'
import type { ChatMessage } from './types'

// The conversation with the queue's pilot on the Loose issues tab
// (LoosePilotChat.vue, D3 of "see your conversation with the queue's
// pilot"): a command (Accept, Reject, an answer to a question) is one short
// line, not its JSON, with the operator's reply folded into it.

// OptionLabel names option of prompt ("Q4", "B"), undefined when unknown.
export type OptionLabel = (prompt: string, option: string) => string | undefined

// commandFailure is why a command failed, '' when it did not: the command
// row marked failed (its reason), or the operator's reply an error
// ("error: …").
function commandFailure(cmd: Pick<ChatMessage, 'state' | 'reason'>, reply?: Pick<ChatMessage, 'body'>): string {
  if (cmd.state === 'failed') return cmd.reason?.trim() || 'The command failed.'
  const body = reply?.body?.trim() ?? ''
  const m = /^error:\s*/i.exec(body)
  return m ? body.slice(m[0].length) || 'The command failed.' : ''
}

// commandText is what a command body says the owner did.
function commandText(body: string | undefined, label?: OptionLabel): string {
  let c: unknown
  try {
    c = JSON.parse(body ?? '')
  } catch {
    return 'You sent a command'
  }
  if (!c || typeof c !== 'object' || typeof (c as { cmd?: unknown }).cmd !== 'string') return 'You sent a command'
  const { cmd, proposal, prompt, option } = c as { cmd: string; proposal?: number; prompt?: string; option?: string }
  switch (cmd) {
    case 'accept':
      return `You accepted P${proposal ?? '?'}`
    case 'reject':
      return `You rejected P${proposal ?? '?'}`
    case 'answer': {
      const q = prompt || 'a question'
      if (!option) return `You answered ${q}`
      return `You answered ${q}: ${(prompt && label?.(prompt, option)) || option}`
    }
    default:
      return `You sent \`${cmd}\``
  }
}

// commandLine is a command message as one line: "You accepted P3",
// "You answered Q4: B", "You sent `pause`", "You sent a command" for a body
// that is no command; with "· failed: <first sentence>" when it failed.
export function commandLine(cmd: Pick<ChatMessage, 'body' | 'state' | 'reason'>, reply?: Pick<ChatMessage, 'body'>, label?: OptionLabel): string {
  const text = commandText(cmd.body, label)
  const failed = commandFailure(cmd, reply)
  return failed ? `${text} · failed: ${firstSentence(failed)}` : text
}

// pilotChatMessages turns the pilot task's chat, oldest first, into
// DeskChat messages: commands as compact lines with their replies folded
// in, a message the viewer may not read as "message hidden" (as the
// Cockpit shows it), everything else as chatMessages does.
export function pilotChatMessages(chronological: ChatMessage[], label?: OptionLabel): DeskChatMessage[] {
  const commands = new Set(chronological.filter((m) => m.kind === 'command').map((m) => m.id))
  const replies = new Map<number, ChatMessage>()
  for (const m of chronological) if (m.replyTo && commands.has(m.replyTo)) replies.set(m.replyTo, m)
  const kept = chronological.filter((m) => !(m.replyTo && commands.has(m.replyTo)))
  return chatMessages(kept).map((d) => {
    const m = d.metadata.chat
    if (!m) return d
    if (m.kind === 'command') {
      return { ...d, role: 'system', parts: [{ type: 'text', text: commandLine(m, replies.get(m.id), label) }] }
    }
    if (m.redacted && !m.body) return { ...d, parts: [{ type: 'text', text: 'message hidden' }] }
    return d
  })
}

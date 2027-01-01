// The failed turn of a plan chat (D8 of docs/specs/desk-answers-take-effect.spec.md):
// why the newest message got no answer, and what sending it again takes.
// Pure, tested in node.
import { cost, plural } from './format.ts'
import type { AgentPlanPhase, PlanDecision } from './generated/api'
import type { DecisionAnswer } from './generated/store'
import type { Picks } from './planWizard.ts'
import type { ChatMessage } from './types'

// raiseStep is what the button adds to a used budget, in USD.
const raiseStep = 5

export interface FailedTurn {
  message: ChatMessage
  reason: string
  // lost says what did not happen: "Your 5 answers were not applied."
  lost: string
  // raiseTo is the budget the button sets before it sends; '' without a need.
  raiseTo: string
  // label is the button's, '' when nothing can be sent again.
  label: string
}

const errorPrefix = 'error: '

// reasonOf is a failed turn's reason: the first line of the operator's
// "error: …" reply. An error that ends in its colon names none.
function reasonOf(body: string): string {
  const why = (body.slice(errorPrefix.length).split('\n')[0] ?? '').trim()
  if (!why || why.endsWith(':')) return 'The agent stopped without a reason.'
  const text = why[0]!.toUpperCase() + why.slice(1)
  return /[.!?]$/.test(text) ? text : `${text}.`
}

// failedTurn is the notice for the newest message of a plan chat (any order),
// null unless its turn failed: the operator answered it with an error, or did
// not hand it over.
export function failedTurn(
  messages: ChatMessage[],
  plan: { phase?: AgentPlanPhase; spendUSD?: string; budgetUSD?: string; limitUSD?: string },
): FailedTurn | null {
  if (plan.phase === 'Created' || plan.phase === 'Failed') return null
  const message = messages.filter((m) => m.role === 'user').sort((a, b) => b.id - a.id)[0]
  if (!message || message.kind !== 'message') return null
  const reply = messages.find((m) => m.replyTo === message.id && m.role === 'system' && m.body?.startsWith(errorPrefix))
  if (!reply && message.state !== 'failed') return null
  const reason = reply ? reasonOf(reply.body ?? '') : reasonOf(errorPrefix + (message.reason ?? ''))
  const n = message.decisions?.length ?? 0
  const out: FailedTurn = {
    message, reason, raiseTo: '', label: '',
    lost: n ? `Your ${n} ${plural(n, 'answer was', 'answers were')} not applied.` : 'Your message was not answered.',
  }
  if (message.redacted) return out // its text is gone
  const [spend, budget, limit] = [Number(plan.spendUSD) || 0, Number(plan.budgetUSD) || 0, Number(plan.limitUSD) || 0]
  if (budget <= 0 || spend < budget) return { ...out, label: 'Send again' }
  let to = budget
  while (to <= spend) to += raiseStep
  to = Math.min(to, limit)
  if (to <= spend) return { ...out, reason: `${reason} The plan used its highest budget (${cost(String(limit))}).` }
  return { ...out, raiseTo: String(to), label: `Raise to ${usd(to)} and send again` }
}

// usd is a budget for a button: $10, $7.50.
function usd(v: number): string {
  return Number.isInteger(v) ? `$${v}` : cost(String(v))
}

// picksFrom turns the answers of a message back into the decision window's
// picks: a decision of another version keeps none (mergePicks).
export function picksFrom(answers: DecisionAnswer[], decisions: PlanDecision[]): Picks {
  const out: Picks = {}
  for (const a of answers) {
    const d = decisions.find((x) => x.id === a.id && x.version === a.version)
    if (d) out[a.id] = { version: a.version, pick: a.other ?? a.option ?? d.recommended }
  }
  return out
}

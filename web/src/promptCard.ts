import type { ChatCommand } from './chatState'
import type { Facts } from './generated/problem'
import { localMinute } from './localTime.ts'
import type { PromptOptionView, PromptView } from './types'

// maxAnswerText bounds an answer's free text in bytes (api/v1alpha1
// MaxPromptText; the operator refuses longer ones).
export const maxAnswerText = 4000

// PromptOptionLine is one option of the card: the option with the tags
// shown beside its label and whether it is the answer given.
export interface PromptOptionLine extends PromptOptionView {
  tags: string[]
  chosen: boolean
}

// promptOptions lists a prompt's options in card order: the recommended one
// first, the others in their order (the pilot's "from your answer" ones
// follow the producer's).
export function promptOptions(view: PromptView): PromptOptionLine[] {
  const options = view.options || []
  const ordered = [...options.filter((o) => o.recommended), ...options.filter((o) => !o.recommended)]
  const chosen = view.answer?.optionID || ''
  return ordered.map((o) => {
    const tags: string[] = []
    if (o.recommended) tags.push('recommended')
    if (o.fromAnswer) tags.push('from your answer')
    return { ...o, actions: o.actions || [], tags, chosen: !!chosen && o.id === chosen }
  })
}

// readFirst is the compact card's link to the full card for an option that is
// not for one click there: its owner has the work, or approves a text. Empty
// for the others.
export function readFirst(option: Pick<PromptOptionView, 'steps' | 'changes'>): string {
  if (option.steps) return 'By hand: see the steps'
  return option.changes ? 'Changes a text: see the diff' : ''
}

// diffBlock is an option's diff as a markdown code block. The fence is longer
// than any in the diff, so none of it ends the block.
export function diffBlock(diff: string): string {
  const fence = '`'.repeat(Math.max(3, ...(diff.match(/`+/g) || []).map((run) => run.length + 1)))
  return `${fence}diff\n${diff.replace(/\n$/, '')}\n${fence}`
}

// shortDiff says whether a diff is shown at once, or folded as too long.
export function shortDiff(diff: string): boolean {
  return diff.split('\n').length <= 25
}

// retryWarning is the Desk's fixed warning on an option that retries while
// the problem's facts show uncommitted lines (Decision 7: Prepare resets
// the workspace), whatever the pilot wrote; empty otherwise.
export function retryWarning(option: Pick<PromptOptionView, 'tools'>, facts?: Pick<Facts, 'saved'>): string {
  const lines = facts?.saved?.uncommittedLines || 0
  if (lines <= 0 || !option.tools?.includes('retry')) return ''
  const what = lines === 1 ? 'line that is not on the branch is' : 'lines that are not on the branch are'
  return `⚠ Retry resets the workspace: ${lines} uncommitted ${what} lost.`
}

// The tools after which the merge gate decides by itself.
const checked = new Set(['retry', 'instruct', 'reReview', 'rebase', 'mergeBase', 'retryJobs', 'restartRun'])

// thenText says what happens after an answer without another click: a new run
// or pipeline is checked, and nobody is asked again unless that fails. ''
// when no option starts one.
export function thenText(view: PromptView): string {
  if (!(view.options ?? []).some((o) => o.tools?.some((t) => checked.has(t)))) return ''
  const it = view.issueIID ? `#${view.issueIID}` : 'the issue'
  return `Then, without you: the reviewers and CI check the result, and ${it} goes on if both pass. You are asked again only if the operator cannot solve it.`
}

// closedOptions splits a closed prompt's options for its card: the chosen
// one stays in sight, the others fold under "Other options (n)". An answer
// in words folds all options under "Other options"; a prompt that closed
// without an answer folds all under "Options".
export function closedOptions(view: PromptView): { shown: PromptOptionLine[]; folded: PromptOptionLine[]; fold: string } {
  const lines = promptOptions(view)
  const shown = lines.filter((o) => o.chosen)
  const folded = lines.filter((o) => !o.chosen)
  return { shown, folded, fold: view.state === 'answered' ? 'Other options' : 'Options' }
}

// askedQuestion is the question of a prompt.posted stream row: the prompt's
// own while status has it, else the event summary's ("Q12 posted: …",
// "Q12 opened again: …").
export function askedQuestion(summary: string, id: string, prompt?: PromptView): string {
  if (prompt) return prompt.question
  const prefix = [`${id} posted: `, `${id} opened again: `].find((p) => id && summary.startsWith(p)) ?? ''
  return summary.slice(prefix.length)
}

// recommendedOption is the option the compact card offers as its button.
export function recommendedOption(view: PromptView): PromptOptionView | undefined {
  return (view.options || []).find((o) => o.recommended)
}

// takenByOperator is the line for an answer the operator took because no
// owner answered, the same words as the GitLab comment. after is a Go
// duration ("2h0m0s"); missing or zero: "in time".
export function takenByOperator(after?: string): string {
  const taken = 'taken by the operator, no owner answered '
  const parts = durationParts(after)
  return parts ? `${taken}within ${parts}` : `${taken}in time`
}

// durationParts writes a Go duration as "2 h", "2 h 30 min", "45 s"; empty
// when after is missing, unreadable or zero.
function durationParts(after: string | undefined): string {
  if (!after) return ''
  const m = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+(?:\.\d+)?)s)?$/.exec(after)
  if (!m || (!m[1] && !m[2] && !m[3])) return ''
  let sec = Math.round(Number(m[1] || 0) * 3600 + Number(m[2] || 0) * 60 + Number(m[3] || 0))
  if (sec <= 0) return ''
  const out: string[] = []
  const h = Math.floor(sec / 3600)
  if (h) {
    out.push(`${h} h`)
    sec %= 3600
  }
  const min = Math.floor(sec / 60)
  if (min) {
    out.push(`${min} min`)
    sec %= 60
  }
  if (sec) out.push(`${sec} s`)
  return out.join(' ')
}

// answerAtClock is the local clock time of an open prompt's answerAt, for
// the compact card; empty when the prompt waits for an owner.
export function answerAtClock(view: PromptView, now: number): string {
  if (!promptOpen(view) || !view.answerAt) return ''
  return localMinute(view.answerAt, now)
}

// answerAtText is the line under an open prompt's options while the
// operator will take the recommended option; empty otherwise. The label is
// untrusted and stays plain text.
export function answerAtText(view: PromptView, now: number): string {
  const when = answerAtClock(view, now)
  const rec = recommendedOption(view)
  if (!when || !rec) return ''
  return `If nobody answers, ${rec.label} is taken at ${when}.`
}

// promptAnsweredSummary is a prompt.answered row: the event summary, or
// when the operator took the answer, that line with the option. after
// comes from the event, else from the prompt still in status.
export function promptAnsweredSummary(
  e: { kind?: string; summary?: string; data?: { promptID?: string; optionLabel?: string; via?: string; after?: string } },
  prompt?: PromptView,
): string {
  const via = e.data?.via || prompt?.answer?.via
  if (e.kind !== 'prompt.answered' || via !== 'timeout') return e.summary ?? ''
  const after = e.data?.after || prompt?.answer?.after
  const id = e.data?.promptID || prompt?.id || ''
  const label = e.data?.optionLabel || ''
  const taken = takenByOperator(after)
  if (id && label) return `${id} ${taken}: ${label}`
  if (id) return `${id} ${taken}`
  return taken
}

// promptOfAnswer is the prompt a prompt.answered event names, if status
// still has it.
export function promptOfAnswer(e: { data?: { promptID?: string } }, prompts: PromptView[] | undefined): PromptView | undefined {
  const id = e.data?.promptID
  return id ? prompts?.find((p) => p.id === id) : undefined
}

// PromptStatus says where a prompt is: tone for the badge, text for the
// line under the question, at for the time beside it, and for a replaced
// prompt the ID of the one that replaced it (link it with promptAnchor).
export interface PromptStatus {
  tone: 'warning' | 'success' | 'neutral' | 'progress'
  text: string
  at?: string
  replacedBy?: string
}

// closeCauses are the words for why a prompt closed without an answer, the
// same as the state line of its GitLab comment.
const closeCauses: Record<string, string> = {
  mainHealthy: 'main is green again',
  issueDone: 'the issue was merged or closed',
  agentRanAgain: 'the agent ran again without the answer',
  budgetResolved: 'the budget is no longer short',
  pauseOver: 'the pause ended',
  ciGreen: 'CI is green again, so the hold lifted',
  causeFixed: 'the cause was fixed',
  stateChanged: 'the milestone moved on',
}

// shortStatus is the badge word for a prompt's state: its close reason's
// gist when the operator recorded one, else the state.
export function shortStatus(view: PromptView): string {
  if (promptOpen(view)) return 'open'
  if (view.toDo) return 'to do'
  switch (view.closedReason) {
    case 'answered':
    case 'expired':
    case 'replaced':
      return view.closedReason
    case undefined:
    case '':
      return view.state
  }
  if (!closeCauses[view.closedReason]) return view.state
  return view.closedBy === 'pilot' || view.closedBy === 'owner' ? 'handled' : 'resolved'
}

function viaText(via: string | undefined): string {
  switch (via) {
    case 'desk':
      return ' in the Desk'
    case 'gitlab':
      return ' on GitLab'
    default:
      return ''
  }
}

function clip(text: string, max: number): string {
  const t = text.trim().replace(/\s+/g, ' ')
  return t.length > max ? t.slice(0, max - 1) + '…' : t
}

function answeredStatus(view: PromptView): PromptStatus {
  const a = view.answer
  if (!a) return { tone: 'success', text: 'Answered', at: view.closedAt }
  if (a.via === 'timeout') return { tone: 'success', text: takenByOperator(a.after), at: a.at || view.closedAt }
  const by = a.by ? ` by ${a.by}` : ''
  const option = a.optionID ? (view.options || []).find((o) => o.id === a.optionID) : undefined
  let what = ''
  if (option) what = `: ${option.label}`
  else if (a.optionID) what = `: option ${a.optionID}`
  else if (a.text) what = `: "${clip(a.text, 120)}"`
  if (view.toDo) return { tone: 'warning', text: `To do by hand, chosen${by}${viaText(a.via)}`, at: a.at || view.closedAt }
  const done = a.stepsDoneBy ? `, done by hand by ${a.stepsDoneBy}` : ''
  return { tone: 'success', text: `Answered${by}${viaText(a.via)}${what}${done}`, at: a.stepsDone || a.at || view.closedAt }
}

// closedStatus is the status from the close reason the operator recorded;
// undefined for prompts closed before it did (or an unknown reason).
function closedStatus(view: PromptView): PromptStatus | undefined {
  const at = view.closedAt
  switch (view.closedReason) {
    case undefined:
    case '':
      return undefined
    case 'answered':
      return answeredStatus(view)
    case 'expired':
      return { tone: 'neutral', text: 'Expired: nobody answered in time', at }
    case 'replaced': {
      const by = view.replacedBy
      return { tone: 'neutral', text: by ? `Replaced by ${by}` : 'Replaced by a newer question', at, replacedBy: by }
    }
  }
  const cause = closeCauses[view.closedReason]
  if (!cause) return undefined
  switch (view.closedBy) {
    case 'pilot':
      return { tone: 'progress', text: `Handled by the pilot: ${cause}`, at }
    case 'owner':
      return { tone: 'success', text: `Handled by an owner: ${cause}`, at }
    default:
      return { tone: 'neutral', text: `Resolved on its own: ${cause}`, at }
  }
}

// promptStatus says whether a prompt waits for an answer, who answered it
// with which option (or words), when and where, or who closed it and why
// (the recorded close reason; prompts closed before the operator recorded
// one keep the texts by state).
export function promptStatus(view: PromptView): PromptStatus {
  if (!promptOpen(view)) {
    const closed = closedStatus(view)
    if (closed) return closed
  }
  switch (view.state) {
    case 'answered':
      return answeredStatus(view)
    case 'superseded':
      return { tone: 'neutral', text: 'Superseded: its cause resolved or a newer question replaced it', at: view.closedAt }
    case 'expired':
      return { tone: 'neutral', text: 'Expired: nobody answered in time', at: view.closedAt }
    default:
      return { tone: 'warning', text: 'Waiting for an answer', at: view.postedAt }
  }
}

export function promptOpen(view: PromptView): boolean {
  return !view.state || view.state === 'open'
}

// promptWaits: an owner has something to do for it: answer it, or the fix by
// hand they chose.
export function promptWaits(view: PromptView): boolean {
  return promptOpen(view) || !!view.toDo
}

// promptKey is the key of a prompt's card: one that is asked again is a new
// card, without what was sent from the one before.
export function promptKey(view: PromptView): string {
  return `${view.id}@${view.postedAt ?? ''}`
}

// readOnlyText explains why an open prompt has no buttons for this user;
// '' when the user can answer or the prompt is closed; the same for a to-do.
export function readOnlyText(view: PromptView): string {
  return promptWaits(view) && !view.canAnswer ? "Only the milestone's owners can answer." : ''
}

// canAnswerText says whether the card has a text box: an open prompt that
// takes free text, for a user who may answer it.
export function canAnswerText(view: PromptView): boolean {
  return promptOpen(view) && !!view.canAnswer && !!view.allowFreeText
}

// textBox is the text box's placeholder and the hint under it: an agent's
// question takes the words as its answer, an action prompt turns them into
// an option to confirm.
export function textBox(view: PromptView): { placeholder: string; hint: string } {
  if (view.kind === 'needsInput') {
    return { placeholder: 'Your answer…', hint: 'Your words go to the agent as the answer.' }
  }
  return {
    placeholder: 'Do it differently: …',
    hint: 'The pilot turns your words into an option for you to confirm; nothing runs before that.',
  }
}

// toDo: what an owner says about the fix by hand they chose, that it is done
// or that they choose another answer.
export type AnswerChoice = { option: string } | { text: string } | { toDo: 'done' | 'reopen' }

export type AnswerResult = { ok: true; cmd: ChatCommand; label: string } | { ok: false; error: string }

function byteLength(s: string): number {
  return new TextEncoder().encode(s).length
}

// answerCommand is the chat command for an answer to the prompt (sent to its
// target task), with a short label for the card, or why it cannot be sent.
export function answerCommand(view: PromptView, choice: AnswerChoice): AnswerResult {
  if ('toDo' in choice) {
    if (!view.toDo) return { ok: false, error: `${view.id} has nothing left to do by hand.` }
    if (!view.canAnswer) return { ok: false, error: "Only the milestone's owners can answer." }
    return { ok: true, cmd: { cmd: choice.toDo, prompt: view.id }, label: choice.toDo === 'done' ? 'Done, check again' : 'Choose another answer' }
  }
  if (!promptOpen(view)) return { ok: false, error: `${view.id} is closed (${view.state}).` }
  if (!view.canAnswer) return { ok: false, error: "Only the milestone's owners can answer." }
  if ('option' in choice) {
    const option = (view.options || []).find((o) => o.id === choice.option)
    if (!option) return { ok: false, error: `${view.id} has no option ${choice.option}.` }
    return { ok: true, cmd: { cmd: 'answer', prompt: view.id, option: option.id }, label: option.label }
  }
  if (!view.allowFreeText) return { ok: false, error: `${view.id} takes no free text; pick an option.` }
  const text = choice.text.trim()
  if (!text) return { ok: false, error: 'Write an answer first.' }
  if (byteLength(text) > maxAnswerText) {
    return { ok: false, error: `The answer is longer than ${maxAnswerText} bytes.` }
  }
  return { ok: true, cmd: { cmd: 'answer', prompt: view.id, text }, label: 'Your answer' }
}

// promptAnchor is the element id the Desk links in GitLab comments point to
// (internal/desklink.Prompt).
export function promptAnchor(id: string): string {
  return `prompt-${id}`
}

// splitPrompts orders a view's prompts for a list: the open ones and the to-dos first,
// then the closed ones, each newest first as the view sends them.
export function splitPrompts(prompts: PromptView[] | undefined): { open: PromptView[]; closed: PromptView[] } {
  const list = prompts || []
  return { open: list.filter(promptWaits), closed: list.filter((p) => !promptWaits(p)) }
}

// taskPrompts: the prompts shown above a task's chat: the open ones, then
// the newest closed one, so a card that was just answered stays and shows
// its answer instead of vanishing. Only needsInput prompts (the agent's
// questions); the view sends them newest first.
export function taskPrompts(prompts: PromptView[] | undefined): PromptView[] {
  const { open, closed } = splitPrompts((prompts || []).filter((p) => p.kind === 'needsInput'))
  return closed.length ? [...open, closed[0]!] : open
}

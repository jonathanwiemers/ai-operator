import { computed, onMounted, watch } from 'vue'
import { useSendState } from './answerHost'
import { chatPostError } from './api'
import type { ChatCommand } from './chatState'
import { getTaskChat, postTaskChat } from './client'
import { live } from './live'
import { revisitPromptID } from './milestoneQueue'
import { commandAnswer } from './pauseCard'

// Sent is the last command sent: its chat message, the task, the key the
// button shows "…" for (a decision ID, "#42", a limit) and the command.
export type Sent = { id: number; task: string; key: string; kind: ChatCommand['cmd'] | 'renovate' }

// useCommandSend sends chat commands ({cmd:…} rows, kind command) to a
// task and follows the operator's answer, as the queue's Revisit, Resume
// and parallel stepper and the decision card's Revisit do. One command at a
// time; the state follows the last one sent. The answer is read from the
// task's chat after the post and on every live update until it is there.
// promptID is the prompt ("Q7") a revisit's answer names. With keep, an
// AnswerHost keeps what was sent under that key.
export function useCommandSend(project: () => { namespace: string; name: string }, keep = '') {
  const { sending, error, sent, answer, label } = useSendState<Sent, string>(keep, '')
  const promptID = computed(() =>
    sent.value?.kind === 'revisit' && answer.value.state === 'answered' ? revisitPromptID(answer.value.text) : '',
  )

  async function send(task: string | undefined, cmd: ChatCommand, key: string): Promise<boolean> {
    if (!task) return false
    const { namespace, name } = project()
    return run(task, key, cmd.cmd, () => postTaskChat(namespace, name, task, { body: JSON.stringify(cmd), clientKey: crypto.randomUUID(), kind: 'command' }))
  }

  // run is send for a command with an endpoint of its own (posts); without a
  // task nobody looks for its answer.
  async function run(task: string, key: string, kind: Sent['kind'], posts: () => Promise<{ id: number }>): Promise<boolean> {
    if (sending.value) return false
    sending.value = key
    error.value = ''
    try {
      const r = await posts()
      sent.value = { id: r.id, task, key, kind }
      answer.value = { state: 'pending' }
      void loadAnswer()
      return true
    } catch (e) {
      error.value = chatPostError(e)
      return false
    } finally {
      sending.value = ''
    }
  }

  async function loadAnswer() {
    const s = sent.value
    if (!s?.task || answer.value.state !== 'pending') return
    try {
      const { namespace, name } = project()
      const page = await getTaskChat(namespace, name, s.task, { limit: 50 })
      if (sent.value !== s) return
      answer.value = commandAnswer(page.messages, s.id)
    } catch {
      /* best-effort; the next live update tries again */
    }
  }
  watch(
    () => live.version,
    () => void loadAnswer(),
  )
  onMounted(loadAnswer)

  return { sending, error, sent, answer, label, promptID, send, run }
}

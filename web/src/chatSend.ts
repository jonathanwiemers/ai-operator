import { onMounted, ref, watch } from 'vue'
import { chatPostError } from './api'
import { chatDraftKey, chatPostBody, chatWithPrefix, forgetDeleted, readChatDraft, repeatsDraft, writeChatDraft, type ChatCommand, type ChatDraft } from './chatState'
import { postTaskChat } from './client'
import { keepThroughSignIn } from './signInDraft'
import type { ChatKind } from './types'

// ChatSendTarget is the task a chat composer posts to; prefix goes before
// every message sent (a problem's thread).
export interface ChatSendTarget {
  namespace: string
  name: string
  task: string
  prefix?: string
}

// useChatSend is a Desk chat composer's sending (TaskChat, CockpitComposer):
// the draft and its clientKey stay in sessionStorage until a 2xx, so a
// retry of the same text, also after a reload, reuses the key; another text is
// another message. The text survives a sign-in. A change
// of task drops the draft and takes the new task's kept one. onSent runs
// after each 2xx, with the message's id.
export function useChatSend(target: () => ChatSendTarget, onSent: (id: number) => void) {
  const body = ref('')
  const sending = ref(false)
  const sendError = ref('')
  // failed is the message no 2xx came for.
  let failed: ChatDraft | null = null
  const id = () => {
    const t = target()
    return [t.namespace, t.name, t.task, t.prefix] as const
  }
  keepThroughSignIn(() => {
    const t = target()
    return `chat:${t.namespace}/${t.name}/${t.task}${t.prefix ? `#${t.prefix}` : ''}`
  }, body)
  const draftKey = () => chatDraftKey(...id())

  function restoreDraft() {
    const d = (failed = readChatDraft(draftKey()))
    if (!d) return
    // Commands keep the key for retry without putting JSON in the textarea;
    // text kept through a sign-in (newer) wins over the failed send's body.
    if (d.kind !== 'command' && !body.value) body.value = d.body
  }

  watch(
    () => id().join('\n'),
    () => {
      body.value = ''
      sendError.value = ''
      restoreDraft()
    },
  )
  watch(body, (text) => {
    if (forgetDeleted(draftKey(), text)) failed = null
  })
  onMounted(restoreDraft)

  async function post(kind: ChatKind, text: string) {
    if (sending.value) return
    const trimmed = chatPostBody(kind, text)
    if (!trimmed) return
    // Storage keeps the typed body (not the Stop. default) for retries, and a
    // command's JSON so a reload can retry the same key.
    const key = draftKey()
    const t = target()
    const clientKey = repeatsDraft(failed, kind, trimmed) ? failed.clientKey : crypto.randomUUID()
    failed = { body: kind === 'command' ? trimmed : text, clientKey, kind }
    writeChatDraft(key, failed)
    sending.value = true
    sendError.value = ''
    try {
      const sent = kind === 'command' ? trimmed : chatWithPrefix(trimmed, t.prefix)
      const res = await postTaskChat(t.namespace, t.name, t.task, { body: sent, clientKey, kind })
      writeChatDraft(key, null)
      if (key !== draftKey()) return
      failed = null
      if (kind !== 'command') body.value = ''
      onSent(res.id)
    } catch (e) {
      if (key === draftKey()) sendError.value = chatPostError(e)
    } finally {
      sending.value = false
    }
  }

  // postCommand sends a command; a string is why it cannot be sent.
  function postCommand(cmd: ChatCommand | string) {
    if (typeof cmd === 'string') {
      sendError.value = cmd
      return
    }
    void post('command', JSON.stringify(cmd))
  }

  return { body, sending, sendError, post, postCommand }
}

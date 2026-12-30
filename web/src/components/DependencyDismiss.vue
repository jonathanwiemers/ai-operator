<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, inject } from 'vue'
import { answerHost } from '../answerHost'
import { chatPostError } from '../api'
import { ApiError, checkDependencies } from '../client'
import { useCommandSend } from '../useCommandSend'

// DependencyDismiss: Dismiss on an Inbox item of kind dependency (D970-P3).
// It removes the Inbox entry only; the Dependencies table keeps the row.
// The operator records it and the Inbox reloads on the task's change; a
// refusal (not an owner) shows the server's text. With an AnswerHost (the live
// map's panel) it waits for the operator's answer in the chat of task, the
// Dependencies task, before it can be sent again. at is since when the merge
// request waits: one that waits again after a Dismiss is a new item.
defineOptions({ inheritAttrs: false })
const props = defineProps<{ namespace: string; project: string; mr: number; task?: string; at?: string }>()
const host = inject(answerHost, null)
const { sending, sent, answer, run } = useCommandSend(() => ({ namespace: props.namespace, name: props.project }), `dismiss:${props.namespace}/${props.project}/${props.mr}@${props.at}`)
const waits = computed(() => !!host && !!sent.value && answer.value.state === 'pending')
const line = computed(() => (!host || !sent.value ? '' : answer.value.state === 'failed' ? answer.value.reason : answer.value.state === 'answered' ? answer.value.text : 'Waiting for the operator…'))
const toast = useToast()

const dismiss = () => run((host && props.task) || '', 'dismiss', 'renovate', post)
async function post() {
  try {
    const r = await checkDependencies(props.namespace, props.project, `${props.mr}/dismiss`)
    toast.add({ title: 'Dismiss sent', description: `!${props.mr} leaves the Inbox.`, color: 'success' })
    return r
  } catch (e) {
    const text = e instanceof ApiError && (e.status === 403 || e.status === 409) && e.message ? e.message : chatPostError(e)
    toast.add({ title: 'Dismiss was not sent', description: text, color: 'error' })
    throw e
  }
}
</script>

<template>
  <UButton
    v-bind="$attrs"
    size="xs"
    color="neutral"
    variant="outline"
    label="Dismiss"
    :loading="!!sending"
    :disabled="!!sending || waits"
    :aria-label="`Dismiss Renovate !${mr}`"
    :data-inbox-dismiss="mr"
    @click="dismiss"
  />
  <p v-if="line" class="m-0 basis-full wrap-anywhere" :class="answer.state === 'failed' ? 'text-(--tone-danger-fg)' : 'text-(--text-2)'" :role="answer.state === 'failed' ? 'alert' : 'status'">{{ line }}</p>
</template>

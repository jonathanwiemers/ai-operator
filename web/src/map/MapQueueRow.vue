<script setup lang="ts">
// A row of the loose issues queue in the live map's panel: what is wrong and
// the ways to act on it. Its commands go to the queue's own task; the operator
// takes them in turn, so a command waits here and not on the other rows. A
// problem that comes back is a new one, so when it began is in the key.
import { computed, watch } from 'vue'
import LooseProblemDetails from '../components/LooseProblemDetails.vue'
import Markdown from '../components/Markdown.vue'
import { rowLine, type QueueRow } from '../looseIssues'
import { useCommandSend } from '../useCommandSend'

const props = defineProps<{ namespace: string; name: string; row: QueueRow; queueTask?: string; take: boolean; now: number }>()
const emit = defineEmits<{ reload: [] }>()

const { sending, sent, error, answer, send } = useCommandSend(() => props, `queue:${props.namespace}/${props.name}/${props.row.key}@${props.row.openedAt}`)
const pending = computed(() => sending.value || (sent.value && !error.value && answer.value.state === 'pending' ? sent.value.key : ''))
const failure = computed(() => error.value || (answer.value.state === 'failed' ? answer.value.reason : ''))
const reply = computed(() => (pending.value ? 'Waiting for the operator…' : answer.value.state === 'answered' ? answer.value.text || 'The operator answered.' : ''))
watch(answer, (a) => {
  if (a.state === 'answered') emit('reload')
})
</script>

<template>
  <p class="m-0 font-medium wrap-anywhere"><span v-if="row.iid" class="font-mono">#{{ row.iid }}</span> {{ row.title }}</p>
  <Markdown v-if="rowLine(row, now).what" class="min-w-0 wrap-anywhere" :text="rowLine(row, now).what" />
  <LooseProblemDetails :namespace="namespace" :name="name" :problem="row" :take="take" :sending="pending" @command="(cmd, key) => pending || send(queueTask, cmd, key)" />
  <p v-if="failure && !pending" class="m-0 wrap-anywhere text-(--tone-danger-fg)" role="alert">{{ failure }}</p>
  <p v-else-if="reply" class="m-0 wrap-anywhere text-(--text-2)" role="status">{{ reply }}</p>
</template>

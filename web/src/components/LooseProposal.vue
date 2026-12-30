<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, watch } from 'vue'
import { useCommandSend } from '../useCommandSend'

// LooseProposal is the open row of a proposal of the queue's pilot: Accept and
// Reject for the queue's owners (take), and what became of the answer. Each row
// follows its own command, so two proposals keep their errors apart. An answered
// proposal leaves the list with the reload (sent); when it stays, the operator
// refused and its reply says why. The reply is untrusted: text. postedAt tells
// it from the proposal of that number of an earlier pilot task.
const props = defineProps<{ namespace: string; name: string; pilot?: string; proposal: number; postedAt?: string; take: boolean }>()
const emit = defineEmits<{ sent: [] }>()

const { sending, error, sent, answer, send } = useCommandSend(() => props, `proposal:${props.namespace}/${props.pilot}/P${props.proposal}@${props.postedAt}`)
const pending = computed(() => !!sending.value || (!!sent.value && !error.value && answer.value.state === 'pending'))
const failure = computed(() => error.value || (answer.value.state === 'failed' ? answer.value.reason : ''))
const reply = computed(() => (answer.value.state === 'answered' ? answer.value.text || 'The operator answered.' : ''))
watch(answer, (a) => {
  if (a.state === 'answered') emit('sent')
})

const decide = (cmd: 'accept' | 'reject') => void send(props.pilot, { cmd, proposal: props.proposal }, cmd)
const button = { size: 'sm', class: 'min-h-11 tablet:min-h-0' } as const
</script>

<template>
  <div class="grid min-w-0 gap-2" :data-proposal="proposal">
    <div v-if="take && pilot" class="flex flex-wrap gap-2">
      <UButton v-bind="button" color="primary" label="Accept" :aria-label="`Accept P${proposal}`" :disabled="pending" @click="decide('accept')" />
      <UButton v-bind="button" color="neutral" variant="outline" label="Reject" :aria-label="`Reject P${proposal}`" :disabled="pending" @click="decide('reject')" />
    </div>
    <p v-if="failure && !pending" class="m-0 wrap-anywhere text-(--tone-danger-fg)" role="alert" data-proposal-error>{{ failure }}</p>
    <p v-else-if="pending || reply" class="m-0 wrap-anywhere text-(--text-2)" role="status">{{ reply || 'Waiting for the operator…' }}</p>
  </div>
</template>

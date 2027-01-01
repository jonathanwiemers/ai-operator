<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, nextTick, ref, watch } from 'vue'
import { usePromptAnswer } from '../promptAnswer'
import type { PromptView } from '../types'
import { announce } from '../ui/useAnnounce'

// PromptToDo is what ends the fix by hand an owner chose (PromptCard): it is
// done, and the pilot looks at the problem again, or they choose another answer.
const props = defineProps<{ namespace: string; name: string; prompt: PromptView; inRow?: 'primary' | 'neutral' }>()

const { sending, error, sent, answer, label, busy, send } = usePromptAnswer(
  () => ({ namespace: props.namespace, name: props.name }),
  () => props.prompt,
)
const settling = computed(() => !!sending.value || (!!sent.value && answer.value.state !== 'failed'))
const settled = computed(() => !sending.value && answer.value.state === 'answered')
const failure = computed(() => error.value || (sent.value && answer.value.state === 'failed' ? `${sent.value.label}: ${answer.value.reason}` : ''))
watch(failure, (e) => {
  if (e) announce(e, { assertive: true })
})

// The buttons go with the click: focus stays in the card.
const line = ref<HTMLElement | null>(null)
function say(toDo: 'done' | 'reopen', text: string) {
  if (busy.value) return
  label.value = text
  void send({ toDo })
  void nextTick(() => line.value?.focus({ preventScroll: true }))
}
</script>

<template>
  <p v-if="settling" ref="line" role="status" tabindex="-1" class="m-0 font-[650] focus:outline-none">✓ {{ label }} · {{ settled ? 'sent' : 'sending…' }}</p>
  <div v-else class="flex flex-wrap gap-1.5" data-to-do>
    <UButton
      class="min-h-11 tablet:min-h-0"
      :color="inRow === 'neutral' ? 'neutral' : 'primary'"
      :variant="inRow === 'neutral' ? 'outline' : 'solid'"
      label="Done, check again"
      @click="say('done', 'Done, check again')"
    />
    <UButton class="min-h-11 tablet:min-h-0" color="neutral" variant="outline" label="Choose another answer" @click="say('reopen', 'Choose another answer')" />
  </div>
  <p v-if="failure" class="m-0 text-meta text-(--tone-danger-fg)">{{ failure }}</p>
</template>

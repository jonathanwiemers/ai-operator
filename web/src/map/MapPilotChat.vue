<script setup lang="ts">
// The conversation with a pilot in the live map's panel, under the text box:
// newest first, 20 entries, Show older. MapTalk sends and says here what became
// of it.
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
import type { PromptView } from '../generated/views'
import { useTaskChat } from '../taskChat'
import DeskChat from '../ui/DeskChat.vue'

const props = defineProps<{ namespace: string; name: string; task: string; label: string; busy: boolean; prompts: PromptView[] }>()
const { messages, older, loadingOlder, loadOlder, failed, waiting, begin, sent, drop } = useTaskChat(
  () => ({ namespace: props.namespace, name: props.name, task: props.task }),
  (prompt, option) => props.prompts.find((p) => p.id === prompt)?.options.find((o) => o.id === option)?.label,
)
defineExpose({ begin, sent, drop })
</script>

<template>
  <UAlert v-if="failed" :color="alertColor('danger')" variant="subtle" :description="`The conversation could not be loaded: ${failed}`" />
  <DeskChat no-prompt :label="label" replier="Pilot" :messages="messages" :older="older" :loading-older="loadingOlder" :waiting="waiting || busy" @older="loadOlder" />
</template>

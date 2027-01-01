<script setup lang="ts">
// What an agent asks the owner, in the live map's panel. Its question is on its
// task, so that loads: the one of promptID, else each open one but those the
// panel shows already (skip).
import { computed, inject, onUnmounted, watch } from 'vue'
import { answerHost } from '../answerHost'
import PromptCard from '../components/PromptCard.vue'
import { getTask } from '../client'
import { useResource } from '../live'
import { promptKey, promptOpen } from '../promptCard'

const props = defineProps<{ namespace: string; name: string; task: string; promptID?: string; skip: string[] }>()
const { data, error, notFound } = useResource(
  () => [props.namespace, props.name, props.task],
  ([namespace, name, task]) => getTask(namespace, name, task),
  ['task'],
)
const prompts = computed(() =>
  (data.value?.prompts ?? []).filter((p) => (props.promptID ? p.id === props.promptID : p.kind === 'needsInput' && promptOpen(p) && !props.skip.includes(p.id))),
)
// Until it is here, the panel does not offer its text box for an answer.
const host = inject(answerHost, null)
const card = Symbol(props.task)
watch(() => !data.value && !error.value && !notFound.value, (loads) => host?.asks(card, loads && null), { immediate: true })
onUnmounted(() => host?.asks(card, false))
</script>

<template>
  <PromptCard v-for="p in prompts" :key="promptKey(p)" :namespace="namespace" :name="name" :prompt="p" unanchored />
  <p v-if="error" class="m-0 text-(--tone-danger-fg)" role="alert">The question could not be loaded: {{ error }}</p>
  <p v-else-if="promptID && !prompts.length" class="m-0 text-(--text-2)">{{ data || notFound ? 'This question is closed.' : 'Loading…' }}</p>
</template>

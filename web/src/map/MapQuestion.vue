<script setup lang="ts">
// What an agent asks the owner, in the live map's panel. Its question is on its
// task, so that loads: the one of promptID, else each open one but those the
// panel shows already (skip).
import { computed } from 'vue'
import PromptCard from '../components/PromptCard.vue'
import { getTask } from '../client'
import { useResource } from '../live'
import { promptOpen } from '../promptCard'

const props = defineProps<{ namespace: string; name: string; task: string; promptID?: string; skip: string[] }>()
const { data, error } = useResource(
  () => [props.namespace, props.name, props.task],
  ([namespace, name, task]) => getTask(namespace, name, task),
  ['task'],
)
const prompts = computed(() =>
  (data.value?.prompts ?? []).filter((p) => (props.promptID ? p.id === props.promptID : p.kind === 'needsInput' && promptOpen(p) && !props.skip.includes(p.id))),
)
</script>

<template>
  <PromptCard v-for="p in prompts" :key="p.id" :namespace="namespace" :name="name" :prompt="p" unanchored />
  <p v-if="error" class="m-0 text-(--tone-danger-fg)" role="alert">The question could not be loaded: {{ error }}</p>
  <p v-else-if="promptID && !prompts.length" class="m-0 text-(--text-2)">{{ data ? 'This question is closed.' : 'Loading…' }}</p>
</template>

<script setup lang="ts">
import { useTemplateRef } from 'vue'
import type { ChatCommand } from '../chatState'
import type { LooseIssues } from '../generated/views'
import LooseNeeds from './LooseNeeds.vue'
import LooseWork from './LooseWork.vue'

// LooseQueue is the Queue view of the Loose issues tab: what needs you and what
// the operator is on (LooseNeeds), then the issues in work and next (LooseWork).
defineProps<{ namespace: string; name: string; view: LooseIssues; take: boolean; sending: string }>()
const emit = defineEmits<{ sent: []; command: [cmd: ChatCommand, key: string] }>()

const needs = useTemplateRef('needs')
// reveal shows the row a link leads to (useLooseLink).
defineExpose({ reveal: (id: string) => needs.value?.reveal(id) })
</script>

<template>
  <div class="grid min-w-0 gap-6" data-loose-view="queue">
    <LooseNeeds ref="needs" :namespace="namespace" :name="name" :view="view" :take="take" :sending="sending" @sent="emit('sent')" @command="(cmd, key) => emit('command', cmd, key)" />
    <LooseWork :namespace="namespace" :name="name" :items="view.items" :take="take" :sending="sending" @command="(cmd, key) => emit('command', cmd, key)" />
  </div>
</template>

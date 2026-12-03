<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, ref } from 'vue'
import { chatPostError } from '../api'
import { checkDependencies } from '../client'
import { checkNow } from '../dependencies'
import type { DependencyProject } from '../generated/views'

// Check now (Decision 7): asks the operator to list the picked project's
// Renovate merge requests. Disabled without one project the caller owns;
// the tooltip then names who may act. Shared by the page and the tab.
const props = defineProps<{ projects: DependencyProject[]; picked: string | null }>()
const emit = defineEmits<{ checked: [] }>()

const state = computed(() => checkNow(props.projects, props.picked))
const sending = ref(false)
const toast = useToast()

async function check() {
  const [namespace, name] = (props.picked ?? '').split('/') as [string, string]
  sending.value = true
  try {
    await checkDependencies(namespace, name)
    toast.add({ title: 'Check requested', description: `The operator lists the Renovate merge requests of ${name}.`, color: 'success' })
    emit('checked')
  } catch (e) {
    toast.add({ title: 'The check was not sent', description: chatPostError(e), color: 'error' })
  } finally {
    sending.value = false
  }
}
</script>

<template>
  <UTooltip :text="state.hint">
    <!-- A disabled button gets no hover or focus: the wrapper carries them. -->
    <span :tabindex="state.enabled ? undefined : 0" data-dependencies-check-wrap>
      <UButton icon="i-lucide-refresh-cw" label="Check now" :disabled="!state.enabled || sending" :loading="sending" data-dependencies-check @click="check" />
    </span>
  </UTooltip>
</template>

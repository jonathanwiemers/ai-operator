<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, ref } from 'vue'
import { session } from '../api'
import { primaryButton } from '../badgeTone'
import { runLessons } from '../client'
import { errorMessage } from '../format'
import type { LessonProject } from '../generated/views'
import { runNow } from '../lessonRuns'

// LessonRunNow asks the operator for a lessons run of the picked project. It
// is disabled with its reason in the tooltip.
const props = defineProps<{ projects: LessonProject[]; picked: string | null; owners: string[] }>()
const emit = defineEmits<{ requested: [] }>()
const state = computed(() => runNow(props.projects, props.picked, props.owners, session.me?.username ?? ''))
const sending = ref(false)
const toast = useToast()

async function run() {
  const [namespace, name] = (props.picked ?? '').split('/') as [string, string]
  sending.value = true
  try {
    await runLessons(namespace, name)
    toast.add({ title: 'Run requested', description: `The operator starts the lessons run of ${name}.`, color: 'success' })
    emit('requested')
  } catch (e) {
    toast.add({ title: 'The run was not requested', description: errorMessage(e), color: 'error' })
  } finally {
    sending.value = false
  }
}
</script>

<template>
  <UTooltip :text="state.hint">
    <!-- A disabled button gets no hover or focus: the wrapper carries them. -->
    <span :tabindex="state.enabled ? undefined : 0" data-lessons-run-wrap>
      <UButton icon="i-lucide-play" label="Run now" :class="primaryButton" :disabled="!state.enabled || sending" :loading="sending" data-lessons-run @click="run" />
    </span>
  </UTooltip>
</template>

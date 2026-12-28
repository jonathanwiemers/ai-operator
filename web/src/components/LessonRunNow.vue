<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, ref } from 'vue'
import { runLessons } from '../client'
import { errorMessage } from '../format'
import type { LessonProject } from '../generated/views'
import { runNow } from '../lessonRuns'

// LessonRunNow asks the operator for a lessons run of one project. It is
// disabled with its reason in the tooltip. The accessible name includes the
// project.
const props = defineProps<{ project: LessonProject }>()
const emit = defineEmits<{ requested: [] }>()
const state = computed(() => runNow(props.project))
const sending = ref(false)
const toast = useToast()

async function run() {
  sending.value = true
  try {
    await runLessons(props.project.namespace, props.project.name)
    toast.add({ title: 'Run requested', description: `The operator starts the lessons run of ${props.project.name}.`, color: 'success' })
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
      <UButton
        color="neutral"
        variant="link"
        class="min-h-11 px-0 text-(--link) tablet:min-h-0"
        label="Run now"
        :aria-label="`Run now of ${project.name}`"
        :disabled="!state.enabled || sending"
        :loading="sending"
        data-lessons-run
        @click="run"
      />
    </span>
  </UTooltip>
</template>

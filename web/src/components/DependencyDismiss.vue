<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { ref } from 'vue'
import { chatPostError } from '../api'
import { ApiError, checkDependencies } from '../client'

// DependencyDismiss: Dismiss on an Inbox item of kind dependency (D970-P3).
// It removes the Inbox entry only; the Dependencies table keeps the row.
// The operator records it and the Inbox reloads on the task's change; a
// refusal (not an owner) shows the server's text.
const props = defineProps<{ namespace: string; project: string; mr: number }>()
const sending = ref(false)
const toast = useToast()

async function dismiss() {
  sending.value = true
  try {
    await checkDependencies(props.namespace, props.project, `${props.mr}/dismiss`)
    toast.add({ title: 'Dismiss sent', description: `!${props.mr} leaves the Inbox.`, color: 'success' })
  } catch (e) {
    const text = e instanceof ApiError && (e.status === 403 || e.status === 409) && e.message ? e.message : chatPostError(e)
    toast.add({ title: 'Dismiss was not sent', description: text, color: 'error' })
  } finally {
    sending.value = false
  }
}
</script>

<template>
  <UButton
    size="xs"
    color="neutral"
    variant="outline"
    label="Dismiss"
    :loading="sending"
    :disabled="sending"
    :aria-label="`Dismiss Renovate !${mr}`"
    :data-inbox-dismiss="mr"
    @click="dismiss"
  />
</template>

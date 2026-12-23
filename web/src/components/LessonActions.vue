<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UFormField from '@nuxt/ui/components/FormField.vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, defineAsyncComponent, ref } from 'vue'
import { primaryButton } from '../badgeTone'
import { ApiError, acceptLesson, dismissLesson, getLooseIssues } from '../client'
import { errorMessage, safeURL } from '../format'
import type { LessonRow } from '../generated/views'
import { acceptEffect, lessonAnchor, visible } from '../lessons'
import { useBackClose } from '../ui/useBackClose'

// LessonActions: Accept and Dismiss of an open proposal, for an owner. Accept
// asks first (D1170-P1): with the loose issues queue on, this click is the
// only human approval of the change. Results and refusals are toasts, as the
// buttons are gone once the list reloads. opened tells the page to keep this
// mounted from then on: a live reload may show the proposal as decided while
// the dialog is open or the answer is on its way.
const UModal = defineAsyncComponent(() => import('@nuxt/ui/components/Modal.vue'))
const props = defineProps<{ row: LessonRow }>()
const emit = defineEmits<{ opened: []; decided: [] }>()
const [accepting, dismissing, sending, checking] = [ref(false), ref(false), ref(false), ref(false)]
useBackClose(accepting)
useBackClose(dismissing)
const reason = ref('')
const toast = useToast()
const long = 15_000

// takes: whether the project's queue takes the issue, read when the dialog
// opens; null when it cannot be told.
const takes = ref<boolean | null>(null)
const effect = computed(() => acceptEffect(props.row, takes.value))
async function askAccept() {
  emit('opened')
  accepting.value = true
  takes.value = null
  if (props.row.target === 'operator') return
  checking.value = true
  takes.value = await getLooseIssues(props.row.namespace, props.row.project).then((l) => l.take, () => null)
  checking.value = false
}
function askDismiss() {
  emit('opened')
  reason.value = ''
  dismissing.value = true
}

// connect is the toast's way to the GitLab connection, which an accept needs:
// the server answers 409 with its login path. It leads back to the proposal.
function connect(e: unknown) {
  const login = e instanceof ApiError ? e.data.login : undefined
  if (typeof login !== 'string' || !/^\/(?!\/)/.test(login)) return undefined
  const back = `${location.pathname}${location.search}#${lessonAnchor(props.row.id)}`
  return [{ label: 'Connect GitLab', to: `${login}?return=${encodeURIComponent(back)}`, external: true, color: 'neutral' as const, variant: 'outline' as const }]
}

async function accept() {
  sending.value = true
  try {
    const { issue, taken, notTaken } = await acceptLesson(props.row)
    const to = safeURL(issue.webURL)
    toast.add({
      title: `Accepted: issue #${issue.iid} is open`,
      description: taken ? 'The loose issues queue takes it. It merges once it is green and its review is clean.' : notTaken,
      color: 'success',
      duration: long,
      actions: to ? [{ label: `Open #${issue.iid}`, to, target: '_blank', color: 'neutral', variant: 'outline' }] : undefined,
    })
  } catch (e) {
    toast.add({ title: 'The proposal was not accepted', description: errorMessage(e), color: 'error', duration: long, actions: connect(e) })
  } finally {
    sending.value = false
    accepting.value = false
    emit('decided')
  }
}

async function dismiss() {
  sending.value = true
  try {
    await dismissLesson(props.row, reason.value.trim())
    toast.add({ title: 'Proposal dismissed', description: 'The next runs do not propose it again.', color: 'success' })
  } catch (e) {
    toast.add({ title: 'The proposal was not dismissed', description: errorMessage(e), color: 'error', duration: long })
  } finally {
    sending.value = false
    dismissing.value = false
    emit('decided')
  }
}
const modalUi = { overlay: 'z-40', content: 'z-40 tablet:max-w-md' }
</script>

<template>
  <div v-if="row.state === 'open'" class="flex flex-wrap gap-2">
    <UButton label="Accept" :class="primaryButton" icon="i-lucide-check" :aria-label="`Accept: ${row.title}`" data-lesson-accept @click="askAccept" />
    <UButton label="Dismiss" color="neutral" variant="outline" :aria-label="`Dismiss: ${row.title}`" data-lesson-dismiss @click="askDismiss" />
  </div>
  <UModal v-model:open="accepting" title="Accept this proposal?" :dismissible="!sending" :ui="modalUi">
    <template #body>
      <div class="grid gap-2 text-sm" data-lesson-effect>
        <p class="m-0 font-semibold [overflow-wrap:anywhere]">{{ visible(row.title) }}</p>
        <p class="m-0 [overflow-wrap:anywhere]">{{ effect.issue }}</p>
        <p class="m-0">{{ checking ? 'Checking whether it merges by itself…' : effect.merge }}</p>
      </div>
    </template>
    <template #footer>
      <UButton color="neutral" variant="outline" label="Cancel" :disabled="sending" @click="accepting = false" />
      <UButton label="Accept and open the issue" :class="primaryButton" :loading="sending" :disabled="sending || checking" data-lesson-accept-confirm @click="accept" />
    </template>
  </UModal>
  <UModal v-model:open="dismissing" title="Dismiss this proposal?" :dismissible="!sending" :ui="modalUi">
    <template #body>
      <div class="grid gap-3 text-sm">
        <p class="m-0 font-semibold [overflow-wrap:anywhere]">{{ visible(row.title) }}</p>
        <UFormField label="Reason (optional)">
          <UTextarea v-model="reason" :rows="3" :maxlength="500" class="w-full" :ui="{ base: 'text-base/5 tablet:text-sm/5' }" data-lesson-dismiss-reason />
        </UFormField>
      </div>
    </template>
    <template #footer>
      <UButton color="neutral" variant="outline" label="Cancel" :disabled="sending" @click="dismissing = false" />
      <UButton label="Dismiss" :class="primaryButton" :loading="sending" :disabled="sending" data-lesson-dismiss-confirm @click="dismiss" />
    </template>
  </UModal>
</template>

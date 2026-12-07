<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UDropdownMenu, { type DropdownMenuItem } from '@nuxt/ui/components/DropdownMenu.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, defineAsyncComponent, ref } from 'vue'
import { useRouter } from 'vue-router'
import { chatPostError } from '../api'
import { ApiError, checkDependencies } from '../client'
import { rowActions } from '../dependencies'
import type { DependencyProject, DependencyRow } from '../generated/views'
import { useBackClose } from '../ui/useBackClose'

// DependenciesRowMenu: a row's ⋯ menu for an owner of its project, with Go
// ahead (disabled with the reason while the queue is off), Close MR,
// which asks first, and Plan a milestone for who may start plans, which
// opens New plan prefilled from the row and never starts one by itself.
// The operator carries the action out; the view reloads
// on done and again when the task changes. A refusal shows the server's text.
const UModal = defineAsyncComponent(() => import('@nuxt/ui/components/Modal.vue'))
const props = defineProps<{ row: DependencyRow; project: DependencyProject | undefined }>()
const emit = defineEmits<{ done: [] }>()

const actions = computed(() => rowActions(props.row, props.project))
const [confirming, sending] = [ref(false), ref(false)]
useBackClose(confirming)
const toast = useToast()
// actionError: the server's own reason for 403 and 409 (who may act, the
// queue is off), else as chatPostError.
const actionError = (e: unknown) => (e instanceof ApiError && (e.status === 403 || e.status === 409) && e.message ? e.message : chatPostError(e))

async function act(action: 'go' | 'close') {
  confirming.value = false
  sending.value = true
  const { namespace, project, mr } = props.row
  try {
    await checkDependencies(namespace, project, `${mr}/${action}`)
    const what = action === 'go' ? `!${mr} goes to the loose issues queue.` : `!${mr} is being closed.`
    toast.add({ title: action === 'go' ? 'Go ahead sent' : 'Close MR sent', description: what, color: 'success' })
    emit('done')
  } catch (e) {
    toast.add({ title: 'The action was not sent', description: actionError(e), color: 'error' })
  } finally {
    sending.value = false
  }
}

const router = useRouter()
const planMilestone = () =>
  router.push({ name: 'plan-new', query: { project: `${props.row.namespace}/${props.row.project}`, dependency: String(props.row.mr) } })

const items = computed((): DropdownMenuItem[] => {
  const a = actions.value
  if (!a) return []
  const out: DropdownMenuItem[] = []
  if (a.go) out.push({ label: 'Go ahead', icon: 'i-lucide-play', disabled: a.go.disabled || sending.value, description: a.go.hint, onSelect: () => void act('go') })
  if (a.close) out.push({ label: 'Close MR', icon: 'i-lucide-circle-x', disabled: sending.value, onSelect: () => (confirming.value = true) })
  if (a.plan) out.push({ label: 'Plan a milestone', icon: 'i-lucide-map', onSelect: () => void planMilestone() })
  return out
})
</script>

<template>
  <template v-if="items.length">
    <UDropdownMenu :items="items" :content="{ align: 'end' }" :ui="{ content: 'z-40', item: 'min-h-11 tablet:min-h-0' }">
      <UButton
        color="neutral"
        variant="outline"
        size="xs"
        icon="i-lucide-ellipsis"
        :loading="sending"
        :aria-label="`Actions for !${row.mr}`"
        :data-dependency-menu="row.mr"
      />
    </UDropdownMenu>
    <UModal v-model:open="confirming" :title="`Close Renovate's !${row.mr}?`" :ui="{ overlay: 'z-40', content: 'z-40 tablet:max-w-md' }">
      <template #body>
        <p class="m-0 text-sm">Renovate will ignore this version. The merge request is closed with a note naming you.</p>
      </template>
      <template #footer>
        <UButton color="neutral" variant="outline" label="Cancel" @click="confirming = false" />
        <UButton color="error" label="Close MR" :disabled="sending" data-dependency-close-confirm @click="act('close')" />
      </template>
    </UModal>
  </template>
</template>

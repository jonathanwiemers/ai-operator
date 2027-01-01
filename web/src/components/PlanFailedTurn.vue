<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { computed, ref } from 'vue'
import { chatPostError } from '../api'
import { alertColor } from '../badgeTone'
import { DecisionsChanged, getPlan, postPlanChat, raisePlanBudget } from '../client'
import { errorMessage } from '../format'
import type { PlanView } from '../generated/views'
import { picksFrom, type FailedTurn } from '../planFailed'
import { wizardKey, writePicks } from '../planWizard'

// PlanFailedTurn says why the newest message of a plan chat got no answer and
// sends it again, with its decision answers, on one click; a used budget is
// raised first. When the decisions changed meanwhile, the answers go back to
// the decision window's picks and `review` asks the page to open it.
const props = defineProps<{ namespace: string; name: string; plan: string; failed: FailedTurn; canPost: boolean }>()
const emit = defineEmits<{ sent: []; view: [PlanView]; review: [] }>()
const [busy, error] = [ref(false), ref('')]
// raised is the budget this notice set: a second try does not set it again.
const raised = ref('')

async function again() {
  const { failed: f, namespace, name, plan } = props
  const answers = f.message.decisions ?? []
  ;[busy.value, error.value] = [true, '']
  try {
    if (f.raiseTo && raised.value !== f.raiseTo) {
      emit('view', await raisePlanBudget(namespace, name, plan, f.raiseTo))
      raised.value = f.raiseTo
    }
  } catch (e) {
    ;[busy.value, error.value] = [false, `The budget was not raised: ${errorMessage(e)}`]
    return
  }
  try {
    // One key per failed message: a second click or tab sends it once.
    await postPlanChat(namespace, name, plan, { body: f.message.body ?? '', clientKey: `again-${f.message.id}`, kind: 'message', ...(answers.length ? { decisions: answers } : {}) })
    emit('sent')
  } catch (e) {
    if (e instanceof DecisionsChanged) await review()
    else error.value = chatPostError(e)
  } finally {
    busy.value = false
  }
}

async function review() {
  const { failed: f, namespace, name, plan } = props
  error.value = 'The decisions changed since; your answers are kept. Check them in the decision window and send them there.'
  try {
    const v = await getPlan(namespace, name, plan)
    writePicks(wizardKey(namespace, name, plan), {
      clientKey: crypto.randomUUID(), picks: picksFrom(f.message.decisions ?? [], v.decisions ?? []), text: f.message.body ?? '',
    })
    emit('view', v)
    emit('review')
  } catch (e) {
    error.value = errorMessage(e)
  }
}

const actions = computed(() =>
  props.canPost && props.failed.label
    ? [{ label: props.failed.label, color: 'neutral' as const, variant: 'outline' as const, loading: busy.value, class: 'min-h-11 tablet:min-h-0', onClick: () => void again() }]
    : [],
)
</script>

<template>
  <UAlert
    data-plan-failed
    role="alert"
    :color="alertColor('danger')"
    variant="subtle"
    title="The agent's turn failed"
    :description="[failed.reason, failed.lost, error].filter(Boolean).join(' ')"
    :actions="actions"
    :ui="{ description: 'wrap-anywhere' }"
  />
</template>

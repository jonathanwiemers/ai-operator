<script setup lang="ts">
import { errorMessage } from '../format'
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
// Create the milestone of a plan's draft (R12, Decisions 8, 10; draftKey 0: a new draft): title, final draft, Spec / Autopilot, the appended lines and the estimate.
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { createPlanMilestone, getEstimate } from '../client'
import { estimateLabel } from '../estimate'
import { useRoute } from 'vue-router'
import { createWarning } from '../planDecisions'
import { planTabs, tabQuery } from '../streamTabs'
import { draftRepos, planHeaderLines, planMilestoneTitle, type PlanRepo } from '../planRows'
import UButton from '@nuxt/ui/components/Button.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import UCheckbox from '@nuxt/ui/components/Checkbox.vue'
import USwitch from '@nuxt/ui/components/Switch.vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'
import ExtLink from './ExtLink.vue'
import type { PlanCompanionTarget, PlanDraftView, PlanMilestoneView } from '../generated/views'
import { filledIn, filledInLine, forwardRefs } from '../planCreateAll'
import { useBackClose } from '../ui/useBackClose'

const UModal = defineAsyncComponent(() => import('@nuxt/ui/components/Modal.vue'))
const props = defineProps<{ namespace: string; name: string; plan: string; draftKey: number; title: string; draft: string; drafts?: PlanDraftView[]; pending?: number; targets?: PlanCompanionTarget[]; companions?: string[] }>()
const route = useRoute()
const warning = computed(() => createWarning(props.pending ?? 0))
const emit = defineEmits<{ created: [] }>()
const open = defineModel<boolean>('open', { required: true })
const [title, text, spec, autopilot, estimate, error, busy] = [ref(''), ref(''), ref(true), ref(true), ref(''), ref(''), ref(false)]
const created = ref<PlanMilestoneView | null>(null)
// ahead counts the edited text's references to later drafts, written as their titles.
const ahead = computed(() => forwardRefs(text.value, props.drafts ?? [], props.draftKey))
const fills = computed(() => (created.value ? filledIn(created.value).map(filledInLine) : []))
// companions: one row per companion target, prechecked from the draft's
// companions; merge defaults to the target's autoMerge (D1022-P4).
const companions = ref<{ project: string; on: boolean; merge: boolean }[]>([])
const repos = computed<PlanRepo[]>(() => companions.value.filter((c) => c.on).map((c) => ({ project: c.project, merge: c.merge })))
useBackClose(open)
watch(open, async (o) => {
  if (!o) return
  [title.value, text.value, error.value, created.value, estimate.value] = [planMilestoneTitle(props.title, props.draft), props.draft, '', null, '…']
  const pre = draftRepos(props.companions, props.targets).map((r) => r.project)
  companions.value = (props.targets ?? []).map((t) => ({ project: t.project, on: pre.includes(t.project), merge: t.autoMerge }))
  estimate.value = await getEstimate(props.namespace, props.name, { plan: props.plan, draft: props.draftKey }).then(estimateLabel, (e) => (errorMessage(e)))
}, { immediate: true })
async function create() {
  [busy.value, error.value] = [true, '']
  try {
    created.value = await createPlanMilestone(props.namespace, props.name, props.plan,
      { key: props.draftKey, title: title.value.trim(), description: text.value.trim(), spec: spec.value, autopilot: autopilot.value, ...(repos.value.length ? { repos: repos.value } : {}) })
    emit('created')
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <UModal v-model:open="open" title="Create milestone" :dismissible="!busy" :ui="{ overlay: 'z-40', content: 'z-40 tablet:max-w-3xl' }">
    <template #body>
      <UAlert v-if="created" role="status" data-plan-created :color="alertColor('info')" variant="subtle" class="mt-3">
        <template #description>
        Created the milestone %{{ created.iid }}: <ExtLink :href="created.webURL">on GitLab</ExtLink>.
        <ul v-if="fills.length" class="m-0 mt-1 pl-5" data-filled-in aria-label="References to this milestone">
          <li v-for="l in fills" :key="l">{{ l }}</li>
        </ul>
        </template>
      </UAlert>
      <div v-else class="flex flex-col gap-2 text-sm" data-plan-create>
        <UAlert v-if="warning" role="status" data-create-warning :color="alertColor('warning')" variant="subtle" class="mt-3">
          <template #description>
          {{ warning }}.
          <RouterLink :to="{ query: tabQuery(route.query, 'decisions', planTabs) }" @click="open = false">Review them</RouterLink>
          </template>
        </UAlert>
        <UAlert v-if="ahead" role="status" data-forward-refs :color="alertColor('info')" variant="subtle"
          :description="`Refers to later drafts: ${ahead}. Their titles are used until they are created.`" />
        <UInput v-model="title" :maxlength="255" aria-label="Title" placeholder="Title" />
        <UTextarea v-model="text" :rows="14" spellcheck="true" aria-label="Description" :ui="{ base: 'font-mono text-base/5 tablet:text-[13px]/5' }" />
        <div class="flex gap-4"><USwitch v-model="spec" label="Spec" /><USwitch v-model="autopilot" label="Autopilot" /></div>
        <fieldset v-if="companions.length" class="m-0 flex flex-col gap-1.5 border-0 p-0" data-plan-companions>
          <legend class="mb-1 p-0">Companion repositories</legend>
          <div v-for="c in companions" :key="c.project" class="flex flex-wrap items-center gap-x-4 gap-y-1" :data-plan-companion="c.project">
            <UCheckbox v-model="c.on" :label="c.project" :ui="{ label: '[overflow-wrap:anywhere]' }" />
            <USwitch v-model="c.merge" label="merge" :disabled="!c.on" :aria-label="`Merge ${c.project}`" />
          </div>
        </fieldset>
        <pre class="m-0 text-xs text-(--text-2) [overflow-wrap:anywhere] whitespace-pre-wrap" aria-label="Lines the operator appends">{{ planHeaderLines(spec, autopilot, repos).join('\n') }}</pre>
        <span data-estimate>Estimate: {{ estimate }}</span>
        <UAlert v-if="error" role="alert" :color="alertColor('danger')" variant="subtle" class="mt-3 [overflow-wrap:anywhere]" :description="error" />
      </div>
    </template>
    <template #footer>
      <UButton color="neutral" variant="outline" :label="created ? 'Close' : 'Cancel'" :disabled="busy" @click="open = false" />
      <UButton v-if="!created" :label="busy ? '…' : 'Create milestone'" :disabled="busy || !title.trim() || !text.trim()" @click="create" />
    </template>
  </UModal>
</template>

<script setup lang="ts">
import { errorMessage } from '../format'
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UFormField from '@nuxt/ui/components/FormField.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import ULink from '@nuxt/ui/components/Link.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import USelectMenu from '@nuxt/ui/components/SelectMenu.vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'
import { computed, reactive, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { session } from '../api'
import { ApiError, createPlan, getDependencies, getPlans, planAreas } from '../client'
import { draftsOf, dropText } from '../map/drafts'
import { takeOver } from '../planHandover'
import type { PlanArea } from '../generated/api'
import { plannable, projectKey } from '../dependencies'
import { areasAlert, areasFailed, type AreasAlert } from '../planAreas'
import { planPrefill } from '../planFromDependency'
import ExtLink from '../components/ExtLink.vue'
import { useResource } from '../live'
import { pageHeaderUi } from '../pageHeader'
import { pastedFiles } from '../attachments'
import AttachmentPicker from '../components/AttachmentPicker.vue'
import { startPlan } from '../planNewSubmit'
import { uploadPlanFile } from '../planUpload'
import { planStartGroups, planStartMenuItems } from '../planStart'

// The New plan page (spec plan-anywhere, Decisions 4 and 5): pick a project
// you may steer, write the first message, and Start plan creates the plan
// with it and opens the plan page. ?project=<namespace>/<name> preselects a
// project the picker offers. With ?dependency=<mr> as well (Plan a
// milestone on a Dependencies row), the row's assessment fills in empty
// title and message, and a removable chip links the plan to the merge
// request (source); a row no longer plannable shows a note instead. A text written on
// the live map comes along (planHandover.ts) and leaves its box there once it is used.

// The server's limit of a chat message (internal/ui/chat.go); it checks it again.
const maxMessage = 16384
// The fields the server may name in a 400; other errors show by the button.
const fields = ['project', 'message', 'title', 'source', 'area'] as const
type Field = (typeof fields)[number]

const route = useRoute()
const router = useRouter()
const { data: overview, error: loadError } = useResource(() => 'plans', () => getPlans(), ['project'])

const groups = computed(() => planStartGroups(overview.value?.projects ?? []))
const items = computed(() => planStartMenuItems(groups.value))
const offered = computed(() => groups.value.flatMap((g) => g.items))

const project = ref<string | undefined>()
const message = ref('')
const title = ref('')
const files = ref<File[]>([])
const picker = useTemplateRef<InstanceType<typeof AttachmentPicker>>('picker')
let pasted = 0
const errors = reactive<Partial<Record<Field, string>>>({})
const formError = ref<string | null>(null)
const sending = ref(false)

const selected = computed(() => offered.value.find((i) => i.value === project.value))
// The server counts characters (code points) of the trimmed message.
const messageLength = computed(() => [...message.value.trim()].length)

// Preselect ?project= once the projects have loaded, when it is offered.
watch(
  offered,
  (list) => {
    const want = route.query.project
    if (!selected.value && typeof want === 'string' && list.some((i) => i.value === want)) project.value = want
  },
  { immediate: true },
)

// The Renovate merge request the plan starts from (D1017-P2): loaded once,
// prefilled only while title and message are both empty.
const source = ref<{ project: string; mr: number; title: string; url?: string } | null>(null)
const sourceNote = ref<string | null>(null)
async function loadSource(key: string, mr: number) {
  try {
    const row = (await getDependencies(key)).rows.find((r) => r.mr === mr && projectKey(r) === key)
    if (!row || !plannable(row)) {
      sourceNote.value = `Renovate !${mr} can no longer start a plan: it is not an assessed merge request waiting for one.`
      return
    }
    if (!message.value && !title.value) ({ title: title.value, message: message.value } = planPrefill(row))
    source.value = { project: key, mr, title: row.title ?? '', url: row.webURL }
  } catch (e) {
    sourceNote.value = `Renovate !${mr} could not be loaded: ${errorMessage(e)}`
  }
}
const wantMR = Number(route.query.dependency)
if (typeof route.query.project === 'string' && Number.isInteger(wantMR) && wantMR > 0) void loadSource(route.query.project, wantMR)
const handed = takeOver()
if (handed && !message.value && !title.value && !route.query.dependency) message.value = handed.text
// Removing the chip, or picking another project, drops the link; the text stays.
function dropSource() {
  source.value = null
  delete errors.source
}
watch(project, (p) => {
  if (p && source.value && p !== source.value.project) dropSource()
})

// The Area field (specs plan-areas, R4, and areas-file-problems, R3): General, which sends no area, or
// one area of the picked project's areas file. Picking a project loads its
// areas and resets the field; only the answer for the project still picked
// is applied. A broken entry leaves the valid areas; no file, one nobody can
// read and a failed load offer General only. The hint says that the file is
// missing, the alert everything else. Neither blocks starting a plan.
// The alert's text is opaque: at the kit's 90 % it is below 4.5:1 in light.
const general = 'General'
const areasDoc = 'https://github.com/jonathanwiemers/ai-operator/blob/main/docs/reference/areas-file.md'
const areas = ref<PlanArea[]>([])
const areaName = ref<string | undefined>(general)
const areasLoading = ref(false)
const areasMissing = ref(false)
const areasProblem = ref<AreasAlert | null>(null)
const areaItems = computed(() => [
  { label: general, value: general },
  ...areas.value.map((a) => ({ label: a.name, value: a.name, description: a.description })),
])
const area = computed(() => areas.value.find((a) => a.name === areaName.value))
let areasFor: string | undefined
async function loadAreas(key: string) {
  const p = offered.value.find((i) => i.value === key)
  areasFor = key
  areas.value = []
  areasMissing.value = false
  areasProblem.value = null
  delete errors.area
  if (!p) return
  areaName.value = undefined
  areasLoading.value = true
  try {
    const v = await planAreas(p.namespace, p.name)
    if (areasFor !== key) return
    areas.value = v.areas ?? []
    areasMissing.value = !v.found
    areasProblem.value = areasAlert(v)
  } catch (e) {
    if (areasFor === key) areasProblem.value = areasFailed(errorMessage(e))
  } finally {
    if (areasFor === key) {
      areasLoading.value = false
      areaName.value = general
    }
  }
}
watch(project, (p) => {
  if (p) void loadAreas(p)
})

// Paste and drop on the message field add files, as in the plan chat's composer.
function onPaste(ev: ClipboardEvent) {
  const list = [...(ev.clipboardData?.files ?? [])]
  if (sending.value || !list.length) return
  ev.preventDefault()
  const named = pastedFiles(list, pasted + 1)
  pasted += named.filter((f, i) => f !== list[i]).length
  picker.value?.add(named)
}
const hasFiles = (ev: DragEvent) => !!ev.dataTransfer?.types.includes('Files')
function onDragover(ev: DragEvent) {
  if (!sending.value && hasFiles(ev)) ev.preventDefault()
}
function onDrop(ev: DragEvent) {
  if (sending.value || !hasFiles(ev)) return
  ev.preventDefault()
  picker.value?.add([...(ev.dataTransfer?.files ?? [])])
}

const canSubmit = computed(() => !sending.value && !!selected.value && messageLength.value > 0 && messageLength.value <= maxMessage)

async function submit() {
  const p = selected.value
  if (!canSubmit.value || !p) return
  for (const k of fields) delete errors[k]
  formError.value = null
  sending.value = true
  try {
    const res = await startPlan({
      files: files.value,
      message: message.value,
      title: title.value,
      source: source.value ? { dependencyUpdate: { mr: source.value.mr } } : undefined,
      area: area.value,
      upload: (f) => uploadPlanFile(p.namespace, p.name, f),
      create: (body) => createPlan(p.namespace, p.name, body),
    })
    if ('error' in res) {
      // Message, title, project and chips stay; a 409 error already says to connect GitLab.
      errors.message = res.error
      return
    }
    if (handed) {
      draftsOf(session.me!.username)
      dropText(handed.box, handed.text)
    }
    await router.push({ name: 'plans', params: { namespace: p.namespace, name: p.name, plan: res.plan.name } })
  } catch (e) {
    if (e instanceof ApiError && (fields as readonly string[]).includes(e.field ?? '')) errors[e.field as Field] = e.message
    else formError.value = errorMessage(e)
  } finally {
    sending.value = false
  }
}

// Shared looks with the research form: 16 px and 44 px on phones, the
// app's 14 px from a tablet on.
const fieldUI = { label: 'font-semibold text-meta', hint: 'text-meta', error: 'text-meta [overflow-wrap:anywhere]', help: 'text-meta' }
const control = 'text-base/5 tablet:text-sm/5'
</script>

<template>
  <div class="page">
    <UPageHeader title="New plan" :ui="pageHeaderUi" />

    <UAlert v-if="loadError" :color="alertColor('danger')" variant="subtle" class="mt-3 [overflow-wrap:anywhere]" :description="loadError" />
    <div v-else-if="!overview" class="card empty">Loading…</div>
    <UEmpty
      v-else-if="!offered.length"
      icon="i-lucide-map"
      title="You may not start plans in any project."
      class="section"
      data-plan-new-empty
    />

    <form
      v-else
      class="card mt-[18px] flex max-w-[820px] min-w-0 flex-col gap-[18px] px-4 py-4 tablet:px-5 tablet:py-[18px]"
      data-plan-new-form
      novalidate
      @submit.prevent="submit"
    >
      <UFormField label="Project" name="project" required :error="errors.project" :ui="fieldUI">
        <USelectMenu
          v-model="project"
          :items="items"
          value-key="value"
          :filter-fields="['label', 'description']"
          placeholder="Pick a project"
          :search-input="{ placeholder: 'Search projects…', ui: { base: control } }"
          trailing-icon="i-lucide-chevron-down"
          selected-icon="i-lucide-check"
          class="min-h-11 w-full tablet:min-h-0"
          :ui="{ base: control, item: 'min-h-11 tablet:min-h-0' }"
          data-plan-project
        />
      </UFormField>

      <UFormField label="Area" name="area" hint="Optional; the part of the project this plan is about" :error="errors.area" :ui="fieldUI">
        <USelectMenu
          v-model="areaName"
          :items="areaItems"
          value-key="value"
          :filter-fields="['label', 'description']"
          :disabled="areasLoading"
          :placeholder="areasLoading ? 'Loading areas…' : general"
          :search-input="{ placeholder: 'Search areas…', ui: { base: control } }"
          trailing-icon="i-lucide-chevron-down"
          selected-icon="i-lucide-check"
          class="min-h-11 w-full tablet:min-h-0"
          :ui="{ base: control, item: 'min-h-11 tablet:min-h-0', itemDescription: '[overflow-wrap:anywhere] whitespace-normal' }"
          data-plan-area-select
        />
        <template v-if="areasMissing" #help>
          <span data-plan-area-hint>
            This project offers no areas yet. Add <code>.ai-operator/areas.yaml</code> to its default branch.
            <ULink :to="areasDoc" target="_blank" external class="underline">How to add areas</ULink>
          </span>
        </template>
      </UFormField>
      <UAlert
        v-if="areasProblem"
        :color="alertColor('warning')"
        variant="subtle"
        icon="i-lucide-triangle-alert"
        class="[overflow-wrap:anywhere]"
        :title="areasProblem.title"
        :ui="{ description: 'opacity-100' }"
        role="status"
        data-plan-area-alert
      >
        <template #description>
          <p v-for="(line, i) in areasProblem.lines" :key="i" data-plan-area-problem>{{ line }}</p>
          <ULink v-if="areasProblem.doc" :to="areasDoc" target="_blank" external class="underline">How to add areas</ULink>
        </template>
      </UAlert>

      <UAlert
        v-if="sourceNote"
        :color="alertColor('neutral')"
        variant="subtle"
        icon="i-lucide-info"
        class="[overflow-wrap:anywhere]"
        :description="sourceNote"
        data-plan-source-note
      />
      <UFormField v-if="source" label="Source" name="source" :error="errors.source" :ui="fieldUI">
        <span
          class="inline-flex max-w-full items-center gap-1.5 rounded-full border border-(--border) bg-(--surface-2) p-0.5 pl-3 text-xs text-(--text)"
          data-plan-source-chip
        >
          <ExtLink :href="source.url" class="min-w-0 [overflow-wrap:anywhere]">Renovate !{{ source.mr }} · {{ source.title }}</ExtLink>
          <UButton
            icon="i-lucide-x"
            color="neutral"
            variant="ghost"
            size="xs"
            class="rounded-full"
            :aria-label="`Remove the link to Renovate !${source.mr}`"
            :disabled="sending"
            data-plan-source-remove
            @click="dropSource"
          />
        </span>
      </UFormField>

      <UFormField label="What do you want to plan?" name="message" required :error="errors.message" :ui="fieldUI">
        <div class="flex flex-col gap-1.5" @paste="onPaste" @dragover="onDragover" @drop="onDrop">
        <UTextarea
          v-model="message"
          :rows="5"
          autoresize
          placeholder="e.g. Add a CSV export to the Metrics page"
          class="w-full"
          :ui="{ base: control }"
          @keydown.meta.enter="submit"
          @keydown.ctrl.enter="submit"
        />
        <div class="flex flex-wrap items-center gap-2">
          <AttachmentPicker ref="picker" v-model="files" :disabled="sending" />
        </div>
        </div>
        <template #hint>
          <span :class="messageLength > maxMessage ? 'text-(--tone-danger-fg)' : 'text-(--text-3)'" data-counter>
            {{ messageLength }} / {{ maxMessage }}
          </span>
        </template>
      </UFormField>

      <UFormField label="Title" name="title" hint="Optional; the agent names the plan otherwise" :error="errors.title" :ui="fieldUI">
        <UInput v-model="title" autocomplete="off" class="w-full" :ui="{ base: control }" />
      </UFormField>

      <div class="flex flex-col gap-3 tablet:flex-row tablet:flex-wrap tablet:items-center">
        <UAlert
          v-if="formError"
          :color="alertColor('danger')"
          variant="subtle"
          class="[overflow-wrap:anywhere] tablet:flex-1"
          :description="formError"
          role="alert"
        />
        <UButton
          type="submit"
          :disabled="!canSubmit"
          :loading="sending"
          label="Start plan"
          class="min-h-11 justify-center tablet:ms-auto tablet:min-h-0"
        />
      </div>
    </form>
  </div>
</template>

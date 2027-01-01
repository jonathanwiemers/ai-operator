<script setup lang="ts">
// The text box of the live map's panel (docs/specs/desk-live-map.spec.md, "Who
// reads the text box"): To: always says who reads it, the line under the box
// what Send does, and the conversation of that reader follows. readers.ts
// decides who and how; drafts.ts keeps the text, one per reader. A new plan has no
// conversation yet: To: has its project, and a link leads to the New plan page.
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import USelect from '@nuxt/ui/components/Select.vue'
import USelectMenu from '@nuxt/ui/components/SelectMenu.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useId, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { chatPostError } from '../api'
import type { PlanUploads } from '../attachments'
import { alertColor } from '../badgeTone'
import { ApiError, createPlan, getMilestoneThread, getTaskThread, LoginRequiredError, NotFoundError, postMilestoneNote, postTaskChat, postTaskNote } from '../client'
import Composer from '../components/Composer.vue'
import ExtLink from '../components/ExtLink.vue'
import NoteThread from '../components/NoteThread.vue'
import PlanChat from '../components/PlanChat.vue'
import { connectURL } from '../connectGitLab'
import { errorMessage } from '../format'
import type { LooseIssues, MilestoneView, PlanView, TaskResponse } from '../generated/views'
import { useGitLabThread, useThreadPart } from '../gitlabThread'
import { noteNotice } from '../noteNotice'
import { handOver } from '../planHandover'
import { planNewTo, planReviewTo } from '../planStart'
import DeskChat from '../ui/DeskChat.vue'
import { announce } from '../ui/useAnnounce'
import { sendBox, storageKey, type Box } from './drafts'
import { plainClick } from './face'
import MapPilotChat from './MapPilotChat.vue'
import { focusBox } from './panelState'
import { wayTo, type Reader } from './readers'

const props = defineProps<{
  reader: Reader
  choices: Reader[]
  box: Box
  views: { milestone: MilestoneView | null; loose: LooseIssues | null; plan: PlanView | null; task: TaskResponse | null; chatOff: boolean }
  // back: where the connection to GitLab returns to; failure: why it failed.
  back: string
  failure: string
  // wants: the box takes the focus once it is there.
  wants: boolean
}>()
// started: the plan is created; its card has this id.
const emit = defineEmits<{ pick: [id: string]; menu: [open: boolean]; focused: []; started: [id: string]; view: [plan: PlanView] }>()
const router = useRouter()

const at = computed(() => ({ namespace: props.reader.namespace, name: props.reader.project }))

// The comments the reader reads: an issue's, or the milestone's tracking issue.
const { status, parts, error, load } = useGitLabThread(
  () => {
    const { reader, views } = props
    const { namespace, name } = at.value
    if (reader.kind === 'agent') return () => getTaskThread(namespace, name, reader.task!)
    const may = views.milestone?.permissions
    if (reader.kind === 'pilot' && may?.steer && !may.chat) return () => getMilestoneThread(namespace, name, reader.milestoneIID!)
    return null
  },
  () => {
    const { milestone: m, task: t } = props.views
    const run = t?.task.status.run
    // What changes the thread or who may read it: the views themselves are new at
    // every live event.
    return [m?.tracking?.iid, m?.permissions?.steer, m?.permissions?.chat, t?.permissions?.steer, t?.task.status.phase, run?.activeRunRequest, run?.observedRunRequest, run?.mergeRequestIID].join()
  },
)

const agent = computed(() => props.reader.kind === 'agent')
const prefix = computed(() => (props.box.about && props.reader.issue && !agent.value ? `#${props.reader.issue}: ` : ''))
const way = computed(() => wayTo({ ...props.reader, issue: agent.value || props.box.about ? props.reader.issue : undefined }, { ...props.views, gitlab: status.value }))
const part = computed(() => parts.value.find((p) => p.target === way.value.target))
const { messages, noteOf } = useThreadPart(() => part.value, () => status.value)

const fresh = computed(() => props.reader.kind === 'new')
const items = computed(() => props.choices.filter((r) => r.project || r.id === props.reader.id).map((r) => ({ value: r.id, label: r.ended ? `${r.label} (ended)` : r.label })))
const toID = useId()
// The menu of To: goes with the select, which then says nothing about it.
const menu = ref(false)
const select = computed(() => items.value.length > 1)
watch(select, () => (menu.value = false))
watch(menu, (v) => emit('menu', v))
onBeforeUnmount(() => emit('menu', false))
const writes = computed(() => ['chat', 'comment', 'new'].includes(way.value.how))
const placeholder = computed(() => (way.value.how === 'new' ? 'What do you want to plan?' : way.value.how === 'chat' ? 'Message the pilot…' : way.value.target === 'tracking' ? 'Message the pilot on GitLab…' : `Comment on #${props.reader.issue}…`))

// refused: the server answered, so nothing was posted.
const refused = (e: unknown) => (e instanceof ApiError && e.status < 500) || e instanceof NotFoundError || e instanceof LoginRequiredError
const chat = useTemplateRef<InstanceType<typeof MapPilotChat>>('chat')
// notice: what became of Desk commands the server sent instead of posting.
const notice = ref('')
async function send() {
  const { reader, box } = props
  const [{ namespace, name }, w] = [at.value, way.value]
  if (w.off || reader.ended || box.sending) return
  notice.value = ''
  if (w.how === 'new') {
    const plan = await sendBox(reader.id, {
      send: (message, clientKey) => createPlan(namespace, name, { message, clientKey }),
      repeatable: true,
      refused,
      say: (e) => (refused(e) ? errorMessage(e) : `No answer came: ${errorMessage(e)}. You can send it again, it starts only one plan.`),
    })
    if (!plan) return
    notice.value = 'The plan is started. Its card comes in a moment.'
    announce(notice.value)
    emit('started', `${namespace}/${name}/plan/${plan.name}`)
    return
  }
  if (w.how === 'chat') {
    const to = chat.value
    to?.begin(prefix.value + box.text.trim())
    const r = await sendBox(reader.id, {
      send: (body, clientKey) => postTaskChat(namespace, name, w.task!, { body, clientKey, kind: 'message' }),
      prefix: prefix.value,
      repeatable: true,
      refused,
      say: (e) => (refused(e) ? chatPostError(e) : `No answer came: ${errorMessage(e)}. You can send it again, it arrives only once.`),
    })
    if (r) to?.sent(r.id)
    else to?.drop()
    return
  }
  const r = await sendBox(reader.id, {
    send: (body) => (w.target === 'tracking' ? postMilestoneNote(namespace, name, reader.milestoneIID!, body) : postTaskNote(namespace, name, w.task!, 'issue', body)),
    prefix: prefix.value,
    repeatable: false,
    refused,
    say: errorMessage,
  })
  if (r) {
    notice.value = noteNotice(r)
    announce(notice.value || (w.iid ? `Comment posted on #${w.iid}` : 'Comment posted'))
  }
  await load()
}

// The New plan page gets the text along; the one here goes once the plan is started.
const take = (e: MouseEvent) => plainClick(e) && handOver({ text: props.box.text, box: props.reader.id })

// How the planner's messages show their images; as the plan's page does.
const uploads = shallowRef<PlanUploads>()
onMounted(async () => {
  if (props.reader.kind !== 'planner') return
  const { loadPlanUploads } = await import('../planUpload')
  uploads.value = await loadPlanUploads(at.value.namespace, at.value.name, props.back)
})

const area = useTemplateRef<HTMLElement>('area')
watch(
  [() => props.wants, () => way.value.how],
  async ([wants, how]) => {
    if (!wants || how === 'loading') return
    await nextTick()
    // Meanwhile a question may have come, whose answer goes first.
    if (!props.wants) return
    const text = area.value?.querySelector('textarea')
    if (text) focusBox(text)
    emit('focused')
  },
  { immediate: true, flush: 'post' },
)
</script>

<template>
  <section class="grid min-w-0 gap-2" aria-label="Write" data-map-talk>
    <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1" data-map-to>
      <span :id="toID" class="text-(--text-2)">To:</span>
      <!-- A project to start a plan in is searched for. -->
      <USelectMenu
        v-if="select && fresh"
        :model-value="reader.id"
        :items="items"
        value-key="value"
        color="neutral"
        size="sm"
        :aria-labelledby="toID"
        class="max-w-full min-w-0 max-tablet:min-h-11"
        :search-input="{ placeholder: 'Search projects…' }"
        :ui="{ content: 'z-50', item: 'max-tablet:min-h-11', value: 'leading-6' }"
        data-map-pick-project
        @update:model-value="(id) => id && emit('pick', String(id))"
        @update:open="(v) => (menu = v)"
      />
      <USelect
        v-else-if="select"
        :model-value="reader.id"
        :items="items"
        color="neutral"
        size="sm"
        :aria-labelledby="toID"
        class="max-w-full min-w-0 max-tablet:min-h-11"
        :ui="{ content: 'z-50', item: 'max-tablet:min-h-11', value: 'leading-6' }"
        @update:model-value="(id) => emit('pick', String(id))"
        @update:open="(v) => (menu = v)"
      />
      <span v-else class="min-w-0 font-medium wrap-anywhere">{{ reader.label }}</span>
      <UButton v-if="prefix && way.how !== 'none'" color="neutral" variant="soft" size="xs" trailing-icon="i-lucide-x" :aria-label="`About #${reader.issue}: leave the number out`" data-map-about @click="box.about = false">About <span class="font-mono">#{{ reader.issue }}</span></UButton>
    </div>

    <UAlert v-if="failure" :color="alertColor('warning')" variant="subtle" :description="failure" role="alert" data-map-connect-failed />
    <UAlert v-if="reader.ended" :color="alertColor('warning')" variant="subtle" role="status" data-map-ended :description="`The run on ${reader.issue ? `#${reader.issue}` : 'this issue'} has ended, so nobody would read this. Your text stays: pick another reader to send it.`" />
    <UAlert v-if="box.unsure" :color="alertColor('warning')" variant="subtle" role="alert" data-map-unsure description="No answer came from GitLab. Look below whether your comment is there before you send it again." />

    <div v-if="way.how === 'loading' && error" class="flex flex-wrap items-center gap-2" data-map-no-status>
      <p class="m-0 min-w-0 flex-1 text-(--tone-danger-fg)" role="alert">Your GitLab connection could not be checked: {{ error }}</p>
      <UButton color="neutral" variant="outline" size="sm" label="Try again" loading-auto @click="load" />
    </div>
    <p v-else-if="way.how === 'loading'" class="m-0 text-(--text-2)">Loading…</p>
    <UEmpty v-else-if="way.title" icon="i-lucide-bot" :title="way.title" :description="way.line" variant="naked" size="sm" />
    <p v-else-if="way.how === 'none'" class="m-0 text-(--text-2)" data-map-read-only>{{ way.line }}</p>
    <div ref="area" data-map-box class="min-w-0">
      <Composer
        v-if="writes"
        v-model="box.text"
        mode="chat"
        :placeholder="placeholder"
        hint="Enter+Ctrl/Cmd to send"
        :busy="box.sending"
        :disabled="box.sending"
        :off="reader.ended || (fresh && way.off)"
        :error="box.error"
        :connect-url="way.connect && status ? connectURL(status.login ?? '', back) : ''"
        @send="send"
      />
      <PlanChat
        v-else-if="way.how === 'plan' && views.plan"
        v-bind="at"
        class="plan"
        :plan="views.plan.name"
        :can-post="views.plan.permissions.steer"
        :phase="views.plan.phase"
        :spend-u-s-d="views.plan.spendUSD"
        :budget-u-s-d="views.plan.budgetUSD"
        :budget-limit-u-s-d="views.plan.budgetLimitUSD"
        :decisions="views.plan.decisions"
        :drafts="views.plan.drafts"
        :uploads="uploads"
        :box="box"
        :draft-key="`${storageKey(reader.id)}:sent`"
        :line="way.line"
        :back="back"
        @view="(v) => emit('view', v)"
        @review="router.push(planReviewTo({ ...at, plan: views.plan.name }))"
      />
    </div>
    <p v-if="writes" class="m-0 text-map-note text-(--text-2)" data-map-line>{{ way.line }}</p>
    <p v-if="fresh" class="m-0"><RouterLink :to="planNewTo(reader.project ? at : undefined)" data-map-new-plan @click="take">Write it on the New plan page</RouterLink> to pick an area or attach files.<span v-if="box.lost" data-map-second> That starts a second plan if yours has started already.</span></p>
    <p v-if="notice" class="m-0 text-(--text-2)" role="status">{{ notice }}</p>

    <MapPilotChat
      v-if="way.how === 'chat'"
      :key="way.task"
      ref="chat"
      v-bind="at"
      :task="way.task!"
      :label="reader.kind === 'queue' ? 'Conversation with the pilot of the loose issues' : 'Conversation with the pilot'"
      :busy="box.sending"
      :prompts="(reader.kind === 'queue' ? views.loose?.prompts : views.milestone?.prompts) ?? []"
    />
    <template v-else-if="way.how === 'comment' && status?.connected">
      <p v-if="error" class="m-0 text-(--tone-danger-fg)" role="alert">The comments could not be loaded: {{ error }}</p>
      <p v-if="part" class="m-0 text-map-note"><ExtLink :href="part.webURL">Comments on <span class="font-mono">#{{ part.iid }}</span></ExtLink></p>
      <DeskChat no-prompt :label="part ? `Comments on #${part.iid}` : 'Comments'" :messages="messages" :empty="part?.notes === null ? 'These comments could not be read with your account.' : 'No comments yet.'">
        <template #content="{ message }"><NoteThread v-if="noteOf(message.id)" :notes="[noteOf(message.id)!]" /></template>
      </DeskChat>
    </template>
  </section>
</template>

<style scoped>
.plan {
  padding: 0;
  border: 0;
  background: none;
}
</style>

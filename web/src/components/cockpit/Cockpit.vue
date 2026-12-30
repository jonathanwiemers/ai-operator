<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import UDashboardToolbar from '@nuxt/ui/components/DashboardToolbar.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import USwitch from '@nuxt/ui/components/Switch.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, provide, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { alertColor } from '../../badgeTone'
import { getDecisions } from '../../client'
import { cockpitDecisionsKey, decisionsByID } from '../../cockpitDecision'
import { followIntoView, showEventCard, stopEventCard } from '../../cockpitEventLink'
import { liveLines } from '../../cockpitLive'
import { holdsEvent, stepVersion } from '../../cockpitStep'
import { addedOnTop, PAGE_SIZE, windowed } from '../../listWindow'
import { useNow, useResource } from '../../live'
import { searchToolbarUi } from '../../pageHeader'
import type { ProjectDetail, PromptView, Task } from '../../types'
import { useNewOnTop } from '../../ui/useNewOnTop'
import { useCockpitStream, type CockpitStreamScope } from '../../useCockpitStream'
import LiveTranscript from '../LiveTranscript.vue'
import StateDot from '../StateDot.vue'
import CockpitStep from './CockpitStep.vue'

// Cockpit is a Cockpit tab (R7 of "Desk: one scroll, newest first"), top to
// bottom: the composer slot (a milestone's CockpitComposer; its sent(id)
// reloads the stream and waits for the pilot's answer to message id
// (expectAnswer), reload() only reloads, after a /pilot note), the pinned
// slot, a toolbar with Expand all and the search, the issue filter's chip,
// "N new", the feed of steps (cockpitFeed, newest first, PAGE_SIZE at a
// time) and Show older last. The filter is the URL hash #issue-<iid>
// (D944-P1); #event-<id> opens the step holding that event. liveTasks: the
// milestone's tasks when the transcript grant lets a filtered running issue
// show its Live transcript (opened by ?live=1).
const props = defineProps<{
  scope: CockpitStreamScope
  project?: ProjectDetail | null
  prompts?: PromptView[]
  canSteer?: boolean
  liveTasks?: readonly Task[]
}>()

const stream = useCockpitStream(() => props.scope)
const { scopeKind, feed, issue, older, historyOn, loading, loadingOlder, error } = stream
const route = useRoute()
const router = useRouter()
const now = useNow()

// The decisions the decision items revisit in place (R5, D819-P1): one load
// per Cockpit, of the milestone, or of the whole project (milestone 0) so
// every milestone's decisions resolve; the Overview loads none.
// Keyed on the scope's strings, so the inline scope object Stream.vue
// rebuilds on every render does not clear the decisions.
const decisions = useResource(
  () => {
    const { namespace, name, milestoneIID } = props.scope
    return namespace && name ? [namespace, name, milestoneIID ?? 0] : null
  },
  ([namespace, name, milestone]) => getDecisions(namespace, name, { milestone, q: '', state: 'all' }),
  ['task'],
)
provide(
  cockpitDecisionsKey,
  computed(() => decisionsByID(decisions.data.value?.decisions)),
)

const qDraft = ref('')
function applySearch() {
  stream.search(qDraft.value)
}

const expandAll = ref(false)

// The newest PAGE_SIZE steps; Show older shows more and loads the server's
// older pages once the loaded steps run out. Steps that come in on top do
// not push the ones the reader has out of the window.
const shown = ref(PAGE_SIZE)
const view = computed(() => windowed(feed.value, shown.value))
const versions = computed(() => feed.value.map(stepVersion))
// A new issue filter is a new list, not steps on top: its window starts over.
watch(
  [versions, issue] as const,
  ([after, i], [before, was]) => {
    if (i === was) shown.value += addedOnTop(before ?? [], after)
  },
  { flush: 'pre' },
)
function showOlder() {
  if (view.value.hidden <= PAGE_SIZE) void stream.loadOlder()
  shown.value += PAGE_SIZE
}
const list = useTemplateRef<HTMLElement>('list')
const { newCount, toTop } = useNewOnTop(list, () => versions.value)

// The issue filter follows the hash; a chip sets it, its × clears it, and a
// link to it keeps the feed in view while the cards above it load. Any
// other hash, an #event-<id> link too, shows the whole feed, so the event's
// step is there whatever its issue. The Overview has none: issue numbers
// repeat across its projects.
const filterable = computed(() => scopeKind.value !== 'all')
const feedEl = useTemplateRef<HTMLElement>('feedEl')
watch(
  () => route.hash,
  (hash) => {
    const m = /^#issue-(\d+)$/.exec(hash)
    const next = m && filterable.value ? Number(m[1]) : undefined
    if (next === issue.value) return
    issue.value = next
    shown.value = PAGE_SIZE
    if (next != null) void nextTick(() => feedEl.value && followIntoView(feedEl.value, 'start'))
  },
  { immediate: true },
)
// An #issue- link on landing: the hash watcher ran before the feed mounted.
onMounted(() => {
  if (issue.value != null && feedEl.value) followIntoView(feedEl.value, 'start')
})
function setHash(hash: string) {
  void router.push({ path: route.path, query: route.query, hash })
}
const live = computed(() => {
  if (!props.liveTasks || issue.value == null) return undefined
  return liveLines(props.liveTasks, now.value).find((l) => l.iid === issue.value)
})
const liveOpen = ref(false)
watch(
  () => [route.query.live, !!live.value] as const,
  ([want, has]) => {
    if (want === '1' && has) liveOpen.value = true
  },
  { immediate: true },
)

// #event-<id>: open the step holding the event, within the window, and, in
// a story step, the part with the event (revealEvent), and show its card;
// once per hash, also when the step arrives after it.
const revealed = ref('')
const revealEvent = ref<number>()
let followed = ''
watch(
  () => [route.hash, feed.value] as const,
  ([hash, steps]) => {
    const id = /^#event-(\d+)$/.exec(hash)?.[1]
    if (!id) {
      // Only when the hash moved off an event: the feed's own changes must
      // not stop an #issue- link's followIntoView.
      if (followed) stopEventCard()
      followed = ''
      revealed.value = ''
      revealEvent.value = undefined
      return
    }
    if (followed === hash) return
    const at = steps.findIndex((s) => holdsEvent(s, Number(id)))
    if (at < 0) return
    followed = hash
    revealed.value = steps[at]!.key
    revealEvent.value = Number(id)
    if (at >= shown.value) shown.value = at + 1
    void nextTick(() => showEventCard(`event-${id}`))
  },
  { immediate: true },
)
onBeforeUnmount(stopEventCard)
</script>

<template>
  <div class="cockpit" data-cockpit>
    <slot name="composer" :sent="stream.expectAnswer" :reload="stream.reload" />

    <!-- #pinned: an Inbox proposal without a prompt lands here (inboxRoute). -->
    <section id="pinned" aria-label="Pinned" class="scroll-mt-3" data-cockpit-pinned>
      <slot name="pinned" />
    </section>

    <section ref="feedEl" aria-label="Stream" class="scroll-mt-3" data-cockpit-stream>
      <UDashboardToolbar class="mt-3" :ui="searchToolbarUi" data-tab-toolbar>
        <template #left>
          <USwitch v-model="expandAll" label="Expand all" data-cockpit-expand />
        </template>
        <template #right>
          <form role="search" class="w-full tablet:w-45" @submit.prevent="applySearch">
            <UInput
              v-model="qDraft"
              type="search"
              placeholder="Search…"
              aria-label="Search the Cockpit"
              icon="i-lucide-search"
              class="w-full"
              :ui="{ base: 'tablet:text-sm/5' }"
            />
          </form>
        </template>
      </UDashboardToolbar>

      <div v-if="issue != null" class="filter">
        <UButton
          color="primary"
          variant="soft"
          size="sm"
          trailing-icon="i-lucide-x"
          :label="`#${issue}`"
          :aria-label="`Show all issues, not only #${issue}`"
          data-cockpit-filter
          @click="setHash('')"
        />
        <span v-if="live" class="flex min-w-0 items-center gap-1.5 text-meta" data-cockpit-line>
          <StateDot v-if="live.state" :state="live.state" />
          <span class="min-w-0 [overflow-wrap:anywhere]">{{ live.text }}</span>
        </span>
        <UCollapsible v-if="live" v-model:open="liveOpen" data-cockpit-live>
          <template #default="{ open }">
            <UButton
              color="neutral"
              variant="ghost"
              size="sm"
              icon="i-lucide-activity"
              label="Live transcript"
              :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
            />
          </template>
          <template #content>
            <LiveTranscript :namespace="scope.namespace ?? ''" :name="scope.name ?? ''" :task="live.task" :pod="live.pod" :run="live.run" />
          </template>
        </UCollapsible>
      </div>

      <UAlert v-if="!historyOn" :color="alertColor('info')" variant="subtle" class="mt-3" description="History needs the research database." />
      <UAlert v-if="error" :color="alertColor('danger')" variant="subtle" class="mt-3" :description="error" />
      <!-- Zero height: the button floats over the steps, so it moves nothing when it comes and goes. -->
      <div class="sticky top-2 z-10 flex h-0 justify-center overflow-visible">
        <UButton v-if="newCount" size="xs" color="primary" variant="solid" icon="i-lucide-arrow-up" data-cockpit-new @click="toTop">
          {{ newCount }} new
        </UButton>
      </div>
      <div v-if="loading && !feed.length" class="empty">Loading…</div>
      <UEmpty v-else-if="!feed.length" icon="i-lucide-activity" title="No events yet." variant="naked" size="sm" />
      <ol ref="list" class="steps" data-cockpit-steps>
        <CockpitStep
          v-for="s in view.items"
          :key="s.key"
          :data-entry-key="s.key"
          :data-entry-version="stepVersion(s)"
          :step="s"
          :expand-all="expandAll"
          :reveal="revealed === s.key"
          :reveal-event="revealed === s.key ? revealEvent : undefined"
          :filterable="filterable"
          :scope-kind="scopeKind"
          :project="project"
          :prompts="prompts"
          :can-steer="canSteer"
          @filter="setHash(`#issue-${$event}`)"
          @posted="stream.reload"
        />
      </ol>
      <UButton
        v-if="view.hidden || older"
        color="neutral"
        variant="outline"
        size="sm"
        class="older"
        icon="i-lucide-history"
        label="Show older"
        :loading="loadingOlder"
        data-cockpit-older
        @click="showOlder"
      />
    </section>
  </div>
</template>

<style scoped>
.cockpit {
  display: grid;
  gap: 8px;
  min-width: 0;
}
.filter {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
}
.steps {
  display: grid;
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
}
.older {
  margin: 16px auto 4px;
  display: flex;
}
</style>

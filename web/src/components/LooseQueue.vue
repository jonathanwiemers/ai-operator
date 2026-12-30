<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, reactive, useTemplateRef, watch } from 'vue'
import type { ChatCommand } from '../chatState'
import { ciLabel, ciTone, relTime } from '../format'
import type { LooseIssues } from '../generated/views'
import { keepRows } from '../keepInView'
import { useNow } from '../live'
import { finishedRows, looseAnchor, offersResume, opens, queueBadge, queueRows, rowLine, type QueueRow } from '../looseIssues'
import { promptAnchor } from '../promptCard'
import Truncated from '../ui/Truncated.vue'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import LooseItemMenu from './LooseItemMenu.vue'
import LooseProblemDetails from './LooseProblemDetails.vue'
import LooseProposal from './LooseProposal.vue'
import Markdown from './Markdown.vue'
import RelTime from './RelTime.vue'
import WorkBadge from './WorkBadge.vue'
import WorkLine from './WorkLine.vue'

// LooseQueue is the Queue view of the Loose issues tab: one list with
// the queue's own rows (its pause or problem, the pilot's proposals), then a row
// per unfinished issue (queueRows): its state as a badge, its title, and what
// happens with it. A row with a problem or a question opens to its details
// (LooseProblemDetails), a proposal to its answer (LooseProposal). take: the
// user may act on the queue, so each issue has its ⋯ menu; sending is the key
// of the command on its way; sent: a proposal was answered. Titles,
// reasons, summaries and questions are untrusted: text, or markdown without HTML.
const props = defineProps<{ namespace: string; name: string; view: LooseIssues; take: boolean; sending: string }>()
const emit = defineEmits<{ sent: []; command: [cmd: ChatCommand, key: string] }>()

const now = useNow()
const rows = computed(() => queueRows(props.view))
const lines = computed(() => rows.value.map((r) => ({ r, line: rowLine(r, now.value) })))
// workOf is what goes on in the issue of a row at work.
const workOf = (r: QueueRow) => (r.state === 'working' ? r.item?.work : undefined)
const empty = computed(() => rows.value.every((r) => !r.iid))
const last = computed(() => finishedRows(props.view.items)[0])

// The open rows by their key. What needs you when the view is first shown starts
// open; a row that needs you later does not open by itself. A row that was open
// once has a key here: closing it hides its details, so a half-written answer
// stays.
const open = reactive<Record<string, boolean>>({})
for (const r of rows.value) if (r.state === 'needsYou') open[r.key] = true

const list = useTemplateRef('list')
watch(rows, (after, before) => {
  if (!list.value) return
  const order = (of: typeof after, key?: string) => String(of.find((r) => r.key === key)?.order)
  void keepRows(list.value, (el) => order(before, el.dataset.looseRow) !== order(after, el.dataset.looseRow))
})

// reveal opens the row of a link to its question (useLooseLink).
function reveal(id: string) {
  const row = rows.value.find((r) => r.prompts.some((p) => promptAnchor(p.id) === id))
  if (row) open[row.key] = true
}
defineExpose({ reveal })

// Links are 44 px high on a phone, else at least 24 px (WCAG target size).
const link = 'min-h-6 min-w-6 max-tablet:min-h-11'
</script>

<template>
  <div class="relative grid min-w-0 gap-6" data-loose-view="queue">
    <!-- Without a row of the queue's own, a link to it leads to the top. -->
    <span v-if="!rows.some((r) => r.anchor === looseAnchor({ issue: 0 }))" :id="looseAnchor({ issue: 0 })" class="absolute top-0" />
    <section v-if="rows.length" class="min-w-0" aria-labelledby="loose-queue">
      <h2 id="loose-queue" class="sr-only">The queue</h2>
      <!-- From the tablet width the rows share the list's columns. -->
      <ul ref="list" class="m-0 list-none divide-y divide-(--border) border-y border-(--border) p-0 tablet:grid tablet:grid-cols-[auto_minmax(0,1fr)_auto_auto_auto] tablet:gap-x-4">
        <li
          v-for="{ r, line } in lines"
          :id="r.anchor"
          :key="r.key"
          class="grid min-w-0 scroll-my-3 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 py-3 tablet:col-span-full tablet:grid-cols-subgrid tablet:items-start tablet:gap-x-4"
          :data-loose-row="r.key"
          :data-loose-state="r.state"
        >
          <WorkBadge v-if="workOf(r)" :work="workOf(r)!" class="w-fit" data-loose-badge />
          <Badge v-else :tone="queueBadge[r.state].tone" class="w-fit" data-loose-badge>{{ queueBadge[r.state].label }}</Badge>
          <div class="col-span-full row-start-2 grid min-w-0 gap-0.5 tablet:col-span-1 tablet:col-start-2 tablet:row-start-1">
            <div class="flex min-w-0 items-center gap-x-2 text-sm tablet:items-baseline">
              <ExtLink v-if="r.iid" :href="r.url" :class="['shrink-0 font-mono text-xs', link]">#{{ r.iid }}</ExtLink>
              <UButton
                v-if="opens(r)"
                color="neutral"
                variant="link"
                class="min-h-11 min-w-0 flex-1 justify-between p-0 text-left font-semibold text-(--text) tablet:min-h-0"
                :trailing-icon="open[r.key] ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
                :aria-expanded="!!open[r.key]"
                data-loose-toggle
                @click="open[r.key] = !open[r.key]"
              >
                <span class="min-w-0 wrap-anywhere"><span v-if="r.proposal" class="mr-1 font-mono text-xs font-normal text-(--text-2)">P{{ r.proposal }}</span>{{ r.proposal ? ' ' : '' }}{{ r.title || `Issue ${r.iid}` }}</span>
              </UButton>
              <b v-else class="min-w-0 font-semibold wrap-anywhere">{{ r.title }}</b>
            </div>
            <WorkLine v-if="workOf(r)" :work="workOf(r)!" :at="{ namespace, name, issue: r.iid, task: r.item?.task }" class="text-sm!" data-loose-line />
            <Truncated v-else :lines="2" :text="`${line.what} ${line.then}`" class="min-w-0 text-(--text-2)" data-loose-line><Markdown v-if="line.what" mode="inline" :text="line.what" />{{ line.what && line.then ? ' ' : '' }}{{ line.then }}</Truncated>
          </div>
          <div class="col-span-full row-start-3 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 empty:hidden tablet:col-span-1 tablet:col-start-3 tablet:row-start-1 tablet:max-w-56">
            <UButton
              v-if="take && !opens(r) && offersResume(r)"
              color="neutral"
              variant="outline"
              size="sm"
              class="min-h-11 tablet:min-h-0"
              label="Resume the queue"
              :disabled="!!sending"
              @click="emit('command', { cmd: 'resume' }, 'resume:0')"
            />
            <ExtLink v-if="r.item?.mergeRequestURL" :href="r.item.mergeRequestURL" :class="['font-mono text-xs', link]">!{{ r.item.mergeRequestIID }}</ExtLink>
            <ExtLink v-if="r.item?.doing?.ci" :href="r.item.doing.pipelineURL" :class="link" data-loose-pipeline>
              <span class="sr-only">{{ `Pipeline of #${r.iid}: ` }}</span>
              <Badge :tone="ciTone(r.item.doing.ci)">{{ ciLabel[r.item.doing.ci] }}</Badge>
            </ExtLink>
            <RouterLink
              v-if="r.item?.doing?.liveTask"
              :to="{ name: 'task', params: { namespace, name, task: r.item.doing.liveTask }, query: { tab: 'live' } }"
              :class="['inline-flex items-center', link]"
              :aria-label="`Live run of #${r.iid}`"
            >Live run</RouterLink>
            <Badge v-if="r.item?.ciGreenSinceHold" tone="success" :data-ci-green-since-hold="r.iid">CI green since the hold</Badge>
          </div>
          <span class="faint col-start-2 row-start-1 text-xs tablet:col-start-4 tablet:text-right"><RelTime v-if="r.since" :time="r.since" /></span>
          <LooseItemMenu v-if="take && r.item" class="col-start-3 row-start-1 tablet:col-start-5" :item="r.item" :sending="sending" @command="(cmd, key) => emit('command', cmd, key)" />
          <LooseProposal
            v-if="r.proposal && r.key in open"
            v-show="open[r.key]"
            class="col-span-full pt-2 text-sm tablet:col-start-2"
            :namespace="namespace"
            :name="name"
            :pilot="view.pilotTask"
            :proposal="r.proposal"
            :take="take"
            @sent="emit('sent')"
          />
          <LooseProblemDetails
            v-else-if="opens(r) && r.key in open"
            v-show="open[r.key]"
            class="col-span-full pt-2 text-sm tablet:col-start-2"
            :namespace="namespace"
            :name="name"
            :problem="r"
            :take="take"
            :sending="sending"
            @command="(cmd, key) => emit('command', cmd, key)"
          />
        </li>
      </ul>
    </section>
    <UEmpty v-if="empty" variant="naked" title="The queue is empty" data-loose-empty>
      <template v-if="last" #description>
        <span class="wrap-anywhere">The last finished issue is #{{ last.iid }} {{ last.title }}, {{ last.state === 'Merged' ? 'merged' : 'left' }} {{ relTime(last.mergedAt ?? last.leftAt, now) }}.</span>
      </template>
      <template v-if="take" #actions>
        <UButton :to="{ query: { ...$route.query, view: 'add' } }" replace color="neutral" variant="outline" class="min-h-11 tablet:min-h-0" label="Add issues" />
      </template>
    </UEmpty>
  </div>
</template>

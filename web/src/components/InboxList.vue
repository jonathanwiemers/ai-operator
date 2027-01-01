<script setup lang="ts">
import { computed } from 'vue'
import { absTime } from '../format'
import { planWord } from '../inboxNotify'
import { inboxReason, inboxRoute } from '../inboxRoute'
import { useNow } from '../live'
import { asksLine, blocksLine, unmarked, waitsLine } from '../needText'
import type { InboxItem } from '../types'
import Truncated from '../ui/Truncated.vue'
import DependencyDismiss from './DependencyDismiss.vue'
import ExtLink from './ExtLink.vue'
import Markdown from './Markdown.vue'
import PauseCardCompact from './PauseCardCompact.vue'
import RelTime from './RelTime.vue'

// InboxList is the Inbox's open items, one row each, as the Inbox page and
// the Overview Cockpit's pinned cards (R16 of "Desk: the Cockpit") show
// them. Each row links to the item's card (inboxRoute); nothing is answered
// here (D6), except Dismiss on a waiting Renovate merge request. A row says
// first what to decide (needText.ts), a problem's with its issue below. It is a list item whose title link covers it
// (after:absolute), so a tap anywhere opens the item. What sits above the
// cover keeps its own tap: the companion's merge request link and a clipped
// reason, which opens in place.
const props = defineProps<{ items: InboxItem[] }>()

const now = useNow()
const rows = computed(() =>
  props.items.map((item) => {
    const asks = item.kind === 'problem' ? asksLine(item) : ''
    return {
      item,
      asks,
      // below: whose problem it is and what it blocks.
      below: asks && [asks !== unmarked(item.title) && item.title, blocksLine(item)].filter(Boolean).join(' · '),
      // why: the reason, where the row does not say all of it yet.
      why: !asks ? inboxReason(item) : asks === unmarked(item.reason) ? '' : item.reason,
      waits: waitsLine(item, now.value),
    }
  }),
)

const row =
  'relative grid min-h-11 gap-1 px-3 py-1.5 hover:bg-(--surface-2) tablet:min-h-0 tablet:grid-cols-[120px_1fr_minmax(120px,0.6fr)_auto] tablet:items-baseline tablet:gap-3'
const cover = 'text-(--text) after:absolute after:inset-0 hover:no-underline'
const reason = 'muted min-w-0 text-meta [&[role=button]]:relative [&[role=button]]:z-1'
</script>

<template>
  <ul class="m-0 list-none divide-y divide-(--border) p-0">
    <li v-for="({ item, asks, below, why, waits }, i) in rows" :key="i" :data-inbox-kind="item.kind">
      <PauseCardCompact
        v-if="item.kind === 'pause'"
        flat
        :kind="item.pauseKind"
        :reason="item.reason"
        :issue="item.issueIID"
        :hold="item.hold"
        :project="item.project"
        :milestone-title="item.title"
        :waits="waits"
        :to="inboxRoute(item)"
      />
      <!-- A ready companion: the row opens the home task, the ref the companion MR in GitLab. -->
      <div v-else-if="item.kind === 'companionReady'" :class="row">
        <span class="font-semibold break-words">{{ item.project }}</span>
        <span class="min-w-0 break-words">
          <RouterLink :to="inboxRoute(item)" :class="cover"
            ><b>Companion ready</b><template v-if="item.issueIID"> · #{{ item.issueIID }}</template></RouterLink
          >
          {{ ' ' }}<ExtLink :href="item.url" class="mono relative z-1">{{ item.title }}</ExtLink>
        </span>
        <Truncated :lines="2" :class="reason"><Markdown mode="inline" :text="item.reason" /></Truncated>
        <span class="faint text-xs tablet:max-desktop:max-w-24"><time v-if="waits" class="muted" :datetime="item.at" :title="absTime(item.at)">{{ waits }}</time><RelTime v-else :time="item.at" /></span>
      </div>
      <!-- A plan that is ready or stopped: the reason is the start of the agent's reply or why its turn failed, untrusted, shown as plain text. -->
      <div v-else-if="item.kind === 'plan'" :class="row">
        <span class="font-semibold break-words">{{ item.project }}</span>
        <span class="min-w-0 break-words">
          <RouterLink :to="inboxRoute(item)" :class="cover"><b>{{ planWord(item) }}</b> · {{ item.title || 'Untitled plan' }}</RouterLink>
        </span>
        <Truncated :lines="2" :class="reason" :text="item.reason" />
        <span class="faint text-xs tablet:max-desktop:max-w-24"><time v-if="waits" class="muted" :datetime="item.at" :title="absTime(item.at)">{{ waits }}</time><RelTime v-else :time="item.at" /></span>
      </div>
      <div v-else :class="row">
        <span class="font-semibold break-words">{{ item.project }}</span>
        <span class="min-w-0 break-words">
          <RouterLink :to="inboxRoute(item)" :class="cover">
            <b v-if="item.kind === 'proposal' && item.proposalID != null">P{{ item.proposalID }}</b>
            <b v-else-if="item.kind === 'pilotError'">Pilot write rejected</b>
            <b v-else-if="item.kind === 'dependency'">Renovate !{{ item.mr }}</b>
            <b v-else-if="item.kind === 'lesson'">Lesson</b>
            <b v-else-if="item.issueIID">#{{ item.issueIID }}</b>
            {{ asks || item.title }}
          </RouterLink>
          <span v-if="below" class="muted block text-meta">{{ below }}</span>
        </span>
        <Truncated :lines="2" :class="[reason, !why && 'max-tablet:hidden']"><Markdown mode="inline" :text="why" /></Truncated>
        <span class="faint flex flex-wrap items-center gap-2 text-xs tablet:max-desktop:max-w-24">
          <time v-if="waits" class="muted" :datetime="item.at" :title="absTime(item.at)">{{ waits }}</time>
          <RelTime v-else :time="item.at" />
          <!-- Dismiss sits above the row's cover link, like the clipped reason. -->
          <DependencyDismiss v-if="item.kind === 'dependency' && item.mr" class="relative z-1" :namespace="item.namespace" :project="item.project" :mr="item.mr" />
        </span>
      </div>
    </li>
  </ul>
</template>

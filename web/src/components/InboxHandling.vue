<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import { answerCountdown } from '../answerWait'
import { absTime } from '../format'
import type { HandlingItem } from '../generated/views'
import { handlingKey, handlingRoute, handlingSubject } from '../inboxHandling'
import { PAGE_SIZE, windowed } from '../listWindow'
import { useNow } from '../live'
import Truncated from '../ui/Truncated.vue'
import Badge from './Badge.vue'
import RelTime from './RelTime.vue'

// InboxHandling is the Inbox's section "The operator is on it": the problems
// the operator works on, those an owner left, and the questions it answers
// itself when nobody does. Nobody has to act on them and they count nowhere.
// The rows are laid out like InboxList's: the title link covers the row, the
// clipped texts and the answer link sit above it. All texts are untrusted
// and shown as plain text.
const props = defineProps<{ items: HandlingItem[] }>()

const now = useNow()
const shown = ref(PAGE_SIZE)
const page = computed(() => windowed(props.items, shown.value))

const row =
  'relative grid min-h-11 gap-1 px-3 py-1.5 hover:bg-(--surface-2) tablet:min-h-0 tablet:grid-cols-[120px_1fr_minmax(120px,0.8fr)_auto] tablet:items-baseline tablet:gap-3'
const cover = 'text-(--text) after:absolute after:inset-0 hover:no-underline'
const text = 'min-w-0 text-meta [&[role=button]]:relative [&[role=button]]:z-1'
</script>

<template>
  <section v-if="items.length" aria-labelledby="inbox-handling" data-inbox-handling>
    <h2 id="inbox-handling" class="m-0 text-sm font-semibold">The operator is on it ({{ items.length }})</h2>
    <ul class="m-0 mt-2 list-none divide-y divide-(--border) p-0">
      <li v-for="item in page.items" :key="handlingKey(item)" :class="row">
        <span class="font-semibold break-words"
          >{{ item.project }}<template v-if="item.milestoneIID"> · %{{ item.milestoneIID }}</template></span
        >
        <div class="grid min-w-0 justify-items-start gap-1">
          <RouterLink :to="handlingRoute(item)" :class="[cover, 'min-h-6 max-w-full break-words']"
            ><b>{{ handlingSubject(item) }}</b> {{ item.title }}</RouterLink
          >
          <Badge v-if="item.leftByOwner" tone="neutral">Left by an owner</Badge>
          <span v-if="item.answerAt" class="flex flex-wrap items-center gap-x-2 text-meta">
            <time :datetime="item.answerAt" :title="absTime(item.answerAt)" data-handling-countdown>{{ answerCountdown(item.answerAt, now) }}</time>
            <UButton size="xs" color="neutral" variant="outline" class="relative z-1" :to="handlingRoute(item)" :aria-label="`Answer now: ${item.title}`">Answer now</UButton>
          </span>
        </div>
        <div class="grid min-w-0 gap-1">
          <Truncated :lines="2" :class="text" :text="item.what" />
          <Truncated v-if="item.trying" :lines="2" :class="['muted', text]" :text="item.trying" />
        </div>
        <span class="faint text-xs"><RelTime :time="item.since" /></span>
      </li>
    </ul>
    <div v-if="page.hidden" class="mt-3 flex justify-center">
      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" data-list-older @click="shown += PAGE_SIZE">Show older</UButton>
    </div>
  </section>
</template>

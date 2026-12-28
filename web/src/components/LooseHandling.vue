<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import { computed, reactive, ref } from 'vue'
import { answerCountdown } from '../answerWait'
import type { ChatCommand } from '../chatState'
import { absTime } from '../format'
import { PAGE_SIZE, windowed } from '../listWindow'
import { useNow } from '../live'
import { rowOf, type QueueRow } from '../looseIssues'
import { promptAnchor } from '../promptCard'
import Truncated from '../ui/Truncated.vue'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'
import LooseItemMenu from './LooseItemMenu.vue'
import PromptCard from './PromptCard.vue'
import RelTime from './RelTime.vue'

// LooseHandling is the Loose issues tab's list "The operator is on it": the
// queue's problems nobody has to act on, and the questions the operator
// answers itself when no owner does. A row's question opens its card in
// place, where an owner answers it earlier. take: the user may act on the
// queue, so each issue has its ⋯ menu; sending is the key of the command on its
// way. All texts are untrusted and shown as plain text.
const props = defineProps<{ namespace: string; name: string; rows: QueueRow[]; take: boolean; sending: string }>()
const emit = defineEmits<{ command: [cmd: ChatCommand, key: string] }>()

const now = useNow()
const shown = ref(PAGE_SIZE)
const page = computed(() => windowed(props.rows, shown.value))
const open = reactive<Record<string, boolean>>({})

// reveal renders the row a link leads to (rowOf), and opens it for a link to
// its question.
function reveal(id: string) {
  const i = rowOf(props.rows, id)
  const row = props.rows[i]
  if (!row) return
  shown.value = Math.max(shown.value, i + 1)
  if (row.prompts.some((p) => promptAnchor(p.id) === id)) open[row.key] = true
}
defineExpose({ reveal })
</script>

<template>
  <section class="grid min-w-0 gap-2" aria-labelledby="loose-handling" data-loose-handling>
    <h2 id="loose-handling" class="m-0 text-sm font-semibold">The operator is on it ({{ rows.length }})</h2>
    <ul class="m-0 list-none divide-y divide-(--border) p-0">
      <li v-for="r in page.items" :id="r.anchor" :key="r.key" class="grid min-w-0 scroll-mt-3 gap-1 py-2" :data-loose-row="r.key">
        <div class="flex min-w-0 flex-wrap items-baseline gap-x-2">
          <ExtLink v-if="r.iid && r.url" :href="r.url" class="font-mono text-xs max-tablet:min-h-6 max-tablet:min-w-6">#{{ r.iid }}</ExtLink>
          <span v-else-if="r.iid" class="font-mono text-xs">#{{ r.iid }}</span>
          <b class="min-w-0 wrap-anywhere">{{ r.title }}</b>
          <Badge v-if="r.report?.leftByOwner" tone="neutral">Left by an owner</Badge>
          <Badge v-if="r.item?.ciGreenSinceHold" tone="success" :data-ci-green-since-hold="r.iid">CI green since the hold</Badge>
          <RelTime v-if="r.since" class="faint ml-auto text-xs" :time="r.since" />
          <LooseItemMenu v-if="take && r.item && r.anchor" class="self-center" :item="r.item" :sending="sending" @command="(cmd, key) => emit('command', cmd, key)" />
        </div>
        <Truncated :lines="2" class="min-w-0" :text="r.what" />
        <Truncated v-if="r.trying" :lines="2" class="muted min-w-0" :text="r.trying" />
        <time v-if="r.answerAt" class="w-fit" :datetime="r.answerAt" :title="absTime(r.answerAt)" data-handling-countdown>{{ answerCountdown(r.answerAt, now) }}</time>
        <UCollapsible v-if="r.prompts.length" :open="!!open[r.key]" class="min-w-0" @update:open="(o) => (open[r.key] = o)">
          <UButton
            color="neutral"
            variant="outline"
            size="sm"
            class="w-fit"
            :trailing-icon="open[r.key] ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
            :label="r.prompts.some((p) => p.canAnswer) ? 'Answer now' : 'Show the question'"
            :aria-label="`${r.prompts.some((p) => p.canAnswer) ? 'Answer now' : 'Show the question'}: ${r.title}`"
          />
          <template #content>
            <div class="grid min-w-0 gap-2 pt-2">
              <PromptCard v-for="q in r.prompts" :key="q.id" :namespace="namespace" :name="name" :prompt="q" :facts="r.facts" />
            </div>
          </template>
        </UCollapsible>
      </li>
    </ul>
    <div v-if="page.hidden" class="flex justify-center">
      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" data-list-older @click="shown += PAGE_SIZE">Show older</UButton>
    </div>
  </section>
</template>

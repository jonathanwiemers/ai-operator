<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import type { ChatCommand } from '../chatState'
import { absTime } from '../format'
import { useNow } from '../live'
import { handOverIn, offersResume, queueFixes, type QueueRow } from '../looseIssues'
import { promptKey } from '../promptCard'
import LooseProblemHistory from './LooseProblemHistory.vue'
import ProblemFacts from './ProblemFacts.vue'
import ProblemSummary from './ProblemSummary.vue'
import PromptCard from './PromptCard.vue'

// LooseProblemDetails is what the Loose issues tab knows about a problem of the
// queue, below what is wrong: the summary with its fixes, the queue's Resume,
// the facts, the open questions answered in place, what the operator does next
// and when it hands over, and the History. The recommended answer of the first
// question is the row's one primary button. take: the user may act on the queue;
// without it no button to act shows. sending: the key of the command on its way.
// On a phone each way to act is 44 px high.
defineProps<{ namespace: string; name: string; problem: QueueRow; take: boolean; sending: string }>()
const emit = defineEmits<{ command: [cmd: ChatCommand, key: string] }>()

const now = useNow()
</script>

<template>
  <div class="grid min-w-0 gap-2 max-tablet:[&_[data-prompt-option]]:min-h-11 max-tablet:[&_[data-prompt]_[type=submit]]:min-h-11" data-loose-details>
    <ProblemSummary
      v-if="problem.report"
      :report="problem.report"
      :fixes="queueFixes(problem)"
      :can-send="take"
      :sending="sending"
      @fix="(f) => f.cmd && emit('command', f.cmd, f.key)"
    />
    <UButton
      v-if="take && offersResume(problem)"
      color="neutral"
      variant="outline"
      size="sm"
      class="min-h-11 w-fit tablet:min-h-0"
      label="Resume the queue"
      :disabled="!!sending"
      @click="emit('command', { cmd: 'resume' }, 'resume:0')"
    />
    <ProblemFacts v-if="problem.facts" :namespace="namespace" :name="name" :facts="problem.facts" />
    <PromptCard v-for="(q, i) in problem.prompts" :key="promptKey(q)" :namespace="namespace" :name="name" :prompt="q" :facts="problem.facts" :in-row="i ? 'neutral' : 'primary'" />
    <p v-if="problem.next" class="muted m-0 min-w-0 wrap-anywhere" data-loose-next-step>{{ problem.next }}</p>
    <time v-if="problem.handOverAt" class="w-fit" :datetime="problem.handOverAt" :title="absTime(problem.handOverAt)" data-loose-hand-over>{{ handOverIn(problem.handOverAt, now) }}</time>
    <LooseProblemHistory v-if="problem.iid && problem.report" :namespace="namespace" :name="name" :iid="problem.iid" />
  </div>
</template>

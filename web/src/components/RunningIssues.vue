<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import type { WorkingNow } from '../generated/views'
import { useNow } from '../live'
import { runningFacts } from '../runningIssue'

// The issues with a run in progress, under the state line of a project's or
// milestone's header: what each does, each a link to its task page. Titles
// and steps are untrusted: text only.
defineProps<{ issues: WorkingNow[] }>()
const now = useNow()
</script>

<template>
  <ul v-if="issues.length" class="m-0 mb-2 flex list-none flex-col gap-1 p-0" aria-label="Running issues" data-running-issues>
    <li v-for="w in issues" :key="w.task" class="min-w-0">
      <UButton
        color="neutral"
        variant="link"
        :to="{ name: 'task', params: { namespace: w.namespace, name: w.project, task: w.task ?? '' } }"
        class="min-h-11 max-w-full px-0 text-start text-meta! font-normal tablet:min-h-6"
        :data-running-issue="w.issueIID"
      >
        <span class="[overflow-wrap:anywhere]">#{{ w.issueIID }} {{ w.title }}<span v-if="runningFacts(w, now).length" class="text-(--text-3)" data-running-facts> · {{ runningFacts(w, now).join(' · ') }}</span></span>
      </UButton>
    </li>
  </ul>
</template>

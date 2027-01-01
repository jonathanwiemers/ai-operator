<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { computed } from 'vue'
import type { WorkState } from '../generated/views'
import { useNow } from '../live'
import { workRoute, type IssueRef } from '../stateRoute'
import { mergesItself, shownState, wasHeld, workLine } from '../workState'

// The line under an issue's title, next to its WorkBadge: what it does or
// waits for. at makes it a link to where that is (workRoute); a card that is
// a link itself gives none. The times count up, so it is no live region. Once
// the cause of a hold is fixed a grey line says what it was. The reason is
// untrusted: text.
const props = defineProps<{ work: WorkState; at?: IssueRef }>()
const now = useNow()
const shown = computed(() => shownState(props.work, now.value))
const text = computed(() => workLine(shown.value, now.value))
const held = computed(() => shown.value.held)
const to = computed(() => props.at && workRoute(props.at, shown.value))
</script>

<template>
  <UButton v-if="to" color="neutral" variant="link" :to="to" class="min-h-11 max-w-full justify-start p-0 text-start text-xs font-normal text-(--text-2) tablet:min-h-6" data-work-line>
    <span class="min-w-0 [overflow-wrap:anywhere]">{{ text }}<template v-if="held">. {{ mergesItself }}. <span class="block text-(--text-3)" data-work-held>{{ wasHeld(held) }}</span></template></span>
  </UButton>
  <span v-else class="min-w-0 text-xs font-normal [overflow-wrap:anywhere] text-(--text-2)" data-work-line>{{ text }}<template v-if="held">. {{ mergesItself }}. <span class="block text-(--text-3)" data-work-held>{{ wasHeld(held) }}</span></template></span>
</template>

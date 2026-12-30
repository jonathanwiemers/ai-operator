<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UChip from '@nuxt/ui/components/Chip.vue'
import { computed } from 'vue'
import type { ProjectState } from '../generated/views'
import { useNow } from '../live'
import { milestoneLine, shownState, stateColor, stateLine } from '../projectState'
import { stateRoute } from '../stateRoute'

// What a project does now, in one line (src/projectState.ts), on the
// Overview's cards and in the headers of the project and the milestone page;
// the sidebar's menu shows the same words. The times count up, so it is no
// live region: nothing announces them.
const props = defineProps<{ namespace: string; name: string; state: ProjectState }>()
const now = useNow()
const shown = computed(() => shownState(props.state, now.value))
const text = computed(() => stateLine(shown.value, now.value))
const progress = computed(() => milestoneLine(shown.value))
const to = computed(() => stateRoute(props.namespace, props.name, shown.value))
</script>

<template>
  <p class="m-0 flex flex-wrap items-center gap-x-2 text-meta" data-project-state :data-state="shown.state">
    <!-- The chip's ring sets it off what it overlaps; here that is nothing. -->
    <UChip standalone inset :color="stateColor[shown.state]" :ui="{ base: 'ring-transparent' }" aria-hidden="true" />
    <UButton v-if="to" color="neutral" variant="link" :to="to" class="min-h-11 min-w-0 shrink px-0 text-meta! font-medium tablet:min-h-6" data-state-line>
      <span class="[overflow-wrap:anywhere]">{{ text }}</span>
    </UButton>
    <span v-else class="min-w-0 font-medium" data-state-line>{{ text }}</span>
    <span v-if="progress" class="text-(--text-3)" data-state-milestone>{{ progress }}</span>
  </p>
</template>

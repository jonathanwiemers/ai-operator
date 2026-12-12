<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import UIcon from '@nuxt/ui/components/Icon.vue'
import { computed, ref, watch } from 'vue'
import { session } from '../../api'
import { partLine } from '../../cockpitStep'
import { clockTime, fullTime } from '../../format'
import { useNow } from '../../live'
import type { ProjectDetail, PromptView, StreamEvent } from '../../types'
import Badge from '../Badge.vue'
import EventCard from '../stream/EventCard.vue'

// CockpitPart is one part line of an opened story step (D4 of "Desk: Cockpit
// steps group what belongs together"): the actor, the summary, the badge and
// the time, closed by default; opened it shows the part's EventCard. reveal
// opens it for an #event-<id> link; Expand all does not.
const props = defineProps<{
  event: StreamEvent
  reveal?: boolean
  project?: ProjectDetail | null
  prompts?: PromptView[]
  canSteer?: boolean
}>()
const emit = defineEmits<{ posted: [] }>()

const open = ref(!!props.reveal)
watch(
  () => props.reveal,
  (r) => {
    if (r) open.value = true
  },
)
const line = computed(() => partLine(props.event, { prompts: props.prompts, me: session.me?.username }))
const clock = useNow()
</script>

<template>
  <li class="part border-t border-(--border) first:border-t-0" data-cockpit-part :data-kind="event.kind">
    <UCollapsible v-model:open="open">
      <UButton
        color="neutral"
        variant="ghost"
        size="xs"
        class="trigger"
        :ui="{ trailingIcon: 'ms-auto' }"
        :aria-expanded="open"
        :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
        data-cockpit-part-toggle
      >
        <UIcon :name="line.icon" class="size-4 shrink-0" />
        <span class="actor">{{ line.actorLabel }}</span>
        <span class="summary">{{ line.summary }}</span>
        <Badge :tone="line.badge.tone" class="shrink-0" data-cockpit-part-state>{{ line.badge.label }}</Badge>
        <time class="faint time text-xs" :datetime="line.at" :title="fullTime(line.at)">{{ clockTime(line.at, clock) }}</time>
      </UButton>
      <template #content>
        <div class="body" data-cockpit-part-body>
          <EventCard :event="event" :project="project" :prompts="prompts" :can-steer="canSteer" @posted="emit('posted')" />
        </div>
      </template>
    </UCollapsible>
  </li>
</template>

<style scoped>
.part {
  min-width: 0;
}
.trigger {
  width: 100%;
  min-width: 0;
  justify-content: flex-start;
  text-align: left;
}
.actor {
  flex-shrink: 0;
  font-weight: 600;
}
.summary {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.time {
  flex-shrink: 0;
}
/* Flat, not the global .card: the EventCard in it is the card. */
.body {
  padding: 4px 0 8px 16px;
}
</style>

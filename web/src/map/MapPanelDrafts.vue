<script setup lang="ts">
// The drafts of a plan in the live map's panel that have a change one can keep or undo;
// on the card of a draft only that one, with its whole text.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import Markdown from '../components/Markdown.vue'
import type { PlanView } from '../generated/views'
import { draftLabel, draftLocked } from '../planDraft'
import { changeWords } from './describe'
import { draftID, isKept } from './kept'
import MapChange from './MapChange.vue'
import MapDraftChange from './MapDraftChange.vue'

// planID is the plan's card; draft is the key of the draft whose card it is.
const props = defineProps<{ namespace: string; project: string; plan: PlanView; planID: string; draft?: number }>()
const emit = defineEmits<{ view: [PlanView] }>()
const drafts = computed(() =>
  props.plan.drafts
    .map((d) => ({ d, id: draftID(props.planID, d.key) }))
    .filter(({ d, id }) => (props.draft === undefined ? d.canUndo || ((d.change || d.removed.length) && !isKept(id, d.revision)) : d.key === props.draft)),
)
const read = ref(false)
const title = computed(() => (props.draft === undefined ? 'Changes in the drafts' : 'The draft'))
const can = computed(() => props.plan.permissions.steer && props.plan.phase !== 'Created')
</script>

<template>
  <section v-if="drafts.length" class="grid min-w-0 gap-3 outline-none" :aria-label="title" tabindex="-1" data-map-drafts>
    <h3 class="m-0 text-map-note font-medium text-(--text-2)">{{ title }}</h3>
    <div v-for="{ d, id } in drafts" :key="d.key" class="grid min-w-0 gap-1 rounded-lg border border-dashed border-(--map-rest) px-3 py-2">
      <div class="flex min-w-0 items-baseline gap-2">
        <span class="min-w-0 font-medium [overflow-wrap:anywhere]">{{ draftLabel(d) }}</span>
        <MapChange v-if="d.change && !isKept(id, d.revision)" class="ms-auto" :change="changeWords[d.change]" />
      </div>
      <MapDraftChange :namespace="namespace" :project="project" :plan="plan.name" :draft="d" :id="id" :can="can && !draftLocked(d)" @view="(v) => emit('view', v)" />
      <template v-if="draft !== undefined && d.draft">
        <UButton class="justify-self-start" color="neutral" variant="ghost" size="sm" :label="read ? 'Less' : 'Read it'" :aria-label="`${read ? 'Hide' : 'Read'} ${draftLabel(d)}`" :aria-expanded="read" data-map-draft-read @click="read = !read" />
        <Markdown v-if="read" :text="d.draft" />
      </template>
    </div>
  </section>
</template>

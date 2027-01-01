<script setup lang="ts">
// What the last change did to a draft, and what one does about it: Keep takes the marks
// away, Undo brings the version before it back and Redo the newer one again, and Remove
// takes a new draft away. On the page of its plan (MapPagePlan) and in the panel
// (MapPanelDrafts). One click sends one request, also a double one: the second click
// would else hit the button that came in its place.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, nextTick, ref, useTemplateRef } from 'vue'
import { deletePlanDraft, undoPlanDraft } from '../client'
import { errorMessage } from '../format'
import type { PlanDraftView, PlanView } from '../generated/views'
import { DraftConflict, draftLabel } from '../planDraft'
import { announce } from '../ui/useAnnounce'
import { changeWords, removedNames } from './describe'
import { isKept, keepDraft } from './kept'
import MapChange from './MapChange.vue'

// id is that of the draft's card. can: one may change it. all: with every requirement,
// not only those that changed.
const props = defineProps<{ namespace: string; project: string; plan: string; draft: PlanDraftView; id: string; can: boolean; all?: boolean }>()
const emit = defineEmits<{ view: [PlanView] }>()

const marked = computed(() => !isKept(props.id, props.draft.revision))
const rows = computed(() => props.draft.requirements.map((r) => ({ ...r, change: marked.value ? r.change : undefined })).filter((r) => props.all || r.change))
const removed = computed(() => (marked.value ? removedNames(props.draft.removed) : ''))
const keeps = computed(() => marked.value && (!!props.draft.change || !!removed.value))
const fresh = computed(() => marked.value && props.draft.change === 'new')

const root = useTemplateRef<HTMLElement>('root')
const busy = ref(false)
const error = ref('')
// run sends a change once. What it says when the draft is another one by now: nothing was
// done, and the current version shows.
async function run(e: MouseEvent, send: () => Promise<PlanView>, done: string, nothing: string) {
  if (e.detail > 1 || busy.value) return
  busy.value = true
  error.value = ''
  const home = root.value?.closest<HTMLElement>('[data-map-drafts]')
  try {
    emit('view', await send())
    announce(done)
    await nextTick()
    if (!root.value) home?.focus({ preventScroll: true })
  } catch (err) {
    if (err instanceof DraftConflict) {
      error.value = `${nothing}: the draft has changed meanwhile. This is its current version.`
      emit('view', err.view)
    } else error.value = `${nothing}: ${errorMessage(err)}`
  } finally {
    busy.value = false
  }
}
const at = () => [props.namespace, props.project, props.plan] as const
const swap = (e: MouseEvent) => {
  const { key, revision, undone } = props.draft
  void run(e, () => undoPlanDraft(...at(), { key, baseRevision: revision }), undone ? 'The change is back' : 'The change is undone', undone ? 'Nothing was redone' : 'Nothing was undone')
}
const remove = (e: MouseEvent) => {
  if (e.detail > 1 || busy.value || !window.confirm(`Remove ${draftLabel(props.draft)}? Its text is lost.`)) return
  void run(e, () => deletePlanDraft(...at(), props.draft.key), 'The draft is removed', 'Nothing was removed')
}
// The button goes with its click, so the focus goes to what it was in.
function keep(e: MouseEvent) {
  if (e.detail > 1) return
  keepDraft(props.id, props.draft.revision)
  root.value?.focus({ preventScroll: true })
}
const button = { color: 'neutral', size: 'sm', class: 'max-tablet:min-h-11' } as const
</script>

<template>
  <div ref="root" class="grid min-w-0 gap-2 outline-none" role="group" :aria-label="draftLabel(draft)" tabindex="-1" :data-map-draft-change="draft.key">
    <ul v-if="rows.length" class="m-0 grid list-none gap-1 p-0">
      <li v-for="r in rows" :key="`${r.number} ${r.title}`" class="flex min-w-0 items-baseline gap-2">
        <span class="shrink-0 font-mono text-meta text-(--text-2)">R{{ r.number }}</span>
        <span class="min-w-0 [overflow-wrap:anywhere]">{{ r.title }}</span>
        <MapChange v-if="r.change" class="ms-auto" :change="changeWords[r.change]" />
      </li>
    </ul>
    <p v-if="removed" class="m-0 text-(--text-2) [overflow-wrap:anywhere]" data-map-draft-removed>Removed: {{ removed }}</p>
    <p v-if="draft.undone" class="m-0 text-(--text-2)" data-map-draft-undone>The last change is undone.</p>
    <div v-if="keeps || (can && draft.canUndo)" class="flex flex-wrap items-center gap-2">
      <UButton v-if="keeps" v-bind="button" variant="outline" icon="i-lucide-check" label="Keep" :aria-label="`Keep the change of ${draftLabel(draft)}`" data-map-draft-keep @click="keep" />
      <UButton v-if="can && draft.canUndo" v-bind="button" variant="outline" :icon="draft.undone ? 'i-lucide-redo-2' : 'i-lucide-undo-2'" :label="draft.undone ? 'Redo' : 'Undo'" :aria-label="`${draft.undone ? 'Redo' : 'Undo'} the change of ${draftLabel(draft)}`" :aria-busy="busy" data-map-draft-undo @click="swap" />
      <UButton v-else-if="can && fresh" v-bind="button" variant="ghost" icon="i-lucide-trash-2" label="Remove" :aria-label="`Remove ${draftLabel(draft)}`" :aria-busy="busy" data-map-draft-remove @click="remove" />
    </div>
    <p v-if="error" class="m-0 text-(--tone-danger-fg) [overflow-wrap:anywhere]" role="alert">{{ error }}</p>
  </div>
</template>
